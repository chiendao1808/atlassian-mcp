// Package registration adds the atlassian MCP server to the settings of coding agents.
package registration

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	serverName = "atlassian"
	// ConfigPath stays literal in every entry, so a project entry holds no personal path.
	// The server expands it itself, because agents start it without a shell.
	ConfigPath = "~/.atlassian-mcp/credentials.json"

	claudeTimeout = time.Minute
)

// Agent is a supported coding agent.
type Agent int

const (
	ClaudeCode Agent = iota
	Codex
	Cursor
	Kiro
	OMP
)

// Agents lists every supported agent in the order that setup numbers them.
var Agents = []Agent{ClaudeCode, Codex, Cursor, Kiro, OMP}

var agentInfo = [...]struct {
	name, command, home   string
	userFile, projectFile string
}{
	// Claude Code keeps user entries in .claude.json, which only its own command may change.
	ClaudeCode: {"Claude Code", "claude", ".claude", ".claude.json", ".mcp.json"},
	Codex:      {"Codex", "codex", ".codex", ".codex/config.toml", ".codex/config.toml"},
	Cursor:     {"Cursor", "cursor", ".cursor", ".cursor/mcp.json", ".cursor/mcp.json"},
	Kiro:       {"Kiro", "kiro", ".kiro", ".kiro/settings/mcp.json", ".kiro/settings/mcp.json"},
	OMP:        {"OMP", "omp", ".omp", ".omp/agent/mcp.json", ".omp/mcp.json"},
}

func (a Agent) String() string { return agentInfo[a].name }

// State says what an agent has under the name "atlassian" before a change.
type State int

const (
	Missing State = iota
	Current       // already starts this program with the setup file
	Legacy        // written by the old installer
	Foreign       // anything else: replace it only with consent
)

// System holds the surroundings that registration reads and changes.
type System struct {
	Home       string
	Executable string
	LookPath   func(name string) (string, error)
	// Claude runs the claude command and returns its output. Its error matches exec.ErrNotFound
	// when the command does not exist.
	Claude func(ctx context.Context, args ...string) (string, error)
	// Replace moves a new file over an existing or missing one.
	Replace func(from, to string) error
}

// FileError names an agent file that setup must not change.
type FileError struct {
	Path    string
	Problem string
}

func (e *FileError) Error() string { return e.Problem }

// CommandError reports a failed claude command. It never holds the output, which may have secrets.
type CommandError struct {
	Reason  string
	Removed bool // the old entry is already gone
}

func (e *CommandError) Error() string { return e.Reason }

// ErrChanged means that another program wrote the file after Plan read it.
var ErrChanged = errors.New("the file changed while setup was running")

var errWrite = errors.New("the file could not be written")

// Change is one planned registration.
type Change struct {
	Agent    Agent
	Path     string
	State    State
	Program  string // program of the existing entry, without its folder and arguments
	HadToken bool   // the existing entry holds a token or password
	apply    func(context.Context) error
}

// Apply makes the change. It does nothing when the entry is already right.
func (c *Change) Apply(ctx context.Context) error {
	if c.State == Current {
		return nil
	}
	return c.apply(ctx)
}

// server is the entry that setup writes. Fields that an agent does not use stay empty.
type server struct {
	Type     string   `json:"type,omitempty" toml:"-"`
	Command  string   `json:"command" toml:"command"`
	Args     []string `json:"args" toml:"args"`
	Disabled *bool    `json:"disabled,omitempty" toml:"-"`
}

// edit is the result of putting a server into a document. existing is nil without an old entry.
type edit struct {
	content  []byte
	existing map[string]any
	marked   bool // the marker of the old installer covers the old entry
}

// Detect returns the agents with a command on PATH or a settings folder.
func (s *System) Detect() []Agent {
	var found []Agent
	for _, a := range Agents {
		_, err := s.LookPath(agentInfo[a].command)
		if err != nil {
			_, err = os.Stat(filepath.Join(s.Home, agentInfo[a].home))
		}
		if err == nil {
			found = append(found, a)
		}
	}
	return found
}

// HasEntry reports whether the agent's own settings file already has an atlassian entry.
func (s *System) HasEntry(a Agent, project string) bool {
	data, err := os.ReadFile(s.path(a, project))
	if err != nil {
		return false
	}
	result, err := s.edit(a, data, project)
	return err == nil && result.existing != nil
}

// OMPDisabled reports whether the OMP user settings switch the server off by name.
func (s *System) OMPDisabled() bool {
	data, err := os.ReadFile(s.path(OMP, ""))
	if err != nil {
		return false
	}
	doc, err := decodeJSON(bytes.TrimPrefix(data, utf8BOM))
	if err != nil {
		return false
	}
	disabled, _ := doc["disabledServers"].([]any)
	return slices.Contains(disabled, any(serverName))
}

// Plan reads the agent's settings and prepares the change without writing. An empty project means
// user scope. A FileError means that the agent must be left out.
func (s *System) Plan(ctx context.Context, a Agent, project string) (*Change, error) {
	if a == ClaudeCode && project == "" {
		return s.planClaude(ctx), nil
	}
	path := s.path(a, project)
	if err := checkInside(project, path); err != nil {
		return nil, err
	}
	target, err := readTarget(path)
	if err != nil {
		return nil, err
	}
	target.project = project
	result, err := s.edit(a, target.data, project)
	if err != nil {
		return nil, &FileError{Path: path, Problem: err.Error()}
	}
	change := s.change(a, project, result.existing, result.marked)
	change.Path = path
	change.apply = func(context.Context) error { return s.write(target, result.content) }
	return change, nil
}

func (s *System) path(a Agent, project string) string {
	if project == "" {
		return filepath.Join(s.Home, filepath.FromSlash(agentInfo[a].userFile))
	}
	return filepath.Join(project, filepath.FromSlash(agentInfo[a].projectFile))
}

func (s *System) edit(a Agent, data []byte, project string) (edit, error) {
	if a == Codex {
		return editTOML(data, s.server(a, project))
	}
	return editJSON(data, s.server(a, project))
}

func (s *System) server(a Agent, project string) server {
	want := server{Command: s.Executable, Args: []string{"--config", ConfigPath}}
	if project != "" {
		want.Command = "atlassian-mcp"
	}
	switch a {
	case Cursor, OMP:
		want.Type = "stdio"
	case Kiro:
		want.Disabled = new(bool)
	}
	return want
}

func (s *System) change(a Agent, project string, existing map[string]any, marked bool) *Change {
	c := &Change{Agent: a}
	if existing == nil {
		return c
	}
	command, _ := existing["command"].(string)
	c.Program = programName(command)
	c.HadToken = hasToken(existing["env"])
	switch {
	case isCurrent(existing, s.server(a, project)):
		c.State = Current
	case s.isLegacy(a, existing, marked):
		c.State = Legacy
	default:
		c.State = Foreign
	}
	return c
}

// isCurrent accepts settings that a user added later, such as tool approvals, but nothing that
// changes the program, holds credentials or switches the server off.
func isCurrent(entry map[string]any, want server) bool {
	command, _ := entry["command"].(string)
	kind, hasType := entry["type"]
	if command != want.Command || !equalArgs(entry["args"], want.Args) || hasType && kind != "stdio" {
		return false
	}
	for _, field := range []string{"env", "url", "headers"} {
		if _, ok := entry[field]; ok {
			return false
		}
	}
	return entry["disabled"] != true && entry["enabled"] != false
}

// isLegacy demands the known program of the old installer, and either its marker or the exact shape
// that it wrote. With the marker, settings that the user added do not matter.
func (s *System) isLegacy(a Agent, entry map[string]any, marked bool) bool {
	command, _ := entry["command"].(string)
	if !s.isLegacyCommand(a, command) {
		return false
	}
	if marked {
		return a == ClaudeCode || a == Codex // the old installer marked only these two
	}
	shape := map[string]func(any) bool{"command": func(any) bool { return true }}
	noArgs := func(v any) bool { return equalArgs(v, nil) }
	switch a {
	case Cursor, OMP:
		shape["type"] = func(v any) bool { return v == "stdio" }
		shape["args"] = noArgs
	case Kiro:
		shape["disabled"] = func(v any) bool { return v == false }
		shape["args"] = noArgs
	case Codex:
		shape["args"] = noArgs
		shape["env"] = isLegacyEnv
	}
	for field, valid := range shape {
		value, ok := entry[field]
		// The Codex installer leaves out the env table when it has nothing to write.
		if !ok && field == "env" {
			continue
		}
		if !ok || !valid(value) {
			return false
		}
	}
	for field := range entry {
		if shape[field] == nil {
			return false
		}
	}
	return true
}

func (s *System) isLegacyCommand(a Agent, command string) bool {
	name := "atlassian-mcp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	} else if a != Codex {
		name += "-run" // the wrapper script that read the environment
	}
	for _, dir := range []string{filepath.Join(s.Home, ".local", "bin"), filepath.Dir(s.Executable)} {
		known := filepath.Join(dir, name)
		if command == known || runtime.GOOS == "windows" && strings.EqualFold(filepath.Clean(command), known) {
			return true
		}
	}
	return false
}

var legacyEnv = map[string]bool{
	"ATLASSIAN_TLS_VERIFY": true,
	"JIRA_BASE_URL":        true, "JIRA_API_VERSION": true, "JIRA_CA_FILE": true,
	"JIRA_ACCESS_TOKEN": true, "JIRA_USERNAME": true, "JIRA_PASSWORD": true,
	"CONFLUENCE_BASE_URL": true, "CONFLUENCE_CA_FILE": true,
	"CONFLUENCE_USERNAME": true, "CONFLUENCE_PASSWORD": true,
	"BITBUCKET_BASE_URL": true, "BITBUCKET_PROJECT_KEY": true, "BITBUCKET_USER_SLUG": true,
	"BITBUCKET_CA_FILE": true, "BITBUCKET_BEARER_TOKEN": true,
}

func isLegacyEnv(v any) bool {
	env, ok := v.(map[string]any)
	for name, value := range env {
		_, isText := value.(string)
		ok = ok && isText && legacyEnv[name]
	}
	return ok
}

func hasToken(v any) bool {
	env, _ := v.(map[string]any)
	for _, name := range []string{"JIRA_ACCESS_TOKEN", "JIRA_PASSWORD", "CONFLUENCE_PASSWORD", "BITBUCKET_BEARER_TOKEN"} {
		if value, ok := env[name]; ok && value != "" {
			return true
		}
	}
	return false
}

func equalArgs(v any, want []string) bool {
	args, ok := v.([]any)
	if !ok || len(args) != len(want) {
		return false
	}
	for i, arg := range args {
		if arg != want[i] {
			return false
		}
	}
	return true
}

// programName hides the folder and any arguments, because arguments may contain secrets. Text after
// a space may be an argument, unless the whole command is an existing file or the space belongs to
// a standard Windows folder.
func programName(command string) string {
	if filepath.IsAbs(command) && !strings.HasPrefix(command, `\\`) { // a network path could block
		if info, err := os.Stat(command); err == nil && info.Mode().IsRegular() {
			return filepath.Base(command)
		}
	}
	for _, folder := range []string{`:\Program Files\`, `:\Program Files (x86)\`} {
		if end := 1 + len(folder); len(command) > end && strings.EqualFold(command[1:end], folder) {
			command = command[end:]
		}
	}
	if fields := strings.Fields(command); len(fields) > 0 {
		command = fields[0]
	}
	if strings.Contains(command, "=") {
		return "unknown" // a variable before the program, such as TOKEN=secret
	}
	command = command[strings.LastIndexAny(command, `/\`)+1:]
	if command == "" {
		return "none"
	}
	return command
}

const unusable = "This file cannot be read or changed"

// checkInside refuses an agent file that a link moves out of the project. An empty project means
// user scope, where links are the user's own choice.
func checkInside(project, path string) error {
	if project == "" {
		return nil
	}
	real, err := realPath(path)
	root, rootErr := os.Stat(project)
	if err != nil || rootErr != nil {
		return &FileError{Path: path, Problem: unusable}
	}
	for dir := filepath.Dir(real); ; dir = filepath.Dir(dir) {
		// Comparing the folders themselves ignores letter case and short Windows names.
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, root) {
			break
		}
		if dir == filepath.Dir(dir) {
			return &FileError{Path: path, Problem: "A link puts this file outside the project folder"}
		}
	}
	// The system opens path, not real. Where it resolves a link in another way, nothing is proven.
	for a, b := path, real; ; a, b = filepath.Dir(a), filepath.Dir(b) {
		if opened, err := os.Stat(a); err == nil {
			if info, err := os.Stat(b); err == nil && os.SameFile(opened, info) {
				return nil
			}
			return &FileError{Path: path, Problem: unusable}
		}
		if a == filepath.Dir(a) {
			return &FileError{Path: path, Problem: unusable}
		}
	}
}

// realPath follows every link in an absolute path whose last parts may not exist yet. It is needed
// because filepath.EvalSymlinks does not follow junctions on Windows. It never cleans a link target
// as a whole: ".." after a link means the parent of the folder that the link leads to.
func realPath(path string) (string, error) {
	const separator = string(filepath.Separator)
	volume := filepath.VolumeName(path)
	real, queue := volume+separator, elements(path[len(volume):])
	for links := 0; len(queue) > 0; {
		name := queue[0]
		queue = queue[1:]
		if name == "." {
			continue
		}
		if name == ".." {
			real = filepath.Dir(real)
			continue
		}
		next := filepath.Join(real, name)
		info, err := os.Lstat(next)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err != nil || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			real = next
			continue
		}
		link, err := os.Readlink(next)
		if err != nil {
			if info.Mode()&fs.ModeSymlink == 0 {
				real = next // a special Windows file, such as one in a cloud folder, but no link
				continue
			}
			return "", err
		}
		if links++; links > 40 {
			return "", errors.New("too many links")
		}
		volume := filepath.VolumeName(link)
		switch {
		case filepath.IsAbs(link):
			real = volume + separator
		case volume != "":
			return "", errors.New("the link depends on the current folder of a drive")
		case link != "" && os.IsPathSeparator(link[0]):
			real = filepath.VolumeName(real) + separator
		}
		queue = append(elements(link[len(volume):]), queue...)
	}
	return real, nil
}

func elements(path string) []string {
	return strings.FieldsFunc(path, func(r rune) bool { return r < 0x80 && os.IsPathSeparator(uint8(r)) })
}

// target is an agent file as Plan read it.
type target struct {
	path    string // the real file, when the settings path is a link
	project string // empty for user scope
	exists  bool
	mode    fs.FileMode
	data    []byte
}

func readTarget(path string) (target, error) {
	fail := func(problem string) (target, error) { return target{}, &FileError{Path: path, Problem: problem} }
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(path); err == nil {
			return fail(unusable) // a link to nothing
		}
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			info, err := os.Stat(dir)
			if err == nil && info.IsDir() {
				return target{path: path, mode: 0o644}, nil
			}
			if !errors.Is(err, fs.ErrNotExist) || dir == filepath.Dir(dir) {
				return fail(unusable)
			}
		}
	}
	if err != nil || !info.Mode().IsRegular() {
		return fail(unusable)
	}
	real, err := realPath(path)
	if err != nil {
		return fail(unusable)
	}
	if opened, err := os.Stat(real); err != nil || !os.SameFile(opened, info) {
		return fail(unusable)
	}
	// Opening for writing finds a read-only file before anything is saved.
	f, err := os.OpenFile(real, os.O_RDWR, 0)
	if err != nil {
		return fail(unusable)
	}
	f.Close()
	data, err := os.ReadFile(real)
	if err != nil {
		return fail(unusable)
	}
	return target{path: real, exists: true, mode: info.Mode().Perm(), data: data}, nil
}

func (s *System) write(t target, content []byte) error {
	if err := checkInside(t.project, t.path); err != nil {
		return err
	}
	dir := filepath.Dir(t.path)
	if os.MkdirAll(dir, 0o755) != nil {
		return errWrite
	}
	f, err := os.CreateTemp(dir, ".atlassian-mcp-*")
	if err != nil {
		return errWrite
	}
	temp := f.Name()
	keep := false
	defer func() {
		if !keep {
			os.Remove(temp)
		}
	}()
	_, err = f.Write(content)
	if errors.Join(err, f.Chmod(t.mode), f.Sync(), f.Close()) != nil {
		return errWrite
	}

	current, err := os.ReadFile(t.path)
	if t.exists && (err != nil || !bytes.Equal(current, t.data)) || !t.exists && !errors.Is(err, fs.ErrNotExist) {
		return ErrChanged
	}
	if err := checkInside(t.project, t.path); err != nil {
		return err
	}
	if s.Replace(temp, t.path) == nil {
		return nil
	}
	// A failed replacement on Windows can remove the old file. Then the new one is the only copy.
	if _, err := os.Lstat(t.path); t.exists && errors.Is(err, fs.ErrNotExist) {
		if os.Rename(temp, t.path) == nil {
			return nil
		}
		keep = true
		return &FileError{Path: temp, Problem: "the file could not be written. Its content is in " + temp}
	}
	return errWrite
}

// planClaude never treats a failed inspection as a missing entry: Apply then only returns the error.
func (s *System) planClaude(ctx context.Context) *Change {
	existing, err := s.claudeEntry(ctx)
	if err != nil {
		return &Change{Agent: ClaudeCode, apply: func(context.Context) error { return err }}
	}
	c := s.change(ClaudeCode, "", existing, false)
	c.Path = s.path(ClaudeCode, "")
	c.apply = func(ctx context.Context) error { return s.applyClaude(ctx, existing) }
	return c
}

func (s *System) applyClaude(ctx context.Context, planned map[string]any) error {
	current, err := s.claudeEntry(ctx)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, planned) {
		return &CommandError{Reason: "its settings changed while setup was running"}
	}
	removed := false
	if planned != nil {
		if _, err := s.claude(ctx, "mcp", "remove", "--scope", "user", serverName); err != nil {
			return err
		}
		removed = true
	}
	want := s.server(ClaudeCode, "")
	args := append([]string{"mcp", "add", "--transport", "stdio", "--scope", "user", serverName, "--", want.Command}, want.Args...)
	if _, err := s.claude(ctx, args...); err != nil {
		err.Removed = removed
		return err
	}
	current, err = s.claudeEntry(ctx)
	if err != nil || !isCurrent(current, want) {
		return &CommandError{Reason: `the "claude" command did not confirm the new entry`, Removed: removed}
	}
	return nil
}

// claudeEntry reads the user entry from "claude mcp get". Only a clear "no server" answer counts
// as missing; every other surprise is an error, so that setup never removes an unknown entry.
func (s *System) claudeEntry(ctx context.Context) (map[string]any, error) {
	unclear := &CommandError{Reason: `the "claude" command gave an unexpected answer`}
	output, cmdErr := s.claude(ctx, "mcp", "get", serverName)
	if cmdErr != nil {
		if strings.Contains(output, "No MCP server named") || strings.Contains(output, "No MCP server found") {
			return nil, nil
		}
		return nil, cmdErr
	}
	entry := map[string]any{}
	env := map[string]any{}
	inEnv, userScope := false, false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if inEnv && strings.HasPrefix(line, "    ") {
			name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
			env[name] = value
			continue
		}
		inEnv = false
		field, value, ok := strings.Cut(line, ":")
		if !ok || !strings.HasPrefix(field, "  ") {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(field) {
		case "Scope":
			userScope = strings.HasPrefix(value, "User")
		case "Type":
			entry["type"] = value
		case "Command":
			entry["command"] = value
		case "Args":
			if value != "" {
				args := []any{}
				for _, arg := range strings.Fields(value) {
					args = append(args, arg)
				}
				entry["args"] = args
			}
		case "URL":
			entry["url"] = value
		case "Headers":
			entry["headers"] = true
		case "Environment":
			inEnv = true
		}
	}
	if len(env) > 0 {
		entry["env"] = env
	}
	if !userScope || entry["command"] == nil && entry["url"] == nil {
		return nil, unclear
	}
	if entry["type"] == "stdio" {
		delete(entry, "type") // the default, which the old installer did not write
	}
	return entry, nil
}

func (s *System) claude(ctx context.Context, args ...string) (string, *CommandError) {
	// An interrupt must not separate the remove and add commands.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), claudeTimeout)
	defer cancel()
	output, err := s.Claude(ctx, args...)
	if errors.Is(err, exec.ErrNotFound) {
		return "", &CommandError{Reason: `the "claude" command was not found`}
	}
	if err != nil {
		return output, &CommandError{Reason: `the "claude" command returned an error`}
	}
	return output, nil
}
