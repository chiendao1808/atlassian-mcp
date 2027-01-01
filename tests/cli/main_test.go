package cli

// CLI baseline for the setup-command spec: the --config source rule, env compatibility,
// the setup capability gate and the redirect guard as seen through MCP over stdio.
// Every child process gets a private home, an explicit environment and loopback servers only.

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	processTimeout = 20 * time.Second
	literalConfig  = "~/.atlassian-mcp/credentials.json"
)

var binaryPath string

func TestMain(m *testing.M) {
	os.Exit(buildAndRun(m))
}

func buildAndRun(m *testing.M) int {
	dir, err := os.MkdirTemp("", "atlassian-mcp-cli-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	binaryPath = filepath.Join(dir, "atlassian-mcp")
	if runtime.GOOS == "windows" {
		binaryPath += ".exe"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if out, err := buildBinary(ctx, dir); err != nil {
		fmt.Fprintf(os.Stderr, "build test binary: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// buildBinary builds the program offline with the Go that this module selects. The build gets a
// private home and temp folder and only the settings listed here. It reuses the filled caches.
func buildBinary(ctx context.Context, dir string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, "go", "env", "-json", "GOROOT", "GOCACHE", "GOMODCACHE", "GOPATH").Output()
	if err != nil {
		return out, err
	}
	var goEnv map[string]string
	if err := json.Unmarshal(out, &goEnv); err != nil {
		return out, err
	}
	goTool := filepath.Join(goEnv["GOROOT"], "bin", "go")
	if runtime.GOOS == "windows" {
		goTool += ".exe"
	}
	cmd := exec.CommandContext(ctx, goTool, "build", "-buildvcs=false", "-o", binaryPath, "../../cmd/atlassian-mcp")
	cmd.Env = childEnv(dir, map[string]string{
		"PATH": os.Getenv("PATH"), "GOCACHE": goEnv["GOCACHE"], "GOMODCACHE": goEnv["GOMODCACHE"], "GOPATH": goEnv["GOPATH"],
		"GOENV": "off", "GOPROXY": "off", "GOTOOLCHAIN": "local", "GOFLAGS": "",
	})
	return cmd.CombinedOutput()
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// childEnv is the complete environment of a child process. Nothing is inherited except
// what Windows needs to start a process.
func childEnv(home string, extra map[string]string) []string {
	env := []string{"HOME=" + home, "USERPROFILE=" + home, "APPDATA=" + home, "LOCALAPPDATA=" + home, "TEMP=" + home, "TMP=" + home, "TMPDIR=" + home}
	for _, name := range []string{"SystemRoot", "windir", "SystemDrive", "ComSpec"} {
		if v := os.Getenv(name); v != "" {
			env = append(env, name+"="+v)
		}
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

var buildInputs sync.Once

// recordBuildInputs reads the inputs of the child build while a test runs. Go caches a test result
// against what the test itself reads, and it does not see the reads of "go build".
func recordBuildInputs() {
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				_, err = os.Stat(path)
			}
			return err
		})
		if err != nil {
			panic(err)
		}
	}
	for _, path := range []string{"../../go.mod", "../../go.sum"} {
		if _, err := os.Stat(path); err != nil {
			panic(err)
		}
	}
}

func command(ctx context.Context, home string, env map[string]string, args ...string) *exec.Cmd {
	buildInputs.Do(recordBuildInputs)
	cmd := exec.CommandContext(ctx, binaryPath, args...)
	cmd.Env = childEnv(home, env)
	cmd.Dir = home
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// run executes the binary with a closed stdin and returns its output and exit code.
func run(t *testing.T, home string, env map[string]string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), processTimeout)
	defer cancel()
	cmd := command(ctx, home, env, args...)
	var out, errOut syncBuffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("process did not exit within %s", processTimeout)
	}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("run: %v", err)
		}
		return out.String(), errOut.String(), exit.ExitCode()
	}
	return out.String(), errOut.String(), 0
}

type mcpProcess struct {
	session *mcp.ClientSession
	stderr  *syncBuffer
	ctx     context.Context
}

func serve(t *testing.T, home string, env map[string]string, args ...string) *mcpProcess {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), processTimeout)
	t.Cleanup(cancel)
	cmd := command(ctx, home, env, args...)
	stderr := &syncBuffer{}
	cmd.Stderr = stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "baseline", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		first, _, _ := strings.Cut(stderr.String(), "\n")
		t.Fatalf("MCP server did not start with args %q: %v; stderr: %s", args, err, first)
	}
	t.Cleanup(func() { _ = session.Close() })
	return &mcpProcess{session: session, stderr: stderr, ctx: ctx}
}

func (p *mcpProcess) roster(t *testing.T) map[string]bool {
	t.Helper()
	res, err := p.session.ListTools(p.ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	services := map[string]bool{}
	for _, tool := range res.Tools {
		service, _, _ := strings.Cut(tool.Name, "_")
		services[service] = true
	}
	return services
}

func (p *mcpProcess) requireServices(t *testing.T, want ...string) {
	t.Helper()
	got := p.roster(t)
	if len(got) != len(want) {
		t.Fatalf("registered services = %v, want %v", got, want)
	}
	for _, service := range want {
		if !got[service] {
			t.Fatalf("registered services = %v, want %v", got, want)
		}
	}
}

type envelope struct {
	Success bool `json:"success"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	raw string
}

func (p *mcpProcess) call(t *testing.T, tool string, args map[string]any) envelope {
	t.Helper()
	res, err := p.session.CallTool(p.ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", tool, err)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("encode %s result: %v", tool, err)
	}
	out := envelope{raw: string(raw)}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %s result: %v", tool, err)
	}
	return out
}

func (p *mcpProcess) requireOK(t *testing.T, tool string, args map[string]any) {
	t.Helper()
	if res := p.call(t, tool, args); !res.Success {
		t.Fatalf("%s failed: %s", tool, res.raw)
	}
}

// requireStartupWarning stops the server, which completes its stderr, and then checks for the
// no-module warning and that stderr shows no token.
func (p *mcpProcess) requireStartupWarning(t *testing.T, want bool) {
	t.Helper()
	_ = p.session.Close()
	stderr := p.stderr.String()
	lines := strings.Split(strings.ReplaceAll(stderr, "\r\n", "\n"), "\n")
	if got := slices.Contains(lines, "no Atlassian business module enabled"); got != want {
		t.Fatalf("no-module warning shown = %t, want %t", got, want)
	}
	for i, secret := range []string{"file-jira-token", "file-bitbucket-token", "env-"} {
		if strings.Contains(stderr, secret) {
			t.Fatalf("stderr shows forbidden value %d", i)
		}
	}
}

// requireNoTokenInput checks that no tool takes a token as an argument.
func (p *mcpProcess) requireNoTokenInput(t *testing.T) {
	t.Helper()
	res, err := p.session.ListTools(p.ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range res.Tools {
		schema, _ := tool.InputSchema.(map[string]any)
		properties, _ := schema["properties"].(map[string]any)
		for name := range properties {
			if strings.Contains(strings.ToLower(name), "token") {
				t.Errorf("tool %s takes %q", tool.Name, name)
			}
		}
	}
}

// recorder is a loopback Atlassian stand-in that records the Authorization header of each request.
type recorder struct {
	*httptest.Server
	mu   sync.Mutex
	auth []string
}

func newRecorder(t *testing.T, handler http.HandlerFunc) *recorder {
	t.Helper()
	r := &recorder{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.auth = append(r.auth, req.Header.Get("Authorization"))
		r.mu.Unlock()
		if handler != nil {
			handler(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"type":"known","name":"lee","username":"lee","values":[],"isLastPage":true}`)
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *recorder) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.auth...)
}

func basic(user, password string) string {
	req := &http.Request{Header: http.Header{}}
	req.SetBasicAuth(user, password)
	return req.Header.Get("Authorization")
}

func requireOnly(t *testing.T, r *recorder, allowed ...string) {
	t.Helper()
	seen := r.seen()
	if len(seen) == 0 {
		t.Fatal("configured server received no request")
	}
	for i, got := range seen {
		ok := false
		for _, want := range allowed {
			ok = ok || got == want
		}
		if !ok {
			t.Fatalf("request %d used a credential that is not from the selected source", i)
		}
	}
}

func requireUntouched(t *testing.T, r *recorder) {
	t.Helper()
	if n := len(r.seen()); n != 0 {
		t.Fatalf("server outside the selected source received %d request(s)", n)
	}
}

// conflictingEnv configures every module, against the env server, with env-only secrets.
func conflictingEnv(url string) map[string]string {
	return map[string]string{
		"JIRA_BASE_URL":          url,
		"JIRA_API_VERSION":       "10.7",
		"JIRA_ACCESS_TOKEN":      "env-jira-token",
		"JIRA_USERNAME":          "env-user",
		"JIRA_PASSWORD":          "env-password",
		"CONFLUENCE_BASE_URL":    url,
		"CONFLUENCE_USERNAME":    "env-user",
		"CONFLUENCE_PASSWORD":    "env-password",
		"BITBUCKET_BASE_URL":     url,
		"BITBUCKET_PROJECT_KEY":  "ENV",
		"BITBUCKET_BEARER_TOKEN": "env-bitbucket-token",
	}
}

func writeHomeFile(t *testing.T, home, content string) string {
	t.Helper()
	path := filepath.Join(home, ".atlassian-mcp", "credentials.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeConfig(t *testing.T, home string, modules map[string]any) string {
	t.Helper()
	doc := map[string]any{"version": 1}
	for k, v := range modules {
		doc[k] = v
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return writeHomeFile(t, home, string(b))
}

func fileBitbucket(url string) map[string]any {
	return map[string]any{"url": url, "projectKey": "APP", "token": "file-bitbucket-token"}
}

var branchArgs = map[string]any{"repositorySlug": "repo"}

// PRE-O-001 / VP-001: with --config and a literal ~/ path, only the file's modules and
// credentials are used, at startup and at call time.
func TestConfigFileIsTheOnlySource(t *testing.T) {
	t.Run("jira 10.7 and bitbucket", func(t *testing.T) {
		home := t.TempDir()
		fileSrv, envSrv := newRecorder(t, nil), newRecorder(t, nil)
		writeConfig(t, home, map[string]any{
			"jira":      map[string]any{"url": fileSrv.URL, "apiVersion": "10.7", "token": "file-jira-token"},
			"bitbucket": fileBitbucket(fileSrv.URL),
		})
		p := serve(t, home, conflictingEnv(envSrv.URL), "--config", literalConfig)
		p.requireServices(t, "jira", "bitbucket")
		p.requireOK(t, "jira_authenticate", nil)
		p.requireOK(t, "bitbucket_list_branches", branchArgs)
		requireOnly(t, fileSrv, "Bearer file-jira-token", "Bearer file-bitbucket-token")
		requireUntouched(t, envSrv)
		p.requireNoTokenInput(t)
		p.requireStartupWarning(t, false)
	})

	t.Run("legacy jira and confluence use file passwords at call time", func(t *testing.T) {
		home := t.TempDir()
		fileSrv, envSrv := newRecorder(t, nil), newRecorder(t, nil)
		writeConfig(t, home, map[string]any{
			"jira":       map[string]any{"url": fileSrv.URL, "apiVersion": "legacy", "username": "file-jira", "password": "file-jira-password"},
			"confluence": map[string]any{"url": fileSrv.URL, "username": "file-wiki", "password": "file-wiki-password"},
		})
		p := serve(t, home, conflictingEnv(envSrv.URL), "--config="+literalConfig)
		p.requireServices(t, "jira", "confluence")
		p.requireOK(t, "jira_authenticate", nil)
		p.requireOK(t, "confluence_authenticate", nil)
		requireOnly(t, fileSrv, basic("file-jira", "file-jira-password"), basic("file-wiki", "file-wiki-password"))
		requireUntouched(t, envSrv)
	})

	// REQ-013: no saved password means no env fallback, and explicit authentication works.
	t.Run("missing passwords are not filled from env", func(t *testing.T) {
		home := t.TempDir()
		fileSrv, envSrv := newRecorder(t, nil), newRecorder(t, nil)
		writeConfig(t, home, map[string]any{
			"jira":       map[string]any{"url": fileSrv.URL, "apiVersion": "legacy"},
			"confluence": map[string]any{"url": fileSrv.URL, "username": "file-wiki"},
		})
		p := serve(t, home, conflictingEnv(envSrv.URL), "--config", literalConfig)
		p.requireServices(t, "jira", "confluence")
		for _, tool := range []string{"jira_authenticate", "confluence_authenticate"} {
			if res := p.call(t, tool, nil); res.Success || res.Error == nil || res.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("%s without a saved password = %s, want VALIDATION_ERROR", tool, res.raw)
			}
		}
		if n := len(fileSrv.seen()); n != 0 {
			t.Fatalf("server received %d request(s) without a saved password", n)
		}
		p.requireOK(t, "confluence_authenticate", map[string]any{"username": "typed", "password": "typed-password"})
		requireOnly(t, fileSrv, basic("typed", "typed-password"))
		requireUntouched(t, envSrv)
	})

	// REQ-003: a bad module value drops only that module, with no env substitute.
	t.Run("bad module value drops only that module", func(t *testing.T) {
		home := t.TempDir()
		fileSrv, envSrv := newRecorder(t, nil), newRecorder(t, nil)
		writeConfig(t, home, map[string]any{
			"jira":      map[string]any{"url": fileSrv.URL, "apiVersion": "10.7"}, // token missing
			"bitbucket": fileBitbucket(fileSrv.URL),
		})
		p := serve(t, home, conflictingEnv(envSrv.URL), "--config", literalConfig)
		p.requireServices(t, "bitbucket")
		p.requireOK(t, "bitbucket_list_branches", branchArgs)
		requireOnly(t, fileSrv, "Bearer file-bitbucket-token")
		requireUntouched(t, envSrv)
		p.requireNoTokenInput(t)
		p.requireStartupWarning(t, false)
	})

	// Setup saves a Bitbucket token that was left out as an empty string.
	t.Run("missing bitbucket token drops only bitbucket", func(t *testing.T) {
		home := t.TempDir()
		fileSrv, envSrv := newRecorder(t, nil), newRecorder(t, nil)
		writeConfig(t, home, map[string]any{
			"jira":      map[string]any{"url": fileSrv.URL, "apiVersion": "10.7", "token": "file-jira-token"},
			"bitbucket": map[string]any{"url": fileSrv.URL, "projectKey": "APP", "token": ""},
		})
		p := serve(t, home, conflictingEnv(envSrv.URL), "--config", literalConfig)
		p.requireServices(t, "jira")
		p.requireOK(t, "jira_authenticate", nil)
		requireOnly(t, fileSrv, "Bearer file-jira-token")
		requireUntouched(t, envSrv)
		p.requireNoTokenInput(t)
		p.requireStartupWarning(t, false)
	})

	t.Run("both tokens missing starts with no business tools", func(t *testing.T) {
		home := t.TempDir()
		fileSrv, envSrv := newRecorder(t, nil), newRecorder(t, nil)
		writeConfig(t, home, map[string]any{
			"jira":      map[string]any{"url": fileSrv.URL, "apiVersion": "10.7"},
			"bitbucket": map[string]any{"url": fileSrv.URL, "projectKey": "APP", "token": ""},
		})
		p := serve(t, home, conflictingEnv(envSrv.URL), "--config", literalConfig)
		p.requireServices(t)
		p.requireStartupWarning(t, true)
		requireUntouched(t, fileSrv)
		requireUntouched(t, envSrv)
	})

	t.Run("absent modules stay absent", func(t *testing.T) {
		home := t.TempDir()
		fileSrv, envSrv := newRecorder(t, nil), newRecorder(t, nil)
		writeConfig(t, home, map[string]any{"bitbucket": fileBitbucket(fileSrv.URL)})
		env := conflictingEnv(envSrv.URL)
		env["ATLASSIAN_REQUEST_TIMEOUT"] = "not-a-duration" // shared env settings are ignored too
		p := serve(t, home, env, "--config", literalConfig)
		p.requireServices(t, "bitbucket")
		requireUntouched(t, envSrv)
	})
}

// PRE-O-001 / VP-001 / REQ-002: bad files fail before MCP with safe stderr and no fallback.
func TestBadConfigFileFailsBeforeMCP(t *testing.T) {
	const secret = "file-secret-sentinel"
	jira := `"jira":{"url":"http://127.0.0.1:1","apiVersion":"10.7","token":"` + secret + `"}`
	cases := []struct {
		name    string
		content string // empty: no file is written
		path    string
	}{
		{name: "empty path", path: ""},
		{name: "missing file", path: literalConfig},
		{name: "unreadable directory", path: "~/"},
		{name: "malformed JSON", content: `{"version":1,` + jira, path: literalConfig},
		{name: "duplicate key", content: `{"version":1,"version":1,` + jira + `}`, path: literalConfig},
		{name: "trailing document", content: `{"version":1,` + jira + `}{}`, path: literalConfig},
		{name: "unsupported version", content: `{"version":2,` + jira + `}`, path: literalConfig},
		{name: "unknown field", content: `{"version":1,"extra":"` + secret + `",` + jira + `}`, path: literalConfig},
		{name: "null value", content: `{"version":1,"logLevel":null,` + jira + `}`, path: literalConfig},
		{name: "wrong type", content: `{"version":1,"tlsVerify":"` + secret + `",` + jira + `}`, path: literalConfig},
		{name: "invalid shared setting", content: `{"version":1,"requestTimeout":"` + secret + `",` + jira + `}`, path: literalConfig},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			envSrv := newRecorder(t, nil)
			if tc.content != "" {
				writeHomeFile(t, home, tc.content)
			}
			stdout, stderr, code := run(t, home, conflictingEnv(envSrv.URL), "--config="+tc.path)
			// Without this check an unknown-flag exit would look like a safe file failure.
			if strings.Contains(stderr, "flag provided but not defined") {
				first, _, _ := strings.Cut(stderr, "\n")
				t.Fatalf("--config is not accepted: %s", first)
			}
			if code == 0 || stdout != "" || strings.TrimSpace(stderr) == "" {
				t.Fatalf("exit=%d stdout=%d bytes stderr=%d bytes, want nonzero, silent stdout, a message", code, len(stdout), len(stderr))
			}
			if strings.Contains(stderr, secret) || strings.Contains(stderr, "env-") {
				t.Fatal("stderr echoed a secret or rejected value")
			}
			requireUntouched(t, envSrv)
		})
	}
}

// PRE-O-001 / VP-002 / REQ-004: without --config only env is used, whatever the personal file holds.
func TestNoConfigFlagUsesEnvOnly(t *testing.T) {
	for _, apiVersion := range []string{"legacy", "10.7"} {
		for _, fileState := range []string{"broken file", "conflicting file"} {
			t.Run(apiVersion+" "+fileState, func(t *testing.T) {
				home := t.TempDir()
				fileSrv, envSrv := newRecorder(t, nil), newRecorder(t, nil)
				if fileState == "broken file" {
					writeHomeFile(t, home, "{not json")
				} else {
					writeConfig(t, home, map[string]any{"bitbucket": fileBitbucket(fileSrv.URL)})
				}
				env := conflictingEnv(envSrv.URL)
				env["JIRA_API_VERSION"] = apiVersion
				p := serve(t, home, env)
				p.requireServices(t, "jira", "confluence", "bitbucket")
				p.requireOK(t, "jira_authenticate", nil)
				p.requireOK(t, "confluence_authenticate", nil)
				p.requireOK(t, "bitbucket_list_branches", branchArgs)
				jiraAuth := basic("env-user", "env-password")
				if apiVersion == "10.7" {
					jiraAuth = "Bearer env-jira-token"
				}
				requireOnly(t, envSrv, jiraAuth, basic("env-user", "env-password"), "Bearer env-bitbucket-token")
				requireUntouched(t, fileSrv)
			})
		}
	}
}

// PRE-O-002: `setup` is only safe to launch once --help advertises it; an older binary would
// start the MCP server instead. Native dialogue, console and storage tests are separate.
func TestSetupCommand(t *testing.T) {
	home := t.TempDir()
	stdout, stderr, code := run(t, home, nil, "--help")
	advertised := false
	for _, line := range strings.Split(stdout+"\n"+stderr, "\n") {
		advertised = advertised || strings.TrimSuffix(line, "\r") == "Capabilities: setup"
	}
	if code != 0 || !advertised {
		t.Fatalf("missing setup command: `--help` exit=%d, exact line %q present=%t; `setup` was not launched", code, "Capabilities: setup", advertised)
	}

	// REQ-010: bad options exit 2 before any dialogue or write.
	if _, _, code := run(t, home, nil, "setup", "--no-such-option"); code != 2 {
		t.Fatalf("setup with a bad option: exit=%d, want 2", code)
	}
	if _, err := os.Stat(filepath.Join(home, ".atlassian-mcp", "credentials.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected setup wrote settings (stat error: %v)", err)
	}
}

// PRE-O-003 / VP-007: module clients never send a second request to another origin, in either
// server mode, and tell the user to correct the base URL without printing the target.
func TestModuleClientsBlockCrossOriginRedirect(t *testing.T) {
	const marker = "redirect-target-marker"
	cases := []struct {
		name, tool string
		args       map[string]any
		env        func(url string) map[string]string
		file       func(url string) map[string]any
	}{
		{
			name: "jira 10.7", tool: "jira_authenticate",
			env: func(u string) map[string]string {
				return map[string]string{"JIRA_BASE_URL": u, "JIRA_API_VERSION": "10.7", "JIRA_ACCESS_TOKEN": "jira-token"}
			},
			file: func(u string) map[string]any {
				return map[string]any{"jira": map[string]any{"url": u, "apiVersion": "10.7", "token": "jira-token"}}
			},
		},
		{
			name: "jira legacy", tool: "jira_authenticate",
			args: map[string]any{"username": "lee", "password": "jira-password"},
			env:  func(u string) map[string]string { return map[string]string{"JIRA_BASE_URL": u} },
			file: func(u string) map[string]any {
				return map[string]any{"jira": map[string]any{"url": u, "apiVersion": "legacy"}}
			},
		},
		{
			name: "confluence", tool: "confluence_authenticate",
			args: map[string]any{"username": "lee", "password": "wiki-password"},
			env:  func(u string) map[string]string { return map[string]string{"CONFLUENCE_BASE_URL": u} },
			file: func(u string) map[string]any { return map[string]any{"confluence": map[string]any{"url": u}} },
		},
		{
			name: "bitbucket", tool: "bitbucket_list_branches", args: branchArgs,
			env: func(u string) map[string]string {
				return map[string]string{"BITBUCKET_BASE_URL": u, "BITBUCKET_PROJECT_KEY": "APP", "BITBUCKET_BEARER_TOKEN": "bb-token"}
			},
			file: func(u string) map[string]any { return map[string]any{"bitbucket": fileBitbucket(u)} },
		},
	}
	for _, tc := range cases {
		for _, mode := range []string{"env", "file"} {
			t.Run(tc.name+" "+mode, func(t *testing.T) {
				home := t.TempDir()
				target := newRecorder(t, nil)
				origin := newRecorder(t, func(w http.ResponseWriter, req *http.Request) {
					http.Redirect(w, req, target.URL+"/"+marker+"?q="+marker, http.StatusFound)
				})
				var p *mcpProcess
				if mode == "env" {
					p = serve(t, home, tc.env(origin.URL))
				} else {
					writeConfig(t, home, tc.file(origin.URL))
					p = serve(t, home, nil, "--config", literalConfig)
				}
				res := p.call(t, tc.tool, tc.args)
				if n := len(target.seen()); n != 0 {
					t.Fatalf("redirect target on another port received %d request(s), want 0", n)
				}
				if res.Success || res.Error == nil || !strings.Contains(strings.ToLower(res.Error.Message), "base url") {
					t.Fatalf("result = %s, want a failure that says to correct the base URL", res.raw)
				}
				_, port, err := net.SplitHostPort(strings.TrimPrefix(target.URL, "http://"))
				if err != nil {
					t.Fatal(err)
				}
				for _, text := range []string{res.raw, p.stderr.String()} {
					if strings.Contains(text, marker) || strings.Contains(text, "://") || strings.Contains(text, ":"+port) {
						t.Fatal("server diagnostic exposed a redirect URL")
					}
				}
				if tc.name == "bitbucket" && len(origin.seen()) != 1 {
					t.Fatalf("bitbucket sent %d requests, want 1 (no retry)", len(origin.seen()))
				}
				if tc.name == "jira 10.7" {
					deadline := time.Now().Add(5 * time.Second)
					for !strings.Contains(strings.ToLower(p.stderr.String()), "base url") {
						if time.Now().After(deadline) {
							t.Fatal("startup authentication warning does not say to correct the base URL")
						}
						time.Sleep(20 * time.Millisecond)
					}
				}
			})
		}
	}
}

// VP-001: CA file and limits come from the file, and env settings cannot weaken or replace them.
func TestConfigFileTuningApplies(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"values":[],"isLastPage":true}`)
	}))
	defer server.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})

	for _, tc := range []struct {
		name  string
		tune  map[string]any
		trust bool
		ok    bool
	}{
		{name: "CA file is trusted", trust: true, ok: true},
		{name: "verification stays on without the CA file"},
		{name: "response limit", trust: true, tune: map[string]any{"maxResponseBytes": 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			module := fileBitbucket(server.URL)
			if tc.trust {
				path := filepath.Join(home, "ca.pem")
				if err := os.WriteFile(path, ca, 0o600); err != nil {
					t.Fatal(err)
				}
				module["caFile"] = path
			}
			doc := map[string]any{"tlsVerify": true, "bitbucket": module}
			for k, v := range tc.tune {
				doc[k] = v
			}
			writeConfig(t, home, doc)
			p := serve(t, home, map[string]string{"ATLASSIAN_TLS_VERIFY": "false", "ATLASSIAN_MAX_RESPONSE_BYTES": "1000000"}, "--config", literalConfig)
			p.requireServices(t, "bitbucket")
			if res := p.call(t, "bitbucket_list_branches", branchArgs); res.Success != tc.ok {
				t.Fatalf("result %s, want success=%t", res.raw, tc.ok)
			}
		})
	}
}

// REQ-010 / VP-004: setup takes no options and cannot be combined; no server starts.
func TestSetupCannotBeCombined(t *testing.T) {
	for _, args := range [][]string{{"setup", "--config", literalConfig}, {"--config", literalConfig, "setup"}, {"setup", "extra"}, {"--version", "setup"}} {
		home := t.TempDir()
		stdout, stderr, code := run(t, home, nil, args...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Fatalf("%q: exit=%d stdout=%q stderr=%q, want exit 2 with only a message", args, code, stdout, stderr)
		}
		if _, err := os.Stat(filepath.Join(home, ".atlassian-mcp")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%q created settings", args)
		}
	}
}
