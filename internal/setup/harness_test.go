package setup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/platforms"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/registration"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
)

// The dialogue runs against a private home, a scripted console, fake agent commands, a simulated
// user environment and loopback servers. Nothing reaches the developer's console or settings.

func TestMain(m *testing.M) {
	if mode := os.Getenv("SETUP_TEST_CHILD"); mode != "" {
		os.Exit(childMain(mode))
	}
	os.Exit(m.Run())
}

const (
	jiraToken = "jira-token-sentinel"
	bbToken   = "bitbucket-token-sentinel"
	password  = "password-sentinel"

	listPrompt  = "or type a number to change one: "
	savePrompt  = "Press Enter to save, or type a number to change one: "
	templateAsk = "Team template file (press Enter if you do not have one): "
	tlsWarning  = "Warning: TLS verification is off. Credentials could be stolen on the network.\n"

	// The initial token question, the line after leaving it out and the menu after a rejection.
	skipPrompt = "  Press Enter to leave it out. Run setup again to add a token.\n  Token: "
	skipLine   = "  Not checked. No token is saved.\n"
	tokenRetry = "  Token (press Enter for other options): "
	tokenMenu  = "\n  1. Enter the token again\n  2. Change settings\n  3. Continue without a token\n  4. Stop without saving\n  Choose [1]: "
)

type step struct {
	expect string
	send   string
	eof    bool
	do     func()
}

// ask answers the next occurrence of prompt with a line.
func ask(prompt, answer string) step { return step{expect: prompt, send: answer + "\r"} }

// keys sends raw input after prompt.
func keys(prompt, raw string) step { return step{expect: prompt, send: raw} }

// see runs a check or a fault when prompt appears, before the following step answers it.
func see(prompt string, do func()) step { return step{expect: prompt, do: do} }

type scriptConsole struct {
	mu       sync.Mutex
	screen   strings.Builder
	at       int
	steps    []step
	in       chan []byte
	rest     []byte
	done     chan struct{}
	restored int
	cols     int
}

func (c *scriptConsole) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.screen.Write(p)
	for len(c.steps) > 0 {
		s := c.steps[0]
		i := strings.Index(c.screen.String()[c.at:], s.expect)
		if i < 0 {
			break
		}
		c.steps = c.steps[1:]
		if s.do != nil {
			s.do() // does not consume the prompt
			continue
		}
		c.at += i + len(s.expect)
		if s.eof {
			close(c.in)
		} else {
			c.in <- []byte(s.send)
		}
	}
	return len(p), nil
}

func (c *scriptConsole) Read(p []byte) (int, error) {
	if len(c.rest) == 0 {
		select {
		case b, ok := <-c.in:
			if !ok {
				return 0, io.EOF
			}
			c.rest = b
		case <-c.done:
			return 0, io.EOF
		}
	}
	n := copy(p, c.rest)
	c.rest = c.rest[n:]
	return n, nil
}

func (c *scriptConsole) Width() int { return c.cols }

func (c *scriptConsole) Restore() error {
	c.restored++
	close(c.done)
	return nil
}

type fakeServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []string // "path authorization"
	accept   []string
	override func(w http.ResponseWriter, r *http.Request) bool
}

func (f *fakeServer) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	f.mu.Lock()
	f.requests = append(f.requests, r.URL.Path+" "+auth)
	override := f.override
	accept := slices.Clone(f.accept)
	f.mu.Unlock()
	if override != nil && override(w, r) {
		return
	}
	secret, _ := strings.CutPrefix(auth, "Bearer ")
	if _, p, ok := r.BasicAuth(); ok {
		secret = p
	}
	if !slices.Contains(accept, secret) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/rest/api/2/myself"):
		io.WriteString(w, `{"name":"lee"}`)
	case strings.HasSuffix(r.URL.Path, "/rest/api/2/serverInfo"):
		io.WriteString(w, `{}`)
	case strings.HasSuffix(r.URL.Path, "/rest/api/user/current"):
		io.WriteString(w, `{"type":"known","username":"lee"}`)
	case strings.HasSuffix(r.URL.Path, "/rest/api/1.0/dashboard/pull-requests"):
		io.WriteString(w, `{"values":[]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newFakeServer(t *testing.T, tls bool) *fakeServer {
	t.Helper()
	f := &fakeServer{accept: []string{jiraToken, bbToken, password}}
	if tls {
		f.Server = httptest.NewTLSServer(f)
	} else {
		f.Server = httptest.NewServer(f)
	}
	t.Cleanup(f.Close)
	return f
}

type world struct {
	t       *testing.T
	home    string
	work    string
	exe     string
	env     map[string]string
	userEnv map[string]string
	// The stored PATH values of Windows and the errors of reading them. The PATH of this terminal
	// is in env.
	machinePath string
	machineErr  error
	userPath    string
	userErr     error
	pathErr     error // of the PATH write
	appended    []string
	onAppend    func()
	found       []string // agent commands on the fake PATH
	claude      func(args []string) (string, error)
	replace     func(from, to string) error
	wrapStore   func(*storage.FileStore) storage.Store
	cols        int
	cancel      context.CancelFunc
	restored    int
	con         *scriptConsole
	secrets     []string // of this case, beside the shared ones
}

func newWorld(t *testing.T) *world {
	t.Helper()
	root := t.TempDir()
	w := &world{t: t, home: filepath.Join(root, "home"), work: filepath.Join(root, "work"), env: map[string]string{}, userEnv: map[string]string{}}
	for _, dir := range []string{w.home, w.work} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	name := "atlassian-mcp"
	if onWindows {
		name += ".exe"
	}
	w.exe = filepath.Join(w.home, ".local", "bin", name)
	w.program(w.exe)
	w.claude = func([]string) (string, error) { return "", errors.New("claude must not run in this case") }
	return w
}

func (w *world) settings() string { return filepath.Join(w.home, ".atlassian-mcp", "credentials.json") }

func (w *world) system(con *scriptConsole) *system {
	files := newFileStore(w.home)
	var st storage.Store = files
	if w.wrapStore != nil {
		st = w.wrapStore(files)
	}
	replace := w.replace
	if replace == nil {
		replace = platforms.ReplaceFile
	}
	return &system{
		home:       w.home,
		workDir:    w.work,
		executable: w.exe,
		getenv:     func(n string) string { return w.env[n] },
		userEnv:    func(n string) string { return w.userEnv[n] },
		machinePath: func() (string, error) {
			return w.machinePath, w.machineErr
		},
		userPath: func() (string, error) { return w.userPath, w.userErr },
		appendUserPath: func(dir string) error {
			if w.onAppend != nil {
				w.onAppend()
			}
			if w.pathErr != nil {
				return w.pathErr
			}
			w.appended = append(w.appended, dir)
			w.userPath = strings.TrimPrefix(w.userPath+string(os.PathListSeparator)+dir, string(os.PathListSeparator))
			return nil
		},
		openConsole: func() (console.Device, error) { return con, nil },
		store:       st,
		agents: &registration.System{
			Home:       w.home,
			Executable: w.exe,
			LookPath: func(name string) (string, error) {
				if slices.Contains(w.found, name) {
					return name, nil
				}
				return "", exec.ErrNotFound
			},
			Claude:  func(_ context.Context, args ...string) (string, error) { return w.claude(args) },
			Replace: replace,
		},
	}
}

// run plays the script. Every step must be reached, the console restored and no secret shown.
func (w *world) run(steps ...step) (int, string) {
	w.t.Helper()
	con := &scriptConsole{steps: steps, in: make(chan []byte, len(steps)+4), done: make(chan struct{}), cols: w.cols}
	w.con = con
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	w.cancel = cancel
	code := w.system(con).run(ctx, io.Discard)
	con.mu.Lock()
	defer con.mu.Unlock()
	screen := con.screen.String()
	// Before any failure message prints the screen.
	for i, secret := range w.allSecrets() {
		if strings.Contains(screen, secret) {
			w.t.Errorf("screen shows secret %d", i)
		}
	}
	screen = w.redact(screen)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || len(con.steps) > 0 {
		next := ""
		if len(con.steps) > 0 {
			next = con.steps[0].expect
		}
		w.t.Fatalf("script stopped before %q (exit %d)\n%s", next, code, screen)
	}
	if con.restored != 1 {
		w.t.Errorf("console restored %d times, want once", con.restored)
	}
	return code, screen
}

func (w *world) allSecrets() []string {
	return append([]string{jiraToken, bbToken, password}, w.secrets...)
}

func (w *world) redact(text string) string {
	for _, secret := range w.allSecrets() {
		text = strings.ReplaceAll(text, secret, "<secret>")
	}
	return text
}

func (w *world) write(path, content string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// saveSettings stores settings the way an earlier setup did, with private access.
func (w *world) saveSettings(doc string) {
	w.t.Helper()
	if err := newFileStore(w.home).Save([]byte(doc)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) read(path string) string {
	w.t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return string(data)
}

func (w *world) saved() *config.File {
	w.t.Helper()
	file := w.loadSaved()
	if problems := file.ModuleErrors(); len(problems) > 0 {
		w.t.Fatalf("saved settings disable a module: %v", problems)
	}
	return file
}

// savedWithout loads settings in which exactly these token fields, in product order, are absent.
func (w *world) savedWithout(fields ...string) *config.File {
	w.t.Helper()
	file := w.loadSaved()
	var want []config.FieldError
	for _, field := range fields {
		want = append(want, config.FieldError{Field: field, Reason: "is required"})
	}
	if problems := file.ModuleErrors(); !slices.Equal(problems, want) {
		w.t.Fatalf("module errors %v, want %v", problems, want)
	}
	return file
}

func (w *world) loadSaved() *config.File {
	w.t.Helper()
	file, err := config.LoadFile(w.settings())
	if err != nil {
		w.t.Fatalf("the server cannot load the saved settings: %v", err)
	}
	return file
}

// wantSettings compares the saved document as written, so that an extra key or a placeholder
// cannot hide behind decoding.
func (w *world) wantSettings(want string) {
	w.t.Helper()
	canonical := func(doc string) string {
		var value any
		if err := json.Unmarshal([]byte(doc), &value); err != nil {
			w.t.Fatalf("not JSON: %v", err)
		}
		data, err := json.Marshal(value)
		if err != nil {
			w.t.Fatal(err)
		}
		return string(data)
	}
	if got, expected := canonical(w.read(w.settings())), canonical(want); got != expected {
		w.t.Errorf("saved settings:\n%s\nwant:\n%s", w.redact(got), w.redact(expected))
	}
}

func (w *world) residue() []string {
	entries, _ := os.ReadDir(filepath.Dir(w.settings()))
	var names []string
	for _, e := range entries {
		if e.Name() != "credentials.json" {
			names = append(names, e.Name())
		}
	}
	return names
}

func (w *world) template(body string) string {
	w.write(filepath.Join(w.work, "team.json"), body)
	return "team.json"
}

func has(t *testing.T, screen string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(screen, want) {
			t.Fatalf("screen lacks:\n%q\nscreen:\n%s", want, screen)
		}
	}
}

func lacks(t *testing.T, screen string, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if strings.Contains(screen, text) {
			t.Fatalf("screen must not show %q:\n%s", text, screen)
		}
	}
}

func stars(s string) string { return strings.Repeat("*", len([]rune(s))) }

func quoted(s string) string { data, _ := json.Marshal(s); return string(data) }

// pathAnswer answers the PATH question, which only Windows asks.
func pathAnswer(answer string) []step {
	if onWindows {
		return []step{ask("[Y/n]: ", answer)}
	}
	return nil
}

func script(steps []step, more ...[]step) []step {
	for _, m := range more {
		steps = append(steps, m...)
	}
	return steps
}

func savedDoc(server string) string {
	return `{"version":1,"tlsVerify":false,
"jira":{"url":"` + server + `/jira","apiVersion":"10.7","token":"` + jiraToken + `"},
"bitbucket":{"url":"` + server + `/git","projectKey":"APP","token":"` + bbToken + `","userSlug":"lee"}}`
}

type storeHook struct {
	*storage.FileStore
	before func()
	checks func() error
}

func (s storeHook) Save(data []byte) error {
	if s.before != nil {
		s.before()
	}
	return s.FileStore.Save(data)
}

func (s storeHook) Check() (bool, error) {
	if s.checks != nil {
		if err := s.checks(); err != nil {
			return false, err
		}
	}
	return s.FileStore.Check()
}

// snapshot is the content of every file under the private home and work folder.
func (w *world) snapshot() string {
	var out strings.Builder
	for _, root := range []string{w.home, w.work} {
		filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				out.WriteString(path + "=" + w.read(path) + "\n")
			}
			return nil
		})
	}
	return out.String()
}
