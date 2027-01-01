package registration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Every agent file lives in a private temp home. The claude command is a fake function.

func newSystem(t *testing.T) *System {
	t.Helper()
	home := filepath.Join(t.TempDir(), "us er ü")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	return &System{
		Home:       home,
		Executable: filepath.Join(home, ".local", "bin", exeName("atlassian-mcp")),
		LookPath:   func(string) (string, error) { return "", exec.ErrNotFound },
		Claude:     func(context.Context, ...string) (string, error) { return "", exec.ErrNotFound },
		Replace:    os.Rename,
	}
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

var wantArgs = []any{"--config", "~/.atlassian-mcp/credentials.json"}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func apply(t *testing.T, s *System, a Agent, project string) *Change {
	t.Helper()
	c, err := s.Plan(context.Background(), a, project)
	if err != nil {
		t.Fatalf("%v: %v", a, err)
	}
	if err := c.Apply(context.Background()); err != nil {
		t.Fatalf("%v: %v", a, err)
	}
	return c
}

// entry decodes the registered atlassian server of a file.
func entry(t *testing.T, path string) map[string]any {
	t.Helper()
	data := []byte(read(t, path))
	doc := map[string]any{}
	var err error
	key := "mcpServers"
	if strings.HasSuffix(path, ".toml") {
		key, err = "mcp_servers", toml.Unmarshal(data, &doc)
	} else {
		err = json.Unmarshal(data, &doc)
	}
	if err != nil {
		t.Fatalf("%s is no longer valid: %v\n%s", path, err, data)
	}
	servers, _ := doc[key].(map[string]any)
	e, _ := servers["atlassian"].(map[string]any)
	return e
}

// checkEntry requires the atlassian entry of a file to hold exactly the documented fields of agent a.
func checkEntry(t *testing.T, path string, a Agent, command string) {
	t.Helper()
	want := map[string]any{"command": command, "args": wantArgs}
	switch a {
	case Cursor, OMP:
		want["type"] = "stdio"
	case Kiro:
		want["disabled"] = false
	}
	got, _ := json.Marshal(entry(t, path))
	expected, _ := json.Marshal(want)
	if string(got) != string(expected) {
		t.Fatalf("entry %s, want %s", got, expected)
	}
}

// REQ-022 and REQ-023: the documented file of each agent and scope, with exactly these fields.
func TestRegisteredEntries(t *testing.T) {
	files := map[Agent][2]string{
		Codex:  {".codex/config.toml", ".codex/config.toml"},
		Cursor: {".cursor/mcp.json", ".cursor/mcp.json"},
		Kiro:   {".kiro/settings/mcp.json", ".kiro/settings/mcp.json"},
		OMP:    {".omp/agent/mcp.json", ".omp/mcp.json"},
	}
	for _, a := range Agents {
		for scope, name := range []string{"user", "project"} {
			if a == ClaudeCode && scope == 0 {
				continue
			}
			t.Run(a.String()+" "+name, func(t *testing.T) {
				s := newSystem(t)
				project, relative := "", files[a][scope]
				command := s.Executable
				if scope == 1 {
					project, command = t.TempDir(), "atlassian-mcp"
					if a == ClaudeCode {
						relative = ".mcp.json"
					}
				}
				root := s.Home
				if project != "" {
					root = project
				}
				path := filepath.Join(root, filepath.FromSlash(relative))
				if c := apply(t, s, a, project); c.State != Missing || c.Path != path {
					t.Fatalf("state %v path %q, want a new entry in %q", c.State, c.Path, path)
				}
				checkEntry(t, path, a, command)
				before := read(t, path)
				if c := apply(t, s, a, project); c.State != Current || read(t, path) != before {
					t.Fatalf("second run: state %v, file changed=%t", c.State, read(t, path) != before)
				}
				if !s.HasEntry(a, project) {
					t.Fatal("the entry is not reported")
				}
			})
		}
	}
}

// REQ-025: everything else in the file keeps its text.
func TestUnrelatedContentIsPreserved(t *testing.T) {
	s := newSystem(t)
	cursor := filepath.Join(s.Home, ".cursor", "mcp.json")
	before := "\xef\xbb\xbf{\r\n  \"big\": 123456789012345678901234567890,\r\n  \"name\": \"Đỗ <&>\",\r\n  \"list\": [1, 2.50, []],\r\n  \"mcpServers\": {\r\n    \"other\": {\"command\": \"x\", \"env\": {\"T\": \"keep\"}}\r\n  }\r\n}\r\n"
	write(t, cursor, before)
	apply(t, s, Cursor, "")
	after := read(t, cursor)
	head := before[:strings.Index(before, `{"T": "keep"}}`)+len(`{"T": "keep"}}`)]
	if !strings.HasPrefix(after, head) || !strings.HasSuffix(after, "\r\n  }\r\n}\r\n") {
		t.Fatalf("other text changed:\n%q", after)
	}

	codex := filepath.Join(s.Home, ".codex", "config.toml")
	kept := "# my settings ü\nmodel = \"x\" # inline\nbig = 9223372036854775807\n\n[mcp_servers.other]\ncommand = \"y\"\nargs = [\n  \"a\", # note\n]\n\n[profiles.p]\nk = 1\n"
	write(t, codex, kept)
	apply(t, s, Codex, "")
	if got := read(t, codex); !strings.HasPrefix(got, kept) {
		t.Fatalf("other text changed:\n%s", got)
	}
	if e := entry(t, codex); e["command"] != s.Executable {
		t.Fatalf("entry %v", e)
	}

	// Setup may change only the text between head and tail: a new or the replaced atlassian entry.
	ompHead := `{
  "$schema": "https://example.invalid/mcp-schema.json",
  "enabledServers": ["other"],
  "disabledServers": ["muted"],
  "note": "Đặng Văn – café ✓",
  "mcpServers": {
    "other": { "command": "other-server", "args": ["--label", "tiếng Việt", "second", "2025-01-02T03:04:05.000+07:00"] }`
	ompTail := "\n  }\n}\n"
	for name, tc := range map[string]struct {
		agent           Agent
		head, old, tail string
	}{
		"omp insert":  {OMP, ompHead, "", ompTail},
		"omp replace": {OMP, ompHead + ",\n    \"atlassian\": ", `{"type": "stdio", "command": "/somewhere/else", "args": []}`, ompTail},
		"kiro insert": {Kiro, `{
  "mcpServers": {
    "another-server": {
      "command": "existing"
    }`, "", "\n  },\n  \"customSetting\": true\n}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			path := s.path(tc.agent, "")
			write(t, path, tc.head+tc.old+tc.tail)
			apply(t, s, tc.agent, "")
			got := read(t, path)
			if !strings.HasPrefix(got, tc.head) || !strings.HasSuffix(got, tc.tail) {
				t.Fatalf("other text changed:\n%s", got)
			}
			if strings.Count(got, `"atlassian"`) != 1 {
				t.Fatalf("want one atlassian entry:\n%s", got)
			}
			checkEntry(t, path, tc.agent, s.Executable)
		})
	}
}

// A1 and S13: what the old installers wrote is recognized; anything else is another tool's entry.
func TestOldAndForeignEntries(t *testing.T) {
	quote := func(s string) string { data, _ := json.Marshal(s); return string(data) }
	jsonDoc := func(body string) string { return `{"mcpServers":{"atlassian":{` + body + `}}}` }
	type testCase struct {
		agent Agent
		doc   string
		state State
		token bool
	}
	s := newSystem(t)
	// The Linux installers register a wrapper for JSON agents and the binary for Codex.
	exe := filepath.Join(s.Home, ".local", "bin", exeName("atlassian-mcp"))
	wrapper := exe
	if runtime.GOOS != "windows" {
		wrapper += "-run"
	}
	codex := func(command, env string) string {
		return "# BEGIN atlassian-mcp managed block\n[mcp_servers.atlassian]\ncommand = '" + command + "'\nargs = []\n" + env + "# END atlassian-mcp managed block\n"
	}
	env := "[mcp_servers.atlassian.env]\nJIRA_BASE_URL = \"https://jira.example\"\nBITBUCKET_BEARER_TOKEN = \"old-token\"\nATLASSIAN_TLS_VERIFY = \"false\"\n"
	cases := map[string]testCase{
		"codex managed with env":    {Codex, codex(exe, env), Legacy, true},
		"codex managed without env": {Codex, codex(exe, ""), Legacy, false},
		"codex unmarked exact":      {Codex, "[mcp_servers.atlassian]\ncommand = '" + exe + "'\nargs = []\n", Legacy, false},
		"codex other program":       {Codex, codex("/usr/bin/docker", ""), Foreign, false},
		// A1: with the marker, also a setting that the old installer never wrote is the user's own.
		"codex unknown env":          {Codex, codex(exe, "[mcp_servers.atlassian.env]\nOTHER = \"1\"\n"), Legacy, false},
		"codex unmarked unknown env": {Codex, "[mcp_servers.atlassian]\ncommand = '" + exe + "'\nargs = []\n[mcp_servers.atlassian.env]\nOTHER = \"1\"\n", Foreign, false},
		"cursor old":                 {Cursor, jsonDoc(`"type":"stdio","command":` + quote(wrapper) + `,"args":[]`), Legacy, false},
		"omp old":                    {OMP, jsonDoc(`"type":"stdio","command":` + quote(wrapper) + `,"args":[]`), Legacy, false},
		"kiro old":                   {Kiro, jsonDoc(`"command":` + quote(wrapper) + `,"args":[],"disabled":false`), Legacy, false},
		"cursor extra field":         {Cursor, jsonDoc(`"type":"stdio","command":` + quote(wrapper) + `,"args":[],"env":{"A":"b"}`), Foreign, false},
		"cursor other path":          {Cursor, jsonDoc(`"type":"stdio","command":"/opt/atlassian-mcp","args":[]`), Foreign, false},
		"kiro disabled":              {Kiro, jsonDoc(`"command":` + quote(exe) + `,"args":["--config","~/.atlassian-mcp/credentials.json"],"disabled":true`), Foreign, false},
		// The old installers wrote no marker into these files, so after an edit nothing proves ownership.
		"omp old and edited":  {OMP, jsonDoc(`"type":"stdio","command":` + quote(wrapper) + `,"args":[],"timeout":30000`), Foreign, false},
		"kiro old and edited": {Kiro, jsonDoc(`"command":` + quote(wrapper) + `,"args":[],"disabled":false,"autoApprove":[]`), Foreign, false},
		"not an object":       {Cursor, `{"mcpServers":{"atlassian":"text"}}`, Foreign, false},
		// A1: the marker of the old installer and its program prove ownership, also after an edit.
		"codex managed and edited": {Codex, codex(exe, "startup_timeout_sec = 30\n"), Legacy, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			path := s.path(tc.agent, "")
			write(t, path, tc.doc)
			c, err := s.Plan(context.Background(), tc.agent, "")
			if err != nil {
				t.Fatal(err)
			}
			if c.State != tc.state || c.HadToken != tc.token {
				t.Fatalf("state %v token %t, want %v %t", c.State, c.HadToken, tc.state, tc.token)
			}
			if read(t, path) != tc.doc {
				t.Fatal("planning wrote the file")
			}
			if err := c.Apply(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := read(t, path); strings.Contains(got, "old-token") || strings.Contains(got, "managed block") {
				t.Fatalf("old content left:\n%s", got)
			}
			if e := entry(t, path); e["command"] != exe || e["env"] != nil {
				t.Fatalf("new entry %v", e)
			}
		})
	}
}

// A1: in a project, the old installers wrote .mcp.json for Claude Code with their marker in "_comment".
func TestOldClaudeProjectFile(t *testing.T) {
	marker := "atlassian-mcp managed by install-from-remote.sh"
	if runtime.GOOS == "windows" {
		marker = "atlassian-mcp managed by install-from-remote.ps1"
	}
	for name, tc := range map[string]struct {
		marked, known bool
		added         string // the setting that the user added to the entry
		state         State
	}{
		"old installer":      {marked: true, known: true, state: Legacy},
		"unmarked exact":     {known: true, state: Legacy},
		"marked and edited":  {marked: true, known: true, added: `,"env":{"A":"b"}`, state: Legacy},
		"edited, no marker":  {known: true, added: `,"env":{"A":"b"}`, state: Foreign},
		"marked, other tool": {marked: true, state: Foreign},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSystem(t)
			command := "/usr/bin/docker"
			if tc.known {
				command = s.Executable
				if runtime.GOOS != "windows" {
					command += "-run" // the wrapper that the old Linux installer registered
				}
			}
			quoted, _ := json.Marshal(command)
			doc := `{"mcpServers":{"atlassian":{"command":` + string(quoted) + tc.added + `}}}`
			if tc.marked {
				doc = `{"_comment":"` + marker + `",` + doc[1:]
			}
			project := t.TempDir()
			path := filepath.Join(project, ".mcp.json")
			write(t, path, doc)
			c, err := s.Plan(context.Background(), ClaudeCode, project)
			if err != nil {
				t.Fatal(err)
			}
			if c.State != tc.state || read(t, path) != doc {
				t.Fatalf("state %v, want %v; planning wrote the file: %t", c.State, tc.state, read(t, path) != doc)
			}
			if err := c.Apply(context.Background()); err != nil {
				t.Fatal(err)
			}
			if e := entry(t, path); e["command"] != "atlassian-mcp" || e["env"] != nil {
				t.Fatalf("new entry %v", e)
			}
		})
	}
}

// Arguments of another tool's entry may hold secrets, so only its program name is reported.
func TestForeignProgramName(t *testing.T) {
	spaced := filepath.Join(t.TempDir(), "my folder", "my tool.exe")
	write(t, spaced, "program")
	s := newSystem(t)
	for command, want := range map[string]string{
		"docker":                             "docker",
		"/opt/bin/docker":                    "docker",
		"npx -y server --token secret":       "npx",
		`C:\Program Files\tool\server.exe`:   "server.exe",
		"/usr/bin/env TOKEN=secret/x server": "env",
		// Text after a space may be an argument, even when the command ends like a program file.
		"docker run --token secret helper.exe":        "docker",
		`C:\tools\server.exe --token secret.exe`:      "server.exe",
		`C:\Program Files\nodejs\npx.cmd -y secret`:   "npx.cmd",
		`C:\Program Files (x86)\tool\run.bat secret`:  "run.bat",
		"TOKEN=secret docker run":                     "unknown",
		spaced:                                        "my tool.exe",
		`C:\Program Files\tool\server.exe secret.bat`: "server.exe",
		"": "none",
	} {
		data, _ := json.Marshal(command)
		write(t, s.path(Cursor, ""), `{"mcpServers":{"atlassian":{"command":`+string(data)+`}}}`)
		c, err := s.Plan(context.Background(), Cursor, "")
		if err != nil || c.Program != want {
			t.Errorf("program of %q = %q, %v, want %q", command, c.Program, err, want)
		}
	}
}

// S13 and REQ-025: a file that cannot be edited safely is left alone.
func TestDamagedFilesAreRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		agent Agent
		doc   string
	}{
		"json syntax":         {Cursor, `{"mcpServers":`},
		"json trailing":       {Cursor, `{} {}`},
		"json array":          {Cursor, `[]`},
		"json duplicate":      {Cursor, `{"mcpServers":{},"mcpServers":{}}`},
		"json servers string": {Cursor, `{"mcpServers":"x"}`},
		"toml syntax":         {Codex, "[broken"},
		"toml servers string": {Codex, "mcp_servers = \"x\"\n"},
		"toml begin only":     {Codex, "# BEGIN atlassian-mcp managed block\n[mcp_servers.atlassian]\ncommand = \"a\"\n"},
		"toml other in block": {Codex, "# BEGIN atlassian-mcp managed block\n[mcp_servers.atlassian]\ncommand = \"a\"\n[mcp_servers.other]\ncommand = \"b\"\n# END atlassian-mcp managed block\n"},
		"toml inline table":   {Codex, "mcp_servers = { atlassian = { command = \"a\" } }\n"},
		// Nobody can tell which of two equal names counts for the agent.
		"entry name twice":   {Cursor, `{"mcpServers":{"atlassian":{"command":"a","command":"b"}}}`},
		"env name twice":     {Cursor, `{"mcpServers":{"atlassian":{"command":"a","env":{"T":"1","T":"2"}}}}`},
		"name twice in list": {Kiro, `{"mcpServers":{"atlassian":{"command":"a","list":[{"k":1,"k":2}]}}}`},
		"escaped name twice": {OMP, `{"mcpServers":{"atlassian":{"command":"a","\u0063ommand":"b"}}}`},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSystem(t)
			path := s.path(tc.agent, "")
			write(t, path, tc.doc)
			_, err := s.Plan(context.Background(), tc.agent, "")
			var refused *FileError
			if !errors.As(err, &refused) || refused.Path != path || read(t, path) != tc.doc {
				t.Fatalf("error %v", err)
			}
		})
	}
}

// A damaged marker makes the file unusable, also when the entry is already right.
func TestDamagedMarkerAroundACurrentEntry(t *testing.T) {
	const begin, end = "# BEGIN atlassian-mcp managed block\n", "# END atlassian-mcp managed block\n"
	for name, around := range map[string][2]string{
		"begin only":      {begin, ""},
		"end only":        {"", end},
		"reversed":        {end, begin},
		"two begin lines": {begin + begin, end},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSystem(t)
			path := s.path(Codex, "")
			apply(t, s, Codex, "")
			written := read(t, path)
			current := strings.ReplaceAll(strings.ReplaceAll(written, begin, ""), end, "")
			doc := around[0] + current + around[1]
			write(t, path, doc)
			_, err := s.Plan(context.Background(), Codex, "")
			var refused *FileError
			if !errors.As(err, &refused) || refused.Path != path || read(t, path) != doc {
				t.Fatalf("error %v for\n%s", err, doc)
			}
			// The same entry with a whole block or without a marker stays as it is.
			for _, intact := range []string{current, begin + current + end} {
				write(t, path, intact)
				if c := apply(t, s, Codex, ""); c.State != Current || read(t, path) != intact {
					t.Fatalf("state %v, changed=%t\n%s", c.State, read(t, path) != intact, intact)
				}
			}
		})
	}
}

// JSON allows numbers that no float64 holds, so they are no damage.
func TestVeryLargeNumbersAreNoDamage(t *testing.T) {
	s := newSystem(t)
	path := s.path(Cursor, "")
	write(t, path, `{"big":1e999,"mcpServers":{"atlassian":{"command":"docker","timeout":1e999,"env":{"N":-1e999},"list":[1e999]}}}`)
	c := apply(t, s, Cursor, "")
	if c.State != Foreign || c.Program != "docker" || !strings.HasPrefix(read(t, path), `{"big":1e999,`) {
		t.Fatalf("state %v program %q\n%s", c.State, c.Program, read(t, path))
	}
}

func TestFileChangedOrNotWritten(t *testing.T) {
	s := newSystem(t)
	path := s.path(Cursor, "")
	write(t, path, `{}`)
	c, err := s.Plan(context.Background(), Cursor, "")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, `{"other":1}`)
	if err := c.Apply(context.Background()); !errors.Is(err, ErrChanged) || read(t, path) != `{"other":1}` {
		t.Fatalf("error %v after another writer", err)
	}
	s.Replace = func(string, string) error { return errors.New("injected") }
	c, _ = s.Plan(context.Background(), Cursor, "")
	if err := c.Apply(context.Background()); err == nil || read(t, path) != `{"other":1}` {
		t.Fatalf("error %v for a failed replacement", err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
}

func TestDetectAndOMPDisabled(t *testing.T) {
	s := newSystem(t)
	if found := s.Detect(); len(found) != 0 {
		t.Fatalf("detected %v in an empty home", found)
	}
	s.LookPath = func(name string) (string, error) {
		if name == "claude" {
			return name, nil
		}
		return "", exec.ErrNotFound
	}
	write(t, filepath.Join(s.Home, ".kiro", "x"), "")
	if found := s.Detect(); !slices.Equal(found, []Agent{ClaudeCode, Kiro}) {
		t.Fatalf("detected %v", found)
	}
	if s.OMPDisabled() {
		t.Fatal("disabled without settings")
	}
	write(t, s.path(OMP, ""), `{"disabledServers":["atlassian"]}`)
	if !s.OMPDisabled() {
		t.Fatal("disabled server not reported")
	}
}

// Claude Code is changed only through its command, and only after a clear answer.
func TestClaudeUserScope(t *testing.T) {
	exit := errors.New("exit status 1")
	found := func(scope, command, rest string) string {
		return "atlassian:\n  Scope: " + scope + "\n  Status: ok\n  Type: stdio\n  Command: " + command + "\n" + rest
	}
	const user = "User config (available in all your projects)"
	for name, tc := range map[string]struct {
		output string
		err    error
		state  State
		fails  bool
		calls  []string // after the first get
	}{
		"not registered": {output: `No MCP server named "atlassian".`, err: exit, state: Missing, calls: []string{"get", "add", "get"}},
		"old installer":  {output: "OLD", state: Legacy, calls: []string{"get", "remove", "add", "get"}},
		"old with token": {output: "TOKEN", state: Foreign, calls: []string{"get", "remove", "add", "get"}},
		"current":        {output: "CURRENT", state: Current},
		"unclear":        {output: "surprise", fails: true},
		"command fails":  {output: "boom secret", err: exit, fails: true},
		"project scope":  {output: found("Project config", "x", ""), fails: true},
		"not installed":  {err: exec.ErrNotFound, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSystem(t)
			old := s.Executable
			if runtime.GOOS != "windows" {
				old += "-run" // the wrapper that the old Linux installer registered
			}
			current := found(user, s.Executable, "  Args: --config ~/.atlassian-mcp/credentials.json\n  Environment:\n")
			output := map[string]string{
				"OLD":     found(user, old, "  Args: \n  Environment:\n"),
				"TOKEN":   found(user, old, "  Args: \n  Environment:\n    JIRA_ACCESS_TOKEN=secret\n"),
				"CURRENT": current,
			}[tc.output]
			if output == "" {
				output = tc.output
			}
			var calls []string
			added := false
			s.Claude = func(_ context.Context, args ...string) (string, error) {
				calls = append(calls, args[1])
				if args[1] == "add" {
					added = true
				}
				if args[1] == "get" {
					if added {
						return current, nil
					}
					return output, tc.err
				}
				return "", nil
			}
			c, err := s.Plan(context.Background(), ClaudeCode, "")
			if err != nil {
				t.Fatal(err)
			}
			calls = nil
			err = c.Apply(context.Background())
			if tc.fails {
				var command *CommandError
				if !errors.As(err, &command) || strings.Contains(err.Error(), "secret") || added || slices.Contains(calls, "remove") {
					t.Fatalf("error %v, calls %v: an unknown entry must stay", err, calls)
				}
				return
			}
			if err != nil || c.State != tc.state || !slices.Equal(calls, tc.calls) {
				t.Fatalf("state %v calls %v error %v", c.State, calls, err)
			}
		})
	}
}

// The same name in different objects of the entry is no duplicate.
func TestEqualNamesInDifferentObjects(t *testing.T) {
	s := newSystem(t)
	write(t, s.path(Cursor, ""), `{"mcpServers":{"atlassian":{"command":"docker","env":{"command":"x"},"list":[{"k":1},{"k":2}]}}}`)
	c, err := s.Plan(context.Background(), Cursor, "")
	if err != nil || c.State != Foreign {
		t.Fatalf("change %+v, error %v", c, err)
	}
}

// linkDir makes link a folder link to target: a junction on Windows, which needs no privilege.
func linkDir(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "cmd.exe", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("junction: %v %s", err, out)
		}
	}
	// Removing the link first keeps the cleanup of the temp folder away from its target.
	t.Cleanup(func() { os.Remove(link) })
}

// symlink makes a symbolic link, which Windows allows only with a privilege or in developer mode.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links are not permitted: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(link) })
}

// files lists what lies in a folder, at any depth.
func files(t *testing.T, root string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			found = append(found, path+"="+read(t, path))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

const outsideProblem = "A link puts this file outside the project folder"

func refusedOutside(t *testing.T, err error, path string) {
	t.Helper()
	var refused *FileError
	if !errors.As(err, &refused) || refused.Path != path || refused.Problem != outsideProblem {
		t.Fatalf("error %v, want a refusal of %q", err, path)
	}
}

// REQ-022 and REQ-025: a link must not move a project file out of the project.
func TestProjectLinksOutOfTheProject(t *testing.T) {
	folders := map[Agent]string{Codex: ".codex", Cursor: ".cursor", Kiro: ".kiro", OMP: ".omp"}
	for a, folder := range folders {
		for _, existing := range []bool{false, true} {
			t.Run(a.String()+" folder "+map[bool]string{false: "without a file", true: "with a file"}[existing], func(t *testing.T) {
				s := newSystem(t)
				project, outside := t.TempDir(), t.TempDir()
				path := s.path(a, project)
				if existing {
					relative, err := filepath.Rel(filepath.Join(project, folder), path)
					if err != nil {
						t.Fatal(err)
					}
					write(t, filepath.Join(outside, relative), "")
				}
				before := files(t, outside)
				linkDir(t, outside, filepath.Join(project, folder))
				_, err := s.Plan(context.Background(), a, project)
				refusedOutside(t, err, path)
				if after := files(t, outside); !slices.Equal(before, after) {
					t.Fatalf("outside the project: %v", after)
				}
			})
		}
		t.Run(a.String()+" folder linked after planning", func(t *testing.T) {
			s := newSystem(t)
			project, outside := t.TempDir(), t.TempDir()
			c, err := s.Plan(context.Background(), a, project)
			if err != nil {
				t.Fatal(err)
			}
			linkDir(t, outside, filepath.Join(project, folder))
			refusedOutside(t, c.Apply(context.Background()), c.Path)
			if found := files(t, outside); len(found) != 0 {
				t.Fatalf("outside the project: %v", found)
			}
		})
	}
	for _, a := range Agents {
		t.Run(a.String()+" file link", func(t *testing.T) {
			s := newSystem(t)
			project, outside := t.TempDir(), filepath.Join(t.TempDir(), "other")
			write(t, outside, "")
			path := s.path(a, project)
			symlink(t, outside, path)
			_, err := s.Plan(context.Background(), a, project)
			refusedOutside(t, err, path)
			if read(t, outside) != "" {
				t.Fatal("wrote outside the project")
			}
		})
	}
	// Link targets with "..": what the system opens decides, not the text of the target. "shared"
	// is a link to a folder two levels down outside the project.
	for name, tc := range map[string]struct {
		target    func(project string) string
		existing  bool   // the file outside exists
		refusal   string // empty: any refusal
		collapses bool   // the target is the project itself once ".." is resolved as text
	}{
		"relative":                {target: func(string) string { return "shared/.." }, refusal: outsideProblem},
		"relative, existing file": {target: func(string) string { return "shared/.." }, existing: true, refusal: outsideProblem},
		"absolute":                {target: func(p string) string { return p + "/shared/.." }, refusal: outsideProblem, collapses: true},
		"absolute, existing file": {target: func(p string) string { return p + "/shared/.." }, existing: true, refusal: outsideProblem, collapses: true},
		"after a missing element": {target: func(string) string { return "nothere/.." }, collapses: true},
		"loop":                    {target: func(string) string { return ".cursor/.." }},
	} {
		t.Run("dot dot in a link target, "+name, func(t *testing.T) {
			s := newSystem(t)
			project, outside := t.TempDir(), t.TempDir()
			inner := filepath.Join(outside, "inner")
			if err := os.Mkdir(inner, 0o700); err != nil {
				t.Fatal(err)
			}
			if tc.existing {
				write(t, filepath.Join(outside, "mcp.json"), "")
			}
			before := files(t, outside)
			symlink(t, inner, filepath.Join(project, "shared"))
			link := filepath.Join(project, ".cursor")
			symlink(t, filepath.FromSlash(tc.target(project)), link)
			// Windows can resolve ".." as text, so the link may open the project itself. Nothing
			// leaves the project then, and the file must be written there.
			opened, linkErr := os.Stat(link)
			own, projectErr := os.Stat(project)
			if runtime.GOOS == "windows" && tc.collapses && linkErr == nil && projectErr == nil && os.SameFile(opened, own) {
				apply(t, s, Cursor, project)
				if e := entry(t, filepath.Join(project, "mcp.json")); e["command"] != "atlassian-mcp" {
					t.Fatalf("entry %v", e)
				}
			} else {
				_, err := s.Plan(context.Background(), Cursor, project)
				var refused *FileError
				if !errors.As(err, &refused) || tc.refusal != "" && refused.Problem != tc.refusal {
					t.Fatalf("error %v, want a refusal before anything is written", err)
				}
			}
			if after := files(t, outside); !slices.Equal(before, after) {
				t.Fatalf("outside the project: %v", after)
			}
		})
	}
}

// Links that keep the file inside the project, or that the user chose for their own settings, stay
// allowed.
func TestAllowedLinks(t *testing.T) {
	t.Run("inside the project", func(t *testing.T) {
		s := newSystem(t)
		project := t.TempDir()
		shared := filepath.Join(project, "shared")
		if err := os.Mkdir(shared, 0o700); err != nil {
			t.Fatal(err)
		}
		linkDir(t, shared, filepath.Join(project, ".cursor"))
		apply(t, s, Cursor, project)
		if e := entry(t, filepath.Join(shared, "mcp.json")); e["command"] != "atlassian-mcp" {
			t.Fatalf("entry %v", e)
		}
		if c := apply(t, s, Cursor, project); c.State != Current {
			t.Fatalf("second run: state %v", c.State)
		}
	})
	t.Run("inside the project, by a target with dot dot", func(t *testing.T) {
		s := newSystem(t)
		project := t.TempDir()
		for _, dir := range []string{"shared", "kept"} {
			if err := os.Mkdir(filepath.Join(project, dir), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		symlink(t, filepath.FromSlash("shared/../kept"), filepath.Join(project, ".cursor"))
		apply(t, s, Cursor, project)
		if e := entry(t, filepath.Join(project, "kept", "mcp.json")); e["command"] != "atlassian-mcp" {
			t.Fatalf("entry %v", e)
		}
	})
	t.Run("project behind a link", func(t *testing.T) {
		s := newSystem(t)
		real, project := t.TempDir(), filepath.Join(t.TempDir(), "project")
		linkDir(t, real, project)
		apply(t, s, Cursor, project)
		if e := entry(t, filepath.Join(real, ".cursor", "mcp.json")); e["command"] != "atlassian-mcp" {
			t.Fatalf("entry %v", e)
		}
	})
	t.Run("user scope", func(t *testing.T) {
		s := newSystem(t)
		elsewhere := t.TempDir()
		linkDir(t, elsewhere, filepath.Join(s.Home, ".cursor"))
		apply(t, s, Cursor, "")
		if e := entry(t, filepath.Join(elsewhere, "mcp.json")); e["command"] != s.Executable {
			t.Fatalf("entry %v", e)
		}
	})
}
