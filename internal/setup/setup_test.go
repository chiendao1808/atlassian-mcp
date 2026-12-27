package setup

import (
	"cmp"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/registration"
	"github.com/pelletier/go-toml/v2"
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

func (c *scriptConsole) width() int { return c.cols }

func (c *scriptConsole) restore() error {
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
	t         *testing.T
	home      string
	work      string
	exe       string
	env       map[string]string
	userEnv   map[string]string
	userPath  string
	pathErr   error // of the PATH write
	appended  []string
	onAppend  func()
	found     []string // agent commands on the fake PATH
	claude    func(args []string) (string, error)
	replace   func(from, to string) error
	wrapStore func(*fileStore) store
	cols      int
	cancel    context.CancelFunc
	restored  int
	con       *scriptConsole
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
	w.claude = func([]string) (string, error) { return "", errors.New("claude must not run in this case") }
	return w
}

func (w *world) settings() string { return filepath.Join(w.home, ".atlassian-mcp", "credentials.json") }

func (w *world) system(con *scriptConsole) *system {
	files := newFileStore(w.home)
	var st store = files
	if w.wrapStore != nil {
		st = w.wrapStore(files)
	}
	replace := w.replace
	if replace == nil {
		replace = replaceFile
	}
	return &system{
		home:       w.home,
		workDir:    w.work,
		executable: w.exe,
		getenv:     func(n string) string { return w.env[n] },
		userEnv:    func(n string) string { return w.userEnv[n] },
		userPath:   func() (string, error) { return w.userPath, nil },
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
		openConsole: func() (console, error) { return con, nil },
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
	for _, secret := range []string{jiraToken, bbToken, password} {
		if strings.Contains(screen, secret) {
			w.t.Errorf("screen shows a secret\n%s", screen)
		}
	}
	return code, screen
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
	if err := newFileStore(w.home).save([]byte(doc)); err != nil {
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
	file, err := config.LoadFile(w.settings())
	if err != nil {
		w.t.Fatalf("the server cannot load the saved settings: %v", err)
	}
	if problems := file.ModuleErrors(); len(problems) > 0 {
		w.t.Fatalf("saved settings disable a module: %v", problems)
	}
	return file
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

// S01 then S05: the common path answers with a template and two tokens; a clean rerun takes two
// Enters and changes nothing.
func TestCommonPathWithTemplateThenCleanRerun(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.found = []string{"codex", "cursor"}
	team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `/jira","apiVersion":"10.7"},"bitbucket":{"url":"` + srv.URL + `/git","projectKey":"APP"}}`)

	code, screen := w.run(script([]step{
		ask(templateAsk, `"`+team+`"`),
		see("Check them now.", func() {
			if n := len(srv.seen()); n != 0 {
				t.Errorf("%d requests before the URLs were confirmed", n)
			}
		}),
		ask(listPrompt, ""),
		ask("  Token: ", jiraToken),
		ask("  Token: ", bbToken),
		see(savePrompt, func() {
			if w.read(w.settings()) != "" || w.read(filepath.Join(w.home, ".cursor", "mcp.json")) != "" {
				t.Error("written before Enter in step 3")
			}
		}),
		ask(savePrompt, ""),
	}, pathAnswer(""))...)

	list := func(extra string) string {
		return "  1. Jira URL               " + srv.URL + "/jira\n  2. Jira version           10.7\n" + extra
	}
	warnings := tlsWarning +
		"Warning: The Jira URL uses http. Your credentials are sent without encryption.\n" +
		"Warning: The Bitbucket URL uses http. Your credentials are sent without encryption.\n" +
		"Your credentials will be sent to these URLs. Check them now.\n"
	paste := ""
	if onWindows {
		paste = " Right-click to paste."
	}
	want := "atlassian-mcp setup\nPress Enter to accept what is shown. Press Ctrl+C to stop.\n\n" +
		"Step 1 of 3: Settings\n" + templateAsk + `"team.json"` + "\n\n" +
		list("  3. Confluence URL         not used\n  4. Bitbucket URL          "+srv.URL+"/git\n  5. Bitbucket project key  APP\n  6. TLS verification       off\n") +
		warnings + "Press Enter if they are correct, or type a number to change one: \n\n" +
		"Step 2 of 3: Sign in\nWarning: Credentials are saved as plain text. Any program you run can read them.\nFile: " + w.settings() +
		"\nWhat you type or paste shows as *." + paste + "\n\n" +
		"Jira (" + srv.URL + "/jira)\n  Get a token in Jira: your avatar > Profile > Personal access tokens.\n  Token: " + stars(jiraToken) + "\n  Checking ... Signed in as lee.\n\n" +
		"Bitbucket (" + srv.URL + "/git)\n  Get a token in Bitbucket: your avatar > Manage account > Personal Access Token.\n  To work on pull requests, the token needs Repository write.\n  Token: " + stars(bbToken) + "\n  Checking ... Connected.\n\n" +
		"Step 3 of 3: Agents\n  1. Agents               Codex, Cursor (found on this computer)\n  2. Use in               all your projects\n  3. Bitbucket user       lee (from Jira, not checked)\n  4. Connection settings  Jira, Bitbucket\n" +
		savePrompt + "\n"
	if onWindows {
		want += "Add " + filepath.Dir(w.exe) + " to your user PATH?\nThis lets you run atlassian-mcp by name. [Y/n]: \n"
	}
	want += "\nSaved " + w.settings() + "\nCodex   registered\nCursor  registered\n"
	done := "\nDone. Next:\n  1. Close and reopen Codex and Cursor.\n  2. Ask your agent: \"Show my open Jira issues.\"\n"
	if onWindows {
		want += "PATH    updated\n" + done + "To change settings later, open a new terminal and run: atlassian-mcp setup\n"
	} else {
		want += "\nTo run atlassian-mcp by name, add this line to your shell profile\n(for example ~/.bashrc), then open a new terminal:\n  export PATH=\"$HOME/.local/bin:$PATH\"\n" +
			done + "To change settings later, run: ~/.local/bin/atlassian-mcp setup\n"
	}
	if code != 0 || screen != want {
		t.Fatalf("exit %d, screen:\n%s\n--- want ---\n%s", code, screen, want)
	}

	file := w.saved()
	if file.Version != 1 || file.TLSVerify == nil || *file.TLSVerify || file.Confluence != nil ||
		file.Jira.Token != jiraToken || file.Jira.URL != srv.URL+"/jira" || file.Jira.APIVersion != "10.7" ||
		file.Bitbucket.Token != bbToken || file.Bitbucket.ProjectKey != "APP" || file.Bitbucket.UserSlug != "lee" {
		t.Fatalf("saved settings are wrong: %+v", file)
	}
	wantRequests := []string{"/jira/rest/api/2/myself Bearer " + jiraToken, "/git/rest/api/1.0/dashboard/pull-requests Bearer " + bbToken}
	if got := srv.seen(); !slices.Equal(got, wantRequests) {
		t.Fatalf("requests = %v", got)
	}
	var codex struct {
		Servers map[string]struct {
			Command string
			Args    []string
			Env     map[string]string
		} `toml:"mcp_servers"`
	}
	codexPath, cursorPath := filepath.Join(w.home, ".codex", "config.toml"), filepath.Join(w.home, ".cursor", "mcp.json")
	if err := toml.Unmarshal([]byte(w.read(codexPath)), &codex); err != nil {
		t.Fatal(err)
	}
	args := []string{"--config", "~/.atlassian-mcp/credentials.json"}
	if e := codex.Servers["atlassian"]; e.Command != w.exe || !slices.Equal(e.Args, args) || e.Env != nil {
		t.Fatalf("Codex entry = %+v", e)
	}
	wantCursor := `{"mcpServers":{"atlassian":{"type":"stdio","command":` + quoted(w.exe) + `,"args":["--config","~/.atlassian-mcp/credentials.json"]}}}`
	sameJSON(t, w.read(cursorPath), wantCursor)
	if onWindows && !slices.Equal(w.appended, []string{filepath.Dir(w.exe)}) {
		t.Fatalf("PATH appends = %v", w.appended)
	}

	before := []string{w.read(w.settings()), w.read(codexPath), w.read(cursorPath)}
	code, screen = w.run(ask(listPrompt, ""), ask(savePrompt, ""))
	saved := "Step 1 of 3: Settings (saved)\n\n" +
		list("  3. Jira token             ****\n  4. Confluence URL         not used\n  5. Bitbucket URL          "+srv.URL+"/git\n  6. Bitbucket project key  APP\n  7. Bitbucket token        ****\n  8. TLS verification       off\n  9. Load a team template\n") +
		warnings + "Press Enter to keep all values, or type a number to change one: \n\n" +
		"Step 2 of 3: Sign in\nJira (" + srv.URL + "/jira)\n  Using the saved token.\n  Checking ... Signed in as lee.\n" +
		"Bitbucket (" + srv.URL + "/git)\n  Using the saved token.\n  Checking ... Connected.\n\nStep 3 of 3: Agents\n"
	has(t, screen, saved, "Codex   registered\nCursor  registered\n")
	lacks(t, screen, "plain text", "[Y/n]", "replaced")
	after := []string{w.read(w.settings()), w.read(codexPath), w.read(cursorPath)}
	if code != 0 || !slices.Equal(before, after) || len(w.residue()) != 0 || onWindows && len(w.appended) != 1 {
		t.Fatalf("rerun: exit %d, changed=%t, residue=%v, appends=%v", code, !slices.Equal(before, after), w.residue(), w.appended)
	}
}

func sameJSON(t *testing.T, got, want string) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal([]byte(got), &a); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatal(err)
	}
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	if string(x) != string(y) {
		t.Fatalf("got %s\nwant %s", x, y)
	}
}

// S02, S03, S04 and rule 8: manual entry, legacy Jira, a suggested name and a blank password.
func TestManualEntryLegacyAndBlankPassword(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	code, screen := w.run(script([]step{
		ask(templateAsk, ""),
		ask("Jira URL: ", ""),
		ask("Confluence URL: ", ""),
		ask("Bitbucket URL: ", ""),
		ask("Jira URL: ", "jira.company.example"),
		ask("Jira URL: ", srv.URL+"/jira"),
		ask("[10.7]: ", "9"),
		ask("[10.7]: ", "LEGACY"),
		ask("Confluence URL: ", srv.URL+"/wiki"),
		ask("Bitbucket URL: ", ""),
		ask(listPrompt, "99"),
		ask(listPrompt, ""),
		ask("User name (press Enter to sign in later): ", "lee"),
		ask("Password: ", password),
		ask("[lee]: ", ""),
		ask("Password: ", ""),
		ask("(none = no agents): ", "7"),
		ask("(none = no agents): ", "codex"),
		ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	has(t, screen,
		"Type the address of each product. Press Enter to skip a product.\nJira URL: \n",
		"Enter at least one URL.\n",
		"The URL must start with https:// or http://.\nJira URL: ",
		"Jira version (10.7 = token, legacy = user name and password) [10.7]: ",
		"Type 10.7 or legacy, or press Enter.\n",
		"Type a number from 1 to 5, or press Enter.\n",
		"  Warning: Your password is saved in the same plain text file.\n  Press Enter to leave it out. You then give it to your agent when you sign in.\n  Password: "+stars(password)+"\n  Checking ... Signed in as lee.\n",
		"  User name (none = sign in later) [lee]: ",
		"  Not checked. No password is saved.\n",
		"No supported agent was found on this computer.\n\n  1. Claude Code\n  2. Codex\n  3. Cursor\n  4. Kiro\n  5. OMP\nAgents to set up, for example 2,3 (none = no agents): ",
		"Type numbers from 1 to 5 or names, for example 2,3, or none.\n",
		"\nConfluence has no saved password. Ask your agent to sign in to Confluence, or\nrun setup again to save a password.\n",
	)
	if n := strings.Count(screen, "Your password is saved in the same plain text file."); n != 2 {
		t.Fatalf("password warning shown %d times, want before each password prompt", n)
	}
	if n := strings.Count(screen, "Warning: Credentials are saved as plain text."); n != 1 {
		t.Fatalf("plain text warning shown %d times", n)
	}
	file := w.saved()
	if code != 0 || file.Jira.APIVersion != "legacy" || file.Jira.Username != "lee" || file.Jira.Password != password ||
		file.Confluence.Username != "lee" || file.Confluence.Password != "" {
		t.Fatalf("exit %d, saved %+v %+v", code, file.Jira, file.Confluence)
	}
	for _, r := range srv.seen() {
		if strings.HasPrefix(r, "/wiki") {
			t.Fatalf("blank password was still checked: %s", r)
		}
	}
}

// S24: a bad template is refused with one reason, never shows a value and asks again.
func TestBadTeamTemplate(t *testing.T) {
	w := newWorld(t)
	const leak = "rejected-value-sentinel"
	for name, body := range map[string]string{
		"secret.json":  `{"version":1,"jira":{"url":"https://jira.example","token":"` + leak + `"}}`,
		"broken.json":  `{"version":1,`,
		"unknown.json": `{"version":1,"jira":{"url":"https://jira.example","color":"` + leak + `"}}`,
		"scheme.json":  `{"version":1,"jira":{"url":"` + leak + `"}}`,
		"version.json": `{"version":2}`,
	} {
		w.write(filepath.Join(w.work, name), body)
	}
	code, screen := w.run(
		ask(templateAsk, "secret.json"), ask(templateAsk, "broken.json"), ask(templateAsk, "unknown.json"),
		ask(templateAsk, "scheme.json"), ask(templateAsk, "version.json"), ask(templateAsk, "absent.json"),
		keys(templateAsk, "\x03"),
	)
	again := templateAsk
	has(t, screen,
		"Cannot use this file: \"jira.token\" is not allowed.\nA team template must not contain tokens or passwords. Tell the person who sent it.\n"+again,
		"Cannot use this file: it is not valid JSON.\n"+again,
		"Cannot use this file: unknown field \"jira.color\".\n"+again,
		"Cannot use this file: \"jira.url\" must start with https:// or http://.\n"+again,
		"Cannot use this file: its version is not supported. Update atlassian-mcp first.\n"+again,
		"File not found: "+filepath.Join(w.work, "absent.json")+"\n"+again,
		"Setup stopped. No settings were saved.\n",
	)
	lacks(t, screen, leak)
	if code != 130 || w.read(w.settings()) != "" {
		t.Fatalf("exit %d", code)
	}
}

// S07: a rejected secret is asked again first; Enter opens the options.
func TestRejectedCredential(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(`{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `","apiVersion":"legacy","username":"lee","password":"wrong-one"}}`)
	before := w.read(w.settings())
	code, screen := w.run(
		ask(listPrompt, ""),
		ask("Password for lee (press Enter for other options): ", "wrong-two"),
		ask("Password for lee (press Enter for other options): ", ""),
		ask("Choose [1]: ", "2"),
		ask("[lee]: ", "kim"),
		ask("Password: ", "wrong-three"),
		ask("Password for kim (press Enter for other options): ", ""),
		ask("Choose [1]: ", "5"),
	)
	has(t, screen,
		"Checking ... Rejected (401). The user name or password is wrong.\n",
		"Jira may block sign-in after several failed tries.\n  Sign in to Jira in your browser first, then try again here.\n",
		"\n  1. Enter the password again\n  2. Change the user name\n  3. Continue without a saved password\n  4. Change settings\n  5. Stop without saving\n  Choose [1]: ",
		"Setup stopped. Your earlier settings were not changed.\nTo start again, run: ",
	)
	if first, _, _ := strings.Cut(screen, "wrong"); strings.Contains(first, "may block sign-in") {
		t.Fatal("lockout warning before the second rejection")
	}
	if code != 130 || w.read(w.settings()) != before {
		t.Fatalf("exit %d", code)
	}

	w = newWorld(t)
	team := w.template(`{"version":1,"bitbucket":{"url":"` + srv.URL + `","projectKey":"APP"}}`)
	code, screen = w.run(
		ask(templateAsk, team), ask(listPrompt, ""),
		ask("Token: ", "bad-token"),
		ask("Token (press Enter for other options): ", ""),
		ask("Choose [1]: ", "1"),
		ask("Token (press Enter for other options): ", ""),
		ask("Choose [1]: ", "2"),
		ask(listPrompt, ""),
		ask("Token: ", ""),
		ask("Choose [1]: ", "3"),
	)
	has(t, screen,
		"Checking ... Rejected (401). The token may be wrong, expired or revoked.\n",
		"\n  1. Enter the token again\n  2. Change settings\n  3. Stop without saving\n  Choose [1]: ",
		"Setup stopped. No settings were saved.\n",
	)
	if n := strings.Count(screen, "> Personal Access Token."); n < 3 {
		t.Fatalf("Bitbucket token guidance shown %d times, want at every token prompt", n)
	}
	if code != 130 || w.read(w.settings()) != "" {
		t.Fatalf("exit %d", code)
	}
}

// S08: network and unexpected answers; only an explicit choice continues unchecked.
func TestUncheckedProducts(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	closed := httptest.NewServer(nil)
	closed.Close()
	srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
		rw.WriteHeader(http.StatusNotFound)
		return true
	}
	team := w.template(`{"version":1,"jira":{"url":"` + closed.URL + `","apiVersion":"10.7"},"bitbucket":{"url":"` + srv.URL + `","projectKey":"APP"}}`)
	code, screen := w.run(script([]step{
		ask(templateAsk, team), ask(listPrompt, ""),
		ask("Token: ", jiraToken),
		ask("Choose [1]: ", ""), // try again
		ask("Choose [1]: ", "2"),
		ask("Token: ", bbToken),
		ask("Choose [1]: ", "2"),
		ask("(none = no agents): ", "none"),
		ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	has(t, screen,
		"Checking ... Could not reach "+closed.URL+".\n  Is your VPN on?\n  1. Try again\n  2. Continue without checking\n  3. Change settings\n  Choose [1]: ",
		"Checking ... Bitbucket gave an unexpected answer (404).\n  Use the base address only, without a page path.\n",
		"Not checked: Jira, Bitbucket. They may not work until you can reach them.\n",
		"\nDone.\n",
	)
	if code != 0 || w.saved().Jira.Token != jiraToken || w.saved().Bitbucket.Token != bbToken {
		t.Fatalf("exit %d", code)
	}
}

// S09: a redirect to another origin is never followed, shows only the origin and needs a new
// confirmed address before a credential is sent again.
func TestBlockedRedirect(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			w, srv, target := newWorld(t), newFakeServer(t, false), newFakeServer(t, false)
			srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
				to := strings.Replace(target.URL, "://", "://user-marker@", 1) + "/path-marker?q=query-marker#fragment-marker"
				http.Redirect(rw, r, to, status)
				return true
			}
			team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7"}}`)
			code, screen := w.run(script([]step{
				ask(templateAsk, team), ask(listPrompt, ""),
				ask("Token: ", jiraToken),
				ask("Jira URL (none = do not use Jira): ", ""),
				see("Jira URL (none = do not use Jira): ", func() {}),
				ask("Jira URL (none = do not use Jira): ", target.URL),
				see("Check them now.", func() {
					if n := len(target.seen()); n != 0 {
						t.Errorf("target got %d requests before confirmation", n)
					}
				}),
				ask(listPrompt, ""),
				ask("Token: ", jiraToken),
				ask("(none = no agents): ", "none"),
				ask(savePrompt, ""),
			}, pathAnswer("n"))...)
			has(t, screen,
				"Checking ... Stopped. This address redirects to a different one:\n    from  "+srv.URL+"\n    to    "+target.URL+
					"\n  Your token was not sent to the second address.\n  Enter the final base address of Jira. Ask your team if you are not sure.\n  Jira URL (none = do not use Jira): ",
				"  The URL changed. You will enter the token again.\n",
			)
			lacks(t, screen, "user-marker", "path-marker", "query-marker", "fragment-marker", "Continue without")
			if code != 0 || len(srv.seen()) != 1 || w.saved().Jira.URL != target.URL {
				t.Fatalf("exit %d, origin requests %d", code, len(srv.seen()))
			}
		})
	}
}

// S10, S11 and A9: certificate failure with verification on.
func TestUntrustedCertificate(t *testing.T) {
	srv := newFakeServer(t, true)
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	template := `{"version":1,"tlsVerify":true,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7"}}`
	menu := "Checking ... The server certificate is not trusted.\n  1. Enter a CA file (your IT team can give you this file)\n  2. Try again\n  3. Continue without checking. Jira will not work until this is fixed.\n  4. Change settings\n  Choose [1]: "

	t.Run("continue without checking", func(t *testing.T) {
		w := newWorld(t)
		team := w.template(template)
		code, screen := w.run(script([]step{
			ask(templateAsk, team), ask(listPrompt, ""),
			ask("Token: ", jiraToken),
			ask("Choose [1]: ", "3"),
			ask("(none = no agents): ", "none"),
			ask(savePrompt, ""),
		}, pathAnswer("n"))...)
		has(t, screen, menu, "Jira CA file", "system default", "Not checked: Jira. It may not work until you can reach it.\n")
		lacks(t, screen, "TLS verification is off")
		if code != 0 || !*w.saved().TLSVerify || len(srv.seen()) != 0 {
			t.Fatalf("exit %d, requests %d", code, len(srv.seen()))
		}
	})

	t.Run("CA file", func(t *testing.T) {
		w := newWorld(t)
		team := w.template(template)
		w.write(filepath.Join(w.work, "bad.pem"), "not a certificate")
		w.write(filepath.Join(w.home, "company ca.pem"), ca)
		code, screen := w.run(script([]step{
			ask(templateAsk, team), ask(listPrompt, ""),
			ask("Token: ", jiraToken),
			ask("Choose [1]: ", ""),
			ask("CA file for Jira: ", "bad.pem"),
			ask("CA file for Jira: ", `"~/company ca.pem"`),
			ask("(none = no agents): ", "none"),
			ask(savePrompt, ""),
		}, pathAnswer("n"))...)
		has(t, screen, "Cannot read a certificate from this file.\n", "Signed in as lee.")
		if code != 0 || w.saved().Jira.CAFile != filepath.Join(w.home, "company ca.pem") {
			t.Fatalf("exit %d, CA %q", code, w.saved().Jira.CAFile)
		}
	})

	t.Run("turning verification off needs y", func(t *testing.T) {
		before := len(srv.seen())
		w := newWorld(t)
		team := w.template(template)
		code, screen := w.run(
			ask(templateAsk, team),
			ask(listPrompt, "6"), // TLS verification
			ask("[y/N]: ", ""),
			see("TLS verification       on", func() {}),
			ask(listPrompt, "6"),
			ask("[y/N]: ", "y"),
			see("TLS verification       off", func() {}),
			keys(listPrompt, "\x04"),
		)
		has(t, screen, "Turn off TLS verification? Credentials could be stolen on the network. [y/N]: ", tlsWarning)
		if code != 130 || len(srv.seen()) != before {
			t.Fatalf("exit %d", code)
		}
	})
}

// S05, S06, rules 16 and 17, DA-4: editing saved settings.
func TestEditSavedSettings(t *testing.T) {
	w, srv, other := newWorld(t), newFakeServer(t, false), newFakeServer(t, false)
	w.saveSettings(`{"version":1,"tlsVerify":false,"logLevel":"debug","requestTimeout":"45s",
"jira":{"url":"` + srv.URL + `","apiVersion":"10.7","token":"` + jiraToken + `","maxAttachmentBytes":2048},
"confluence":{"url":"` + srv.URL + `","username":"lee","password":"` + password + `"}}`)
	team := w.template(`{"version":1,"confluence":{"url":"` + other.URL + `"}}`)
	code, screen := w.run(script([]step{
		ask(listPrompt, "1"),
		ask("["+srv.URL+"]: ", other.URL),
		see("Check them now.", func() {}),
		ask(listPrompt, "1"),
		ask("["+other.URL+"]: ", srv.URL+"/"), // back to the saved server
		ask(listPrompt, "3"),                  // token
		ask(listPrompt, "6"),                  // Confluence password
		ask("Choose [1]: ", "3"),
		ask(listPrompt, "8"), // load a team template
		ask(templateAsk, team),
		ask(listPrompt, ""),
		ask("New Jira token (press Enter to keep the saved one): ", ""),
		ask("User name", ""),
		ask("Password: ", ""),
		ask("(none = no agents): ", "none"),
		ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	has(t, screen,
		"The saved Jira token is for the old URL. You will enter a new one in step 2.\n",
		"  3. Jira token             ****\n",
		"Confluence password:\n  1. Keep the saved password\n  2. Enter a new password\n  3. Remove the saved password\nChoose [1]: ",
	)
	lacks(t, screen, "New Confluence")
	file := w.saved()
	if code != 0 || file.Jira.Token != jiraToken || file.LogLevel != "debug" || file.RequestTimeout != "45s" ||
		file.Jira.MaxAttachmentBytes == nil || *file.Jira.MaxAttachmentBytes != 2048 ||
		file.Confluence.URL != other.URL || file.Confluence.Password != "" {
		t.Fatalf("exit %d, saved %+v %+v\n%s", code, file.Jira, file.Confluence, screen)
	}
	for _, r := range other.seen() {
		if strings.Contains(r, "Basic") || strings.Contains(r, jiraToken) {
			t.Fatalf("a saved credential went to another server: %s", r)
		}
	}
}

// S12 and A2: only variables of the same server are offered, by name; the advice appears also
// after a decline.
func TestEnvironmentCredentials(t *testing.T) {
	for _, answer := range []string{"", "n"} {
		t.Run("answer "+answer, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.env["JIRA_BASE_URL"] = srv.URL
			w.env["JIRA_ACCESS_TOKEN"] = jiraToken
			w.env["BITBUCKET_BASE_URL"] = "https://elsewhere.example"
			w.env["BITBUCKET_BEARER_TOKEN"] = "other-server-token"
			team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7"},"bitbucket":{"url":"` + srv.URL + `","projectKey":"APP"}}`)
			steps := []step{ask(templateAsk, team), ask(listPrompt, ""), ask("Use it? [Y/n]: ", answer)}
			if answer == "n" {
				steps = append(steps, ask("Token: ", jiraToken))
			}
			code, screen := w.run(script(steps, []step{ask("Token: ", bbToken), ask("(none = no agents): ", "none"), ask(savePrompt, "")}, pathAnswer("n"))...)
			has(t, screen, "  Found JIRA_ACCESS_TOKEN in your environment for this URL.\n  Use it? [Y/n]: ",
				"\nYour old environment variables are still set. The registered agents do not need\nthem now. Keep them if another tool uses them. To remove them, ")
			if onWindows {
				has(t, screen, "run:\n  [Environment]::SetEnvironmentVariable('JIRA_ACCESS_TOKEN', $null, 'User')\n  [Environment]::SetEnvironmentVariable('JIRA_BASE_URL', $null, 'User')\n")
			} else {
				has(t, screen, "delete their\n\"export\" lines from your shell profile (for example ~/.bashrc), then open a new\nterminal: JIRA_ACCESS_TOKEN, JIRA_BASE_URL")
			}
			lacks(t, screen, "Found BITBUCKET", "other-server-token", "SetEnvironmentVariable('CONFLUENCE")
			if code != 0 || w.saved().Jira.Token != jiraToken || w.saved().Bitbucket.Token != bbToken {
				t.Fatalf("exit %d", code)
			}
		})
	}
}

// S13, rule 2 and REQ-025: another tool's entry and damaged files.
func TestExistingEntriesAndDamagedFiles(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	w.found = []string{"codex", "cursor", "kiro", "omp"}
	cursor := filepath.Join(w.home, ".cursor", "mcp.json")
	kiro := filepath.Join(w.home, ".kiro", "settings", "mcp.json")
	omp := filepath.Join(w.home, ".omp", "agent", "mcp.json")
	codex := filepath.Join(w.home, ".codex", "config.toml")
	foreign := `{"mcpServers":{"atlassian":{"command":"/opt/tools/docker","args":["run","--token","foreign-secret"]}}}`
	w.write(cursor, foreign)
	w.write(kiro, `{"mcpServers":`)
	w.write(codex, "[broken")
	w.write(omp, `{"disabledServers":["atlassian"]}`)
	code, screen := w.run(script([]step{
		ask(listPrompt, ""), ask(savePrompt, ""),
		ask(savePrompt, ""),
		ask("[y/N]: ", ""),
	}, pathAnswer("n"))...)
	has(t, screen,
		"\nKiro cannot be set up. This file is not valid JSON:\n  "+kiro+"\nSetup will not change it. Fix the file, then run setup again.\n",
		"Codex cannot be set up. This file is not valid TOML:\n  "+codex+"\n",
		"Cursor already has an \"atlassian\" entry that this tool did not create.\n  File:     "+cursor+"\n  Program:  docker\nReplace it? The old entry will be lost. [y/N]: \nCursor was not changed.\n",
		"Warning: OMP has atlassian disabled. To enable it, run in OMP: /mcp enable atlassian\n",
		"1. Agents               Cursor, OMP",
	)
	lacks(t, screen, "foreign-secret", "/opt/tools")
	if code != 0 || w.read(cursor) != foreign || w.read(kiro) != `{"mcpServers":` || w.read(codex) != "[broken" {
		t.Fatalf("exit %d, or an excluded or declined file changed", code)
	}
	for _, damaged := range []string{kiro, codex} {
		if err := os.Remove(damaged); err != nil {
			t.Fatal(err)
		}
	}

	code, screen = w.run(script([]step{
		ask(listPrompt, ""), ask(savePrompt, "1"),
		ask("Agents to set up", "Cursor"),
		ask(savePrompt, ""),
		ask("[y/N]: ", "y"),
	}, pathAnswer("n"))...)
	has(t, screen, "OMP keeps its current entry. Setup does not remove entries.\n", "Cursor  registered (replaced the old entry)\n")
	lacks(t, w.read(cursor), "docker", "foreign-secret")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
}

// S14, S15 and REQ-023/026: project scope.
func TestProjectScope(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	w.found = []string{"claude", "codex"}
	name := "atlassian-mcp"
	if onWindows {
		name += ".exe"
	}
	codex := filepath.Join(w.work, ".codex", "config.toml")
	w.write(codex, "# BEGIN atlassian-mcp managed block\n[mcp_servers.atlassian]\ncommand = '"+filepath.Join(w.home, ".local", "bin", name)+
		"'\nargs = []\n[mcp_servers.atlassian.env]\nJIRA_ACCESS_TOKEN = \"old-project-token\"\n# END atlassian-mcp managed block\n")
	w.work = w.home // no default folder at home
	project := filepath.Dir(filepath.Dir(codex))
	code, screen := w.run(script([]step{
		ask(listPrompt, ""),
		ask(savePrompt, "2"),
		ask("Choose [1]: ", "2"),
		ask("Project folder: ", ""),
		ask("Project folder: ", w.home),
		ask("Project folder: ", project),
		ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	has(t, screen,
		"Use in:\n  1. All your projects (user scope)\n  2. One project only (project scope). Setup adds an entry to this project's\n     agent files. The new Atlassian entry contains no URL, user name or token.\nChoose [1]: ",
		"one project only: "+project,
		"Claude Code  registered in "+filepath.Join(project, ".mcp.json")+"\nBefore you commit this file, check it for tokens from other tools.\n",
		"Codex        registered in "+codex+" (replaced the old entry)\nBefore you commit this file, check it for tokens from other tools.\nRemoved an old token from "+codex+".\nIf that file was ever committed, revoke the token and create a new one.\n",
		"Teammates who use this project must also install atlassian-mcp.\n",
	)
	if onWindows {
		has(t, screen, "Add "+filepath.Dir(w.exe)+" to your user PATH?\nAgents in this project cannot start atlassian-mcp without it. [Y/n]: ", "PATH was not changed.\n",
			"Warning: atlassian-mcp is not on your PATH. Claude Code and Codex cannot start it in this\nproject until you add this folder to your user PATH:\n  "+filepath.Dir(w.exe)+"\n")
	} else {
		has(t, screen, "Warning: atlassian-mcp is not on your PATH. Claude Code and Codex cannot start it in this\nproject until you add this line to your shell profile (for example ~/.bashrc):\n  export PATH=\"$HOME/.local/bin:$PATH\"\n",
			"  1. Add the line above, then open a new terminal.\n")
	}
	lacks(t, screen, "old-project-token")
	for _, path := range []string{codex, filepath.Join(project, ".mcp.json")} {
		content := w.read(path)
		for _, personal := range []string{w.home, srv.URL, "lee", jiraToken, bbToken, "old-project-token"} {
			// The project folder of this test lies beside the home folder, so no path may match.
			if strings.Contains(content, personal) {
				t.Fatalf("%s holds %q:\n%s", path, personal, content)
			}
		}
		for _, want := range []string{"atlassian-mcp", "--config", "~/.atlassian-mcp/credentials.json"} {
			if !strings.Contains(content, want) {
				t.Fatalf("%s lacks %q:\n%s", path, want, content)
			}
		}
	}
	if code != 0 || w.read(filepath.Join(w.home, ".codex", "config.toml")) != "" {
		t.Fatalf("exit %d or user files written for project scope", code)
	}

	// A second run changes nothing, so it gives no commit advice.
	w.work = project
	code, screen = w.run(script([]step{
		ask(listPrompt, ""), ask(savePrompt, "2"), ask("Choose [1]: ", "2"),
		ask("Project folder ["+project+"]: ", ""), ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	lacks(t, screen, "Before you commit", "Removed an old token")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
}

// claudeFake answers "claude mcp get|remove|add" for the user scope.
type claudeFake struct {
	command string // empty: no entry
	failAdd bool
	calls   []string
}

func (c *claudeFake) run(args []string) (string, error) {
	c.calls = append(c.calls, strings.Join(args, " "))
	switch args[1] {
	case "get":
		if c.command == "" {
			return `No MCP server named "atlassian".`, errors.New("exit 1")
		}
		return "atlassian:\n  Scope: User config\n  Type: stdio\n  Command: " + c.command + "\n  Args: --config ~/.atlassian-mcp/credentials.json\n  Environment:\n", nil
	case "remove":
		c.command = ""
	case "add":
		if c.failAdd {
			return "claude-output-secret", errors.New("exit 1")
		}
		c.command = args[slices.Index(args, "--")+1]
	}
	return "", nil
}

// S16: partial failures report what was saved, exit 1 and never show command output.
func TestPartialFailures(t *testing.T) {
	setup := func(t *testing.T) (*world, []step) {
		w, srv := newWorld(t), newFakeServer(t, false)
		w.saveSettings(savedDoc(srv.URL))
		return w, []step{ask(listPrompt, ""), ask(savePrompt, "")}
	}

	t.Run("claude add fails after remove", func(t *testing.T) {
		w, steps := setup(t)
		w.found = []string{"claude", "codex"}
		claude := &claudeFake{command: filepath.Join(w.home, "elsewhere", "other-tool"), failAdd: true}
		w.claude = claude.run
		code, screen := w.run(script(steps, []step{ask("[y/N]: ", "y")}, pathAnswer("n"))...)
		has(t, screen,
			"\nSaved "+w.settings()+"\nClaude Code  FAILED: the \"claude\" command returned an error\nIts old \"atlassian\" entry was removed.\nCodex        registered\n",
			"\nSetup is not complete. Your settings are saved.\n  1. Check that this command works: claude --version\n",
			"Press Enter to keep your saved values.\nCodex is ready after you close and reopen it.\n",
		)
		lacks(t, screen, "claude-output-secret", "Done.")
		if code != 1 {
			t.Fatalf("exit %d", code)
		}
		want := "mcp add --transport stdio --scope user atlassian -- " + w.exe + " --config ~/.atlassian-mcp/credentials.json"
		if !slices.Contains(claude.calls, want) || !slices.Contains(claude.calls, "mcp remove --scope user atlassian") {
			t.Fatalf("claude calls = %q", claude.calls)
		}
	})

	t.Run("claude adds a new entry", func(t *testing.T) {
		w, steps := setup(t)
		w.found = []string{"claude"}
		claude := &claudeFake{}
		w.claude = claude.run
		code, screen := w.run(script(steps, pathAnswer("n"))...)
		has(t, screen, "Claude Code  registered\n")
		if code != 0 || claude.command != w.exe {
			t.Fatalf("exit %d, command %q", code, claude.command)
		}
	})

	t.Run("agent file cannot be written", func(t *testing.T) {
		w, steps := setup(t)
		w.found = []string{"codex", "cursor"}
		cursor := filepath.Join(w.home, ".cursor", "mcp.json")
		w.write(cursor, `{"mcpServers":{}}`)
		w.replace = func(from, to string) error {
			if to == cursor || filepath.Base(to) == "mcp.json" {
				return errors.New("injected")
			}
			return os.Rename(from, to)
		}
		code, screen := w.run(script(steps, pathAnswer("n"))...)
		has(t, screen, "Codex   registered\nCursor  FAILED: the file could not be written\n",
			"Setup is not complete. Your settings are saved.\n  1. Check that you can change this file: ")
		entries, _ := os.ReadDir(filepath.Dir(cursor))
		if code != 1 || w.read(cursor) != `{"mcpServers":{}}` || len(entries) != 1 {
			t.Fatalf("exit %d, entries %d", code, len(entries))
		}
	})

	// S14 and S16: agents of the project start the program by name, so the PATH comes first.
	t.Run("project without the program on PATH", func(t *testing.T) {
		w, steps := setup(t)
		w.found = []string{"codex", "cursor"}
		w.replace = func(from, to string) error {
			if filepath.Base(to) == "mcp.json" {
				return errors.New("injected")
			}
			return os.Rename(from, to)
		}
		steps = []step{steps[0], ask(savePrompt, "2"), ask("Choose [1]: ", "2"), ask("Project folder ["+w.work+"]: ", ""), steps[1]}
		code, screen := w.run(script(steps, pathAnswer("n"))...)
		first := "Add the line above, then open a new terminal."
		if onWindows {
			first = "Add the folder above, then open a new terminal."
		}
		has(t, screen, "Setup is not complete. Your settings are saved.\n  1. "+first+"\n  2. Check that you can change this file: "+
			filepath.Join(w.work, ".cursor", "mcp.json")+"\n", "\nAfter step 1, close and reopen Codex.\n")
		lacks(t, screen, "is ready after", "are ready after", "Done.")
		if code != 1 {
			t.Fatalf("exit %d\n%s", code, screen)
		}
	})

	t.Run("PATH write fails", func(t *testing.T) {
		if !onWindows {
			t.Skip("Linux never writes the PATH")
		}
		w, steps := setup(t)
		w.found = []string{"codex"}
		w.pathErr = errors.New("injected")
		code, screen := w.run(script(steps, pathAnswer(""))...)
		has(t, screen, "Codex   registered\nPATH    FAILED: your user PATH could not be changed\n", "Setup is not complete. Your settings are saved.\n")
		if code != 1 {
			t.Fatalf("exit %d", code)
		}
	})
}

type storeHook struct {
	*fileStore
	before func()
	checks func() error
}

func (s storeHook) save(data []byte) error {
	if s.before != nil {
		s.before()
	}
	return s.fileStore.save(data)
}

func (s storeHook) check() (bool, error) {
	if s.checks != nil {
		if err := s.checks(); err != nil {
			return false, err
		}
	}
	return s.fileStore.check()
}

// S17: messages for storage that setup must not use.
func TestUnsafeStorageMessages(t *testing.T) {
	for name, tc := range map[string]struct {
		reason unsafeReason
		line   string
	}{
		"other owner": {otherOwner, "This folder belongs to another user.\n"},
		"link":        {notPlain, "This is not a normal folder, for example a link.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dir := filepath.Dir(w.settings())
			w.wrapStore = func(f *fileStore) store {
				return storeHook{fileStore: f, checks: func() error { return &unsafeError{path: dir, reason: tc.reason} }}
			}
			code, screen := w.run()
			has(t, screen, "Setup cannot save your credentials safely. Other users may be able to read:\n  "+dir+"\nNo new credentials were saved.\n"+tc.line+"Rename or delete this folder, then run setup again.\n")
			lacks(t, screen, "chmod", "Step 1")
			if code != 1 {
				t.Fatalf("exit %d", code)
			}
		})
	}
}

// VP-005: a failure at any point of the save keeps the earlier settings, leaves no new secret
// behind and registers nothing.
func TestSaveFailuresKeepEarlierSettings(t *testing.T) {
	faults := map[string]func(t *testing.T, f *fileStore){
		"sync": func(_ *testing.T, f *fileStore) { f.sync = func(*os.File) error { return errors.New("injected") } },
		"replace": func(_ *testing.T, f *fileStore) {
			f.replace = func(string, string) error { return errors.New("injected") }
		},
		"partial replace": func(t *testing.T, f *fileStore) {
			first := true
			f.replace = func(from, to string) error {
				if first {
					first = false
					if err := os.Remove(to); err != nil {
						t.Error(err)
					}
					return errors.New("injected")
				}
				return movePrivate(from, to)
			}
		},
		"read back": func(_ *testing.T, f *fileStore) {
			first := true
			f.replace = func(from, to string) error {
				if err := movePrivate(from, to); err != nil || !first {
					return err
				}
				first = false
				return os.WriteFile(to, []byte("damaged"), 0o600)
			}
		},
		"new file not private": func(_ *testing.T, f *fileStore) {
			inspect := f.inspect
			f.inspect = func(path string, dir bool) error {
				if strings.HasSuffix(path, ".tmp") {
					return &unsafeError{path: path, reason: openToOthers}
				}
				return inspect(path, dir)
			}
		},
	}
	for name, fault := range faults {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			before := w.read(w.settings())
			w.found = []string{"codex"}
			srv.accept = append(srv.accept, "new-"+bbToken)
			w.wrapStore = func(f *fileStore) store { fault(t, f); return f }
			code, screen := w.run(script([]step{ask(listPrompt, "7"), ask(listPrompt, ""), ask("Token", "new-"+bbToken), ask(savePrompt, "")}, pathAnswer("n"))...)
			has(t, screen, "No new credentials were saved.\n", "Your earlier settings were not changed.\n")
			lacks(t, screen, "Rename or delete", "registered", "Saved ")
			if code != 1 || w.read(w.settings()) != before || len(w.residue()) != 0 || w.read(filepath.Join(w.home, ".codex", "config.toml")) != "" {
				t.Fatalf("exit %d, settings changed=%t, residue=%v", code, w.read(w.settings()) != before, w.residue())
			}
		})
	}
}

// S17: a damaged saved file is kept unless the user chooses to start again.
func TestDamagedSavedSettings(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	if err := os.WriteFile(w.settings(), []byte("{damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	message := "Cannot read your saved settings:\n  " + w.settings() + "\n  1. Stop. Do not change the file.\n  2. Start again. The file is replaced when you save.\nChoose [1]: "
	code, screen := w.run(ask("Choose [1]: ", ""))
	has(t, screen, message, "Setup stopped. Your earlier settings were not changed.\n")
	if code != 1 || w.read(w.settings()) != "{damaged" {
		t.Fatalf("exit %d", code)
	}
	team := w.template(`{"version":1,"bitbucket":{"url":"` + srv.URL + `","projectKey":"APP"}}`)
	code, _ = w.run(script([]step{
		ask("Choose [1]: ", "2"), ask(templateAsk, team), ask(listPrompt, ""),
		see("Token: ", func() {
			if w.read(w.settings()) != "{damaged" {
				t.Error("replaced before saving")
			}
		}),
		ask("Token: ", bbToken), ask("(none = no agents): ", "none"), ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	if code != 0 || w.saved().Bitbucket.Token != bbToken {
		t.Fatalf("exit %d", code)
	}
}

// S18: no terminal, or input that cannot be hidden.
func TestNoUsableTerminal(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errNoTerminal, "Setup needs an interactive terminal. No settings were saved.\nOn Windows, use PowerShell. In CI, do not run setup: start atlassian-mcp with\nenvironment variables.\n"},
		{errCannotHide, "Setup cannot hide what you type in this terminal. No settings were saved.\n"},
	} {
		w := newWorld(t)
		sys := w.system(&scriptConsole{})
		sys.openConsole = func() (console, error) { return nil, tc.err }
		var stderr strings.Builder
		if code := sys.run(context.Background(), &stderr); code != 1 || stderr.String() != tc.want {
			t.Errorf("exit %d, stderr %q", code, stderr.String())
		}
		if _, err := os.Stat(filepath.Dir(w.settings())); !errors.Is(err, os.ErrNotExist) {
			t.Error("settings folder created without a terminal")
		}
	}
}

// Rule 20 and VP-004: Ctrl+C at every prompt cancels before anything is written.
func TestCancelAtEveryPrompt(t *testing.T) {
	srv := newFakeServer(t, false)
	other := newFakeServer(t, false)
	other.override = func(rw http.ResponseWriter, r *http.Request) bool { rw.WriteHeader(404); return true }
	redirect := newFakeServer(t, false)
	redirect.override = func(rw http.ResponseWriter, r *http.Request) bool {
		http.Redirect(rw, r, srv.URL, 302)
		return true
	}
	foreign := `{"mcpServers":{"atlassian":{"command":"docker"}}}`
	flows := map[string]struct {
		prepare func(w *world)
		steps   []step
	}{
		"manual": {func(w *world) {
			w.found = []string{"cursor"}
			w.write(filepath.Join(w.home, ".cursor", "mcp.json"), foreign)
		}, script([]step{
			ask(templateAsk, ""),
			ask("Jira URL: ", srv.URL), ask("[10.7]: ", "legacy"), ask("Confluence URL: ", other.URL), ask("Bitbucket URL: ", redirect.URL), ask("project key: ", "APP"),
			ask(listPrompt, ""),
			ask("User name", "lee"), ask("Password: ", "wrong"),
			ask("Password for lee", ""), ask("Choose [1]: ", "1"), ask("Password for lee", password),
			ask("[lee]: ", ""), ask("Password: ", password), ask("Choose [1]: ", "2"),
			ask("Token: ", bbToken), ask("do not use Bitbucket): ", srv.URL),
			ask(listPrompt, ""), ask("Choose [1]: ", "2"), ask("Token: ", bbToken),
			ask(savePrompt, "1"), ask("(none = no agents) [3]: ", ""),
			ask(savePrompt, "2"), ask("Choose [1]: ", ""),
			ask(savePrompt, "3"), ask("Bitbucket user (none = leave empty) [lee]: ", ""),
			ask(savePrompt, ""),
			ask("[y/N]: ", "n"),
		}, pathAnswer("n"))},
		"saved": {func(w *world) { w.saveSettings(savedDoc(srv.URL)) }, []step{
			ask(listPrompt, "3"), ask(listPrompt, "1"), ask("["+srv.URL+"/jira]: ", ""),
			ask(listPrompt, "8"), // TLS on
			ask(listPrompt, "4"), ask("CA file (none", ""), ask(listPrompt, "10"), ask("[y/N]: ", "y"),
			ask(listPrompt, "9"), ask(templateAsk, ""), ask(listPrompt, ""),
			ask("New Jira token", ""), ask("(none = no agents): ", "none"), ask(savePrompt, "2"), ask("Choose [1]: ", "2"), ask("Project folder", ""), ask(savePrompt, ""),
		}},
	}
	for name, flow := range flows {
		var prompts []int
		for i, s := range flow.steps {
			if s.do == nil && !(onWindows && strings.HasSuffix(s.expect, "[Y/n]: ") && name == "saved") {
				prompts = append(prompts, i)
			}
		}
		for _, i := range prompts {
			t.Run(name+" "+strconv.Itoa(i)+" "+flow.steps[i].expect, func(t *testing.T) {
				w := newWorld(t)
				flow.prepare(w)
				before := w.snapshot()
				steps := append(slices.Clone(flow.steps[:i]), keys(flow.steps[i].expect, "typed\x03"))
				code, screen := w.run(steps...)
				has(t, screen, "Setup stopped. ", "To start again, run: ")
				if after := w.snapshot(); code != 130 || after != before || len(w.appended) != 0 {
					t.Fatalf("exit %d, files changed=%t\n%s", code, after != before, screen)
				}
			})
		}
	}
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

// Rule 20: Ctrl+D and a closed input cancel like Ctrl+C.
func TestEndOfInput(t *testing.T) {
	for name, last := range map[string]step{"ctrl+d": keys(templateAsk, "\x04"), "closed": {expect: templateAsk, eof: true}} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			code, screen := w.run(last)
			command := w.exe + "\" setup"
			if !onWindows {
				command = "~/.local/bin/atlassian-mcp setup"
			}
			has(t, screen, "Setup stopped. No settings were saved.\nTo start again, run: ", command)
			if code != 130 {
				t.Fatalf("exit %d", code)
			}
		})
	}
}

// Rule 20: a cancel while a connection check runs, as a signal or as typed input.
func TestCancelDuringCheck(t *testing.T) {
	for _, how := range []string{"signal", "typed"} {
		t.Run(how, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			before := w.snapshot()
			release := make(chan struct{})
			t.Cleanup(func() { close(release) })
			var con *scriptConsole
			srv.override = func(http.ResponseWriter, *http.Request) bool {
				if how == "signal" {
					w.cancel()
				} else {
					con.in <- []byte{3}
				}
				select {
				case <-release:
				case <-time.After(500 * time.Millisecond):
				}
				return false
			}
			con = &scriptConsole{steps: []step{ask(listPrompt, "")}, in: make(chan []byte, 4), done: make(chan struct{})}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			w.cancel = cancel
			code := w.system(con).run(ctx, io.Discard)
			screen := con.screen.String()
			has(t, screen, "Setup stopped. Your earlier settings were not changed.\n")
			lacks(t, screen, "Step 3", "Choose [1]", "Signed in")
			if code != 130 || con.restored != 1 || w.snapshot() != before || len(srv.seen()) != 1 {
				t.Fatalf("exit %d, requests %d\n%s", code, len(srv.seen()), screen)
			}
		})
	}
}

// Rule 20: an interrupt while saving finishes the current file and lists the rest.
func TestCancelWhileSaving(t *testing.T) {
	for _, phase := range []string{"settings", "first agent", "last agent with PATH"} {
		t.Run(phase, func(t *testing.T) {
			if phase == "last agent with PATH" && !onWindows {
				t.Skip("Linux never writes the PATH")
			}
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			w.found = []string{"codex", "cursor"}
			calls := 0
			w.replace = func(from, to string) error {
				calls++
				if phase == "first agent" && calls == 1 || phase == "last agent with PATH" && calls == 2 {
					w.cancel()
				}
				return replaceFile(from, to)
			}
			if phase == "settings" {
				w.wrapStore = func(f *fileStore) store { return storeHook{fileStore: f, before: func() { w.cancel() }} }
			}
			code, screen := w.run(script([]step{ask(listPrompt, "3"), ask(listPrompt, ""), ask("New Jira token", jiraToken), ask(savePrompt, "")}, pathAnswer(""))...)
			done, open := w.settings(), "Codex, Cursor"
			switch phase {
			case "first agent":
				done, open = done+", Codex", "Cursor"
			case "last agent with PATH":
				done, open = done+", Codex, Cursor", "PATH"
			}
			if onWindows && phase != "last agent with PATH" {
				open += ", PATH"
			}
			has(t, screen, "\nSetup stopped before it was complete.\n  Done:      "+done+"\n  Not done:  "+open+"\nTo finish, run: ")
			codex, cursor := w.read(filepath.Join(w.home, ".codex", "config.toml")), w.read(filepath.Join(w.home, ".cursor", "mcp.json"))
			if code != 130 || (codex != "") != (phase != "settings") || (cursor != "") != (phase == "last agent with PATH") || len(w.appended) != 0 {
				t.Fatalf("exit %d codex=%t cursor=%t\n%s", code, codex != "", cursor != "", screen)
			}
			w.saved()
		})
	}
}

// Rules 9 to 11: stars per character, Backspace, the Ctrl+V fallback, escape keys, and no
// queued input answering a later question.
func TestMaskedInput(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	secret := "none-long-ü€漢𝄞-" + strings.Repeat("x", 200)
	srv.accept = []string{secret, "none"}
	team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7"},"bitbucket":{"url":"` + srv.URL + `","projectKey":"APP"}}`)
	w.cols = 40
	code, screen := w.run(script([]step{
		ask(templateAsk, team), ask(listPrompt, ""),
		// Ctrl+V, an arrow key, Backspace over wrapped rows, then pasted extra lines.
		keys("Token: ", "ab\x7f\x08\x16\x1b[A"+secret+strings.Repeat("y", 50)+strings.Repeat("\x7f", 50)+"\r\ny\r\n2\r\n\r\n"),
		keys("Repository write.\n  Token: ", "none\r\n\r\n"),
		see("(none = no agents): ", func() {}),
		ask("(none = no agents): ", "none"),
		see(savePrompt, func() {
			if w.read(w.settings()) != "" {
				t.Error("queued input saved the settings")
			}
		}),
		ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	has(t, screen, "\nCtrl+V does not work here. Right-click to paste.\n  Token: ")
	lacks(t, screen, "漢", "xxxx", "\x16", "\x1b")
	file := w.saved()
	if code != 0 || file.Jira.Token != secret || file.Bitbucket.Token != "none" {
		t.Fatalf("exit %d, stored token lengths %d/%d\n%s", code, len(file.Jira.Token), len(file.Bitbucket.Token), screen)
	}
}

// Enters typed while a check runs do not answer the menu that follows it.
func TestInputDuringSlowCheckIsDropped(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	var con *scriptConsole
	srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
		con.in <- []byte("\r\r\r2\r")
		time.Sleep(100 * time.Millisecond)
		rw.WriteHeader(404)
		return true
	}
	con = &scriptConsole{steps: []step{ask(listPrompt, ""), ask("Choose [1]: ", "3"), keys(listPrompt, "\x03")}, in: make(chan []byte, 16), done: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	code := w.system(con).run(ctx, io.Discard)
	screen := con.screen.String()
	if code != 130 || len(con.steps) != 0 || len(srv.seen()) != 1 || ctx.Err() != nil {
		t.Fatalf("exit %d, %d steps left, %d requests\n%s", code, len(con.steps), len(srv.seen()), screen)
	}
}

// A9 and REQ-016: 403 and an anonymous Confluence answer are rejections, and another context path
// on the same host is another address for the saved credential.
func TestRejectedAnswersAndContextPath(t *testing.T) {
	for name, override := range map[string]func(http.ResponseWriter, *http.Request) bool{
		"403": func(rw http.ResponseWriter, _ *http.Request) bool { rw.WriteHeader(http.StatusForbidden); return true },
		"anonymous": func(rw http.ResponseWriter, _ *http.Request) bool {
			io.WriteString(rw, `{"type":"anonymous"}`)
			return true
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(`{"version":1,"confluence":{"url":"` + srv.URL + `/wiki","username":"lee","password":"` + password + `"}}`)
			srv.override = override
			code, screen := w.run(
				ask(listPrompt, "2"),
				ask("/wiki]: ", srv.URL+"/other-wiki"),
				see("Check them now.", func() {}),
				ask(listPrompt, "2"),
				ask("/other-wiki]: ", srv.URL+"/wiki"),
				ask(listPrompt, ""),
				keys("Password for lee (press Enter for other options): ", "\x03"),
			)
			has(t, screen, "The saved Confluence password is for the old URL. You will enter a new one in step 2.\n",
				"The user name or password is wrong.\n")
			if code != 130 || len(srv.seen()) != 1 || !strings.HasPrefix(srv.seen()[0], "/wiki/") {
				t.Fatalf("exit %d, requests %v", code, srv.seen())
			}
		})
	}
}

// REQ-024 and S13: a command line with arguments shows the program only.
func TestForeignCommandLineShowsOnlyTheProgram(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	w.found = []string{"cursor"}
	cursor := filepath.Join(w.home, ".cursor", "mcp.json")
	w.write(cursor, `{"mcpServers":{"atlassian":{"command":"docker run --token foreign-secret helper.exe"}}}`)
	code, screen := w.run(script([]step{ask(listPrompt, ""), ask(savePrompt, ""), ask("[y/N]: ", "")}, pathAnswer("n"))...)
	has(t, screen, "  Program:  docker\nReplace it?")
	lacks(t, screen, "foreign-secret", "helper.exe")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
}

// REQ-022 and REQ-025: an agent whose project file a link puts outside the project is left out.
func TestLinkedProjectFolderIsLeftOut(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	w.found = []string{"codex"}
	outside := t.TempDir()
	linkDir(t, outside, filepath.Join(w.work, ".codex"))
	code, screen := w.run(script([]step{
		ask(listPrompt, ""), ask(savePrompt, "2"), ask("Choose [1]: ", "2"), ask("Project folder ["+w.work+"]: ", ""),
		ask(savePrompt, ""), ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	has(t, screen, "\nCodex cannot be set up. A link puts this file outside the project folder:\n  "+
		filepath.Join(w.work, ".codex", "config.toml")+"\nSetup will not change it. Fix the file, then run setup again.\n")
	if entries, _ := os.ReadDir(outside); code != 0 || len(entries) != 0 {
		t.Fatalf("exit %d, written outside the project: %v", code, entries)
	}
}

// Rules 16 and 17: a saved credential that the server rejected or that the user removed does not
// come back when the address changes and returns.
func TestRejectedOrRemovedCredentialStaysGone(t *testing.T) {
	const old = "old-secret"
	legacy := func(server string) string {
		return `{"version":1,"tlsVerify":false,"jira":{"url":"` + server + `","apiVersion":"legacy","username":"lee","password":"` + old + `"}}`
	}
	for name, tc := range map[string]struct {
		doc      func(server string) string
		before   []step // until the settings list shows again without the credential
		prompt   string // what step 2 asks then
		requests int    // that carried the old credential
	}{
		"rejected token": {
			doc: func(server string) string {
				return `{"version":1,"tlsVerify":false,"jira":{"url":"` + server + `","apiVersion":"10.7","token":"` + old + `"}}`
			},
			before: []step{ask(listPrompt, ""), ask("Token (press Enter for other options): ", ""), ask("Choose [1]: ", "2")},
			prompt: "  Token: ", requests: 1,
		},
		"removed password": {
			doc: legacy, before: []step{ask(listPrompt, "4"), ask("Choose [1]: ", "3")},
			prompt: "User name",
		},
		"removed user name": {
			doc: legacy, before: []step{ask(listPrompt, "3"), ask("[lee]: ", "none")},
			prompt: "User name",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv, other := newWorld(t), newFakeServer(t, false), newFakeServer(t, false)
			w.saveSettings(tc.doc(srv.URL))
			before := w.read(w.settings())
			code, screen := w.run(script(tc.before, []step{
				ask(listPrompt, "1"), ask("["+srv.URL+"]: ", other.URL),
				ask(listPrompt, "1"), ask("["+other.URL+"]: ", srv.URL),
				ask(listPrompt, ""),
				keys(tc.prompt, "\x03"),
			})...)
			if code != 130 || w.read(w.settings()) != before || len(srv.seen()) != tc.requests || len(other.seen()) != 0 {
				t.Fatalf("exit %d, requests %v and %v\n%s", code, srv.seen(), other.seen(), screen)
			}
		})
	}
}

// REQ-007 and S17: without earlier settings, a save that fails after the file is in place removes
// it. The screen says that nothing was saved only if that is true.
func TestNewSettingsThatCannotBeVerified(t *testing.T) {
	for name, tc := range map[string]struct {
		fault func(t *testing.T, f *fileStore, path string)
		held  bool // the file cannot be deleted
	}{
		"other content": {fault: func(t *testing.T, _ *fileStore, path string) {
			if err := os.WriteFile(path, []byte("damaged"), 0o600); err != nil {
				t.Error(err)
			}
		}},
		"cannot be checked": {fault: func(_ *testing.T, f *fileStore, path string) {
			inspect := f.inspect
			f.inspect = func(p string, dir bool) error {
				if p == path {
					return errors.New("injected")
				}
				return inspect(p, dir)
			}
		}},
		"cannot be deleted": {held: true, fault: func(t *testing.T, _ *fileStore, path string) {
			if err := os.WriteFile(path, []byte("damaged"), 0o600); err != nil {
				t.Error(err)
			}
			holdFile(t, path)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.found = []string{"codex"}
			team := w.template(`{"version":1,"bitbucket":{"url":"` + srv.URL + `","projectKey":"APP"}}`)
			w.wrapStore = func(f *fileStore) store {
				f.replace = func(from, to string) error {
					if err := movePrivate(from, to); err != nil {
						return err
					}
					tc.fault(t, f, to)
					return nil
				}
				return f
			}
			code, screen := w.run(script([]step{ask(templateAsk, team), ask(listPrompt, ""), ask("Token: ", bbToken), ask(savePrompt, "")}, pathAnswer("n"))...)
			has(t, screen, "Setup cannot save your settings in this folder:\n")
			lacks(t, screen, "registered", "Saved ", "earlier settings")
			_, err := os.Lstat(w.settings())
			if tc.held {
				has(t, screen, "Setup could not delete this file. Delete it, because it contains credentials:\n  "+w.settings()+"\n")
				lacks(t, screen, "No new credentials were saved.")
			} else {
				has(t, screen, "No new credentials were saved.\n")
				if !errors.Is(err, os.ErrNotExist) || len(w.residue()) != 0 {
					t.Errorf("settings file %v, residue %v", err, w.residue())
				}
			}
			if code != 1 || w.read(filepath.Join(w.home, ".codex", "config.toml")) != "" {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// If the new file stays in place because the earlier settings cannot be moved back, the screen must
// not say that nothing was saved.
func TestEarlierSettingsThatCannotBeMovedBack(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	w.wrapStore = func(f *fileStore) store {
		moved := false
		f.replace = func(from, to string) error {
			if moved {
				return errors.New("injected")
			}
			moved = true
			if err := movePrivate(from, to); err != nil {
				return err
			}
			return os.WriteFile(to, []byte("damaged"), 0o600)
		}
		return f
	}
	code, screen := w.run(script([]step{ask(listPrompt, ""), ask("(none = no agents): ", "none"), ask(savePrompt, "")}, pathAnswer("n"))...)
	has(t, screen, "Your earlier settings are now in this file. Rename it to credentials.json:\n")
	lacks(t, screen, "No new credentials were saved.", "earlier settings were not changed")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
}

// Rules 11 and 20: input that waits when a menu or question appears does not answer it.
func TestQueuedEnterAnswersNothing(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	w.found = []string{"cursor"}
	cursor := filepath.Join(w.home, ".cursor", "mcp.json")
	foreign := `{"mcpServers":{"atlassian":{"command":"docker"}}}`
	w.write(cursor, foreign)
	before := w.read(w.settings())
	unsaved := func() {
		if w.read(w.settings()) != before {
			t.Error("queued input saved the settings")
		}
	}
	code, screen := w.run(script([]step{
		ask(listPrompt, "99\r\r"), // wrong answer, then two more Enters
		ask(listPrompt, "1"),
		ask("["+srv.URL+"/jira]: ", srv.URL+"/jira\r\r"), // an edit, then two more Enters
		ask(listPrompt, ""),
		see(savePrompt, unsaved),
		ask(savePrompt, "9\r\r"),
		ask(savePrompt, "3"),
		ask("[lee]: ", "kim\r\r"),
		see(savePrompt, unsaved),
		ask(savePrompt, ""),
		ask("[y/N]: ", "maybe\ry"), // the queued "y" must not replace the entry
		ask("[y/N]: ", ""),
	}, pathAnswer("n"))...)
	has(t, screen, "Type a number from 1 to 9, or press Enter.\n", "Type y or n, or press Enter.\n", "Cursor was not changed.\n")
	if code != 0 || w.read(cursor) != foreign || w.saved().Bitbucket.UserSlug != "kim" {
		t.Fatalf("exit %d\n%s", code, screen)
	}

	for name, last := range map[string]step{"menu": ask(listPrompt, "99\r\x03"), "question": ask("[y/N]: ", "maybe\r\x03")} {
		t.Run("Ctrl+C behind a wrong answer at a "+name, func(t *testing.T) {
			steps := []step{last}
			if name == "question" {
				steps = []step{ask(listPrompt, ""), ask(savePrompt, ""), last}
			}
			before := w.snapshot()
			code, screen := w.run(steps...)
			if code != 130 || w.snapshot() != before {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// Rule 20: an interrupt during the last write still ends with 130 and the list.
func TestInterruptDuringTheLastWrite(t *testing.T) {
	type flow struct {
		agents    []string
		path      string // answer to the PATH question; "y" only on Windows
		interrupt string // the write during which it arrives: settings, an agent file or PATH
		typed     bool   // Ctrl+C instead of a signal
		failCodex bool
		failPath  bool
		done      []string
		open      string
	}
	flows := map[string]flow{
		"last agent":           {agents: []string{"codex", "cursor"}, path: "n", interrupt: "cursor", done: []string{"Codex", "Cursor"}, open: "none"},
		"last agent, typed":    {agents: []string{"codex", "cursor"}, path: "n", interrupt: "cursor", typed: true, done: []string{"Codex", "Cursor"}, open: "none"},
		"no agents":            {path: "n", interrupt: "settings", open: "none"},
		"after a failed agent": {agents: []string{"codex", "cursor"}, path: "n", interrupt: "cursor", failCodex: true, done: []string{"Cursor"}, open: "Codex"},
	}
	if onWindows {
		flows["PATH write"] = flow{agents: []string{"codex"}, path: "y", interrupt: "PATH", done: []string{"Codex", "PATH"}, open: "none"}
		flows["failed PATH write"] = flow{agents: []string{"codex"}, path: "y", interrupt: "PATH", failPath: true, done: []string{"Codex"}, open: "PATH"}
	}
	for name, tc := range flows {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			w.found = tc.agents
			interrupt := func(during string) {
				switch {
				case during != tc.interrupt:
				case tc.typed:
					w.con.in <- []byte{3}
					time.Sleep(200 * time.Millisecond) // until the terminal has read it
				default:
					w.cancel()
				}
			}
			w.replace = func(from, to string) error {
				if filepath.Base(to) == "config.toml" {
					if tc.failCodex {
						return errors.New("injected")
					}
					interrupt("codex")
				} else {
					interrupt("cursor")
				}
				return replaceFile(from, to)
			}
			w.onAppend = func() { interrupt("PATH") }
			if tc.failPath {
				w.pathErr = errors.New("injected")
			}
			w.wrapStore = func(f *fileStore) store { return storeHook{fileStore: f, before: func() { interrupt("settings") }} }
			steps := []step{ask(listPrompt, "")}
			if tc.agents == nil {
				steps = append(steps, ask("(none = no agents): ", "none"))
			}
			code, screen := w.run(script(append(steps, ask(savePrompt, "")), pathAnswer(tc.path))...)
			done := strings.Join(append([]string{w.settings()}, tc.done...), ", ")
			has(t, screen, "\nSetup stopped before it was complete.\n  Done:      "+done+"\n  Not done:  "+tc.open+"\nTo finish, run: ")
			lacks(t, screen, "Done.", "Setup is not complete")
			if code != 130 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// Rule 21, S14 and S15: the printed command and warning follow the first atlassian-mcp on PATH.
func TestAnotherProgramOnPath(t *testing.T) {
	for name, tc := range map[string]struct {
		otherFirst bool
		mode       os.FileMode
		mine       bool // a terminal starts this program by its name
	}{
		"another program first":    {otherFirst: true, mode: 0o755},
		"this program first":       {mode: 0o755, mine: true},
		"a file that does not run": {otherFirst: true, mode: 0o644, mine: !onWindows},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			w.found = []string{"codex"}
			dir, other := filepath.Dir(w.exe), filepath.Join(w.home, "other")
			program := filepath.Join(other, filepath.Base(w.exe))
			w.write(w.exe, "this program")
			w.write(program, "another program")
			for path, mode := range map[string]os.FileMode{w.exe: 0o755, program: tc.mode} {
				if err := os.Chmod(path, mode); err != nil {
					t.Fatal(err)
				}
			}
			path := []string{dir, other}
			if tc.otherFirst {
				path = []string{other, dir}
			}
			w.env["PATH"] = strings.Join(path, string(os.PathListSeparator))
			w.userPath = dir // so Windows does not ask
			code, screen := w.run(
				ask(listPrompt, ""), ask(savePrompt, "2"), ask("Choose [1]: ", "2"), ask("Project folder ["+w.work+"]: ", ""), ask(savePrompt, ""),
			)
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
			full := "~/.local/bin/atlassian-mcp setup"
			if onWindows {
				full = `& "` + w.exe + `" setup`
			}
			if tc.mine {
				has(t, screen, "To change settings later, run: atlassian-mcp setup\n")
				lacks(t, screen, "Warning: Another atlassian-mcp", "is not on your PATH")
				return
			}
			fix, step := "you add this line to your shell profile (for example ~/.bashrc):\n  export PATH=\"$HOME/.local/bin:$PATH\"\n", "Add the line above, then open a new terminal."
			if onWindows {
				fix, step = "this folder comes first on your PATH:\n  "+dir+"\n", "Put the folder above first on your PATH, then open a new terminal."
			}
			has(t, screen,
				"\nWarning: Another atlassian-mcp comes first on your PATH. Codex cannot start this one in this\nproject until "+fix,
				"  1. "+step+"\n",
				"To change settings later, run: "+full+"\n",
			)
		})
	}
}

// REQ-007 and S17: settings that change after setup read them are not overwritten.
func TestSettingsChangedDuringSetup(t *testing.T) {
	for _, change := range []string{"edited", "created", "deleted"} {
		for _, moment := range []string{"before saving", "while writing"} {
			t.Run(change+" "+moment, func(t *testing.T) {
				w, srv := newWorld(t), newFakeServer(t, false)
				w.found = []string{"codex"}
				other := strings.Replace(savedDoc(srv.URL), `"lee"`, `"kim"`, 1)
				var steps []step
				if change == "created" {
					team := w.template(`{"version":1,"bitbucket":{"url":"` + srv.URL + `","projectKey":"APP"}}`)
					steps = []step{ask(templateAsk, team), ask(listPrompt, ""), ask("Token: ", bbToken)}
				} else {
					w.saveSettings(savedDoc(srv.URL))
					steps = []step{ask(listPrompt, "")}
				}
				done := false
				apply := func() {
					if done {
						return
					}
					done = true
					var err error
					switch change {
					case "edited":
						err = os.WriteFile(w.settings(), []byte(other), 0o600)
					case "created":
						err = newFileStore(w.home).save([]byte(other))
					case "deleted":
						err = os.Remove(w.settings())
					}
					if err != nil {
						t.Error(err)
					}
				}
				if moment == "before saving" {
					steps = append(steps, see(savePrompt, apply))
				} else {
					w.wrapStore = func(f *fileStore) store {
						sync := f.sync
						f.sync = func(file *os.File) error { apply(); return sync(file) }
						return f
					}
				}
				code, screen := w.run(script(append(steps, ask(savePrompt, "")), pathAnswer("n"))...)
				has(t, screen, "Your settings file changed while setup was running:\n  "+w.settings()+
					"\nSetup did not overwrite it. No new credentials were saved. Run setup again.\n")
				lacks(t, screen, "registered", "Saved ")
				want := other
				if change == "deleted" {
					want = ""
				}
				if code != 1 || w.read(w.settings()) != want || len(w.residue()) != 0 || w.read(filepath.Join(w.home, ".codex", "config.toml")) != "" {
					t.Fatalf("exit %d, residue %v, content kept %t\n%s", code, w.residue(), w.read(w.settings()) == want, screen)
				}
			})
		}
	}
}

// REQ-011 and rule 12: a rejected saved or environment password is warned about before the retry.
func TestPasswordWarningBeforeRetry(t *testing.T) {
	const warning = "Warning: Your password is saved in the same plain text file."
	for _, source := range []string{"saved", "environment"} {
		t.Run(source, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			var steps []step
			if source == "saved" {
				w.saveSettings(`{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `","apiVersion":"legacy","username":"lee","password":"wrong-one"}}`)
				steps = []step{ask(listPrompt, "")}
			} else {
				w.env["JIRA_BASE_URL"], w.env["JIRA_USERNAME"], w.env["JIRA_PASSWORD"] = srv.URL, "lee", "wrong-one"
				team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `","apiVersion":"legacy"}}`)
				steps = []step{ask(templateAsk, team), ask(listPrompt, ""), ask("Use it? [Y/n]: ", "")}
			}
			retry := "Password for lee (press Enter for other options): "
			code, screen := w.run(append(steps, ask(retry, "wrong-two"), ask(retry, "wrong-three"), keys(retry, "\x03"))...)
			first, _, _ := strings.Cut(screen, retry)
			if code != 130 || strings.Count(screen, warning) != 1 || !strings.Contains(first, warning) {
				t.Fatalf("exit %d, %d warnings\n%s", code, strings.Count(screen, warning), screen)
			}
		})
	}
}

// REQ-016 and A10: a port written with leading zeros is the same port.
func TestPortSpelling(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"https://jira.example:0443", "https://jira.example", true},
		{"https://jira.example:0443", "https://jira.example:443", true},
		{"http://jira.example:080", "http://jira.example", true},
		{"https://jira.example:08443", "https://jira.example:8443", true},
		{"https://jira.example:0444", "https://jira.example", false},
		{"https://jira.example:08443", "https://jira.example", false},
	} {
		if got := sameServer(tc.a, tc.b); got != tc.same {
			t.Errorf("sameServer(%q, %q) = %t", tc.a, tc.b, got)
		}
	}

	w, srv := newWorld(t), newFakeServer(t, false)
	address, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	w.env["JIRA_BASE_URL"] = "http://" + address.Hostname() + ":0" + address.Port()
	w.env["JIRA_ACCESS_TOKEN"] = jiraToken
	team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7"}}`)
	code, screen := w.run(script([]step{
		ask(templateAsk, team), ask(listPrompt, ""), ask("Use it? [Y/n]: ", ""), ask("(none = no agents): ", "none"), ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	has(t, screen, "Found JIRA_ACCESS_TOKEN in your environment for this URL.\n")
	if code != 0 || w.saved().Jira.Token != jiraToken {
		t.Fatalf("exit %d", code)
	}
}

// Rule 7: a typed folder is the one that the system opens. Linux follows a link before "..";
// Windows removes ".." first.
func TestTypedProjectFolderThroughALink(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	w.found = []string{"codex"}
	elsewhere := filepath.Join(filepath.Dir(w.home), "elsewhere")
	for _, dir := range []string{filepath.Join(elsewhere, "inner"), filepath.Join(w.work, "name")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	linkDir(t, filepath.Join(elsewhere, "inner"), filepath.Join(w.work, "link"))

	folderAsk := "Project folder [" + w.work + "]: "
	steps := []step{ask(listPrompt, ""), ask(savePrompt, "2"), ask("Choose [1]: ", "2")}
	project := filepath.Join(w.work, "name")
	if onWindows {
		steps = append(steps, ask(folderAsk, `link\..\name`))
	} else {
		// "name" lies beside the link only, not beside its target.
		steps = append(steps, ask(folderAsk, "link/../name"), ask(folderAsk, "link/.."))
		var err error
		if project, err = filepath.EvalSymlinks(elsewhere); err != nil {
			t.Fatal(err)
		}
	}
	code, screen := w.run(script(append(steps, ask(savePrompt, "")), pathAnswer("n"))...)
	if !onWindows {
		has(t, screen, "Folder not found: ")
	}
	has(t, screen, "one project only: "+project+"\n")
	if code != 0 || w.read(filepath.Join(project, ".codex", "config.toml")) == "" {
		t.Fatalf("exit %d\n%s", code, screen)
	}
}

// REQ-007 and S17: a file that exists but cannot be read is never offered for replacement.
func TestUnreadableSavedSettings(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(savedDoc(srv.URL))
	before := w.read(w.settings())
	release := denyRead(t, w.settings())
	code, screen := w.run()
	release()
	has(t, screen, "Cannot read your saved settings:\n  "+w.settings()+
		"\nSetup will not change this file. Make sure that you can read it, then run setup again.\n")
	lacks(t, screen, "Start again", "Choose [", "Step 1")
	if code != 1 || w.read(w.settings()) != before || len(w.residue()) != 0 {
		t.Fatalf("exit %d, changed=%t, residue %v\n%s", code, w.read(w.settings()) != before, w.residue(), screen)
	}
}

// Rule 20: an interrupt while a save fails keeps the storage message and ends with the list.
func TestInterruptDuringAFailedSave(t *testing.T) {
	for name, tc := range map[string]struct {
		fault   func(w *world, f *fileStore, interrupt func())
		message string
	}{
		"write error": {func(_ *world, f *fileStore, interrupt func()) {
			f.sync = func(*os.File) error { interrupt(); return errors.New("injected") }
		}, "Setup cannot save your settings in this folder:\n"},
		"unsafe file": {func(_ *world, f *fileStore, interrupt func()) {
			inspect := f.inspect
			f.inspect = func(path string, dir bool) error {
				if strings.HasSuffix(path, ".tmp") {
					interrupt()
					return &unsafeError{path: path, reason: openToOthers}
				}
				return inspect(path, dir)
			}
		}, "Setup cannot save your credentials safely."},
		"changed file": {func(w *world, f *fileStore, interrupt func()) {
			sync := f.sync
			f.sync = func(file *os.File) error {
				interrupt()
				if err := os.WriteFile(w.settings(), []byte("changed"), 0o600); err != nil {
					w.t.Error(err)
				}
				return sync(file)
			}
		}, "Your settings file changed while setup was running:\n"},
	} {
		for _, how := range []string{"signal", "typed"} {
			t.Run(name+", "+how, func(t *testing.T) {
				w, srv := newWorld(t), newFakeServer(t, false)
				w.saveSettings(savedDoc(srv.URL))
				w.found = []string{"codex"}
				interrupted := false
				w.wrapStore = func(f *fileStore) store {
					tc.fault(w, f, func() {
						if interrupted {
							return
						}
						interrupted = true
						if how == "typed" {
							w.con.in <- []byte{3}
							time.Sleep(200 * time.Millisecond) // until the terminal has read it
						} else {
							w.cancel()
						}
					})
					return f
				}
				code, screen := w.run(script([]step{ask(listPrompt, ""), ask(savePrompt, "")}, pathAnswer(""))...)
				open := w.settings() + ", Codex"
				if onWindows {
					open += ", PATH"
				}
				has(t, screen, tc.message, "\nSetup stopped before it was complete.\n  Done:      none\n  Not done:  "+open+"\nTo finish, run: ")
				if code != 130 || w.read(filepath.Join(w.home, ".codex", "config.toml")) != "" || len(w.appended) != 0 {
					t.Fatalf("exit %d\n%s", code, screen)
				}
			})
		}
	}
}

// S17: "not changed" and "no new credentials" appear only when setup has proven them.
func TestFailedSaveClaimsOnlyWhatIsTrue(t *testing.T) {
	const (
		unchecked = "Setup could not check your settings file after the error. Check it before you run setup again:\n  "
		kept      = "Your earlier settings were not changed."
		nothing   = "No new credentials were saved."
	)
	damage := func(t *testing.T, from, to string) {
		if err := movePrivate(from, to); err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(to, []byte("damaged"), 0o600); err != nil {
			t.Error(err)
		}
	}
	for name, tc := range map[string]struct {
		first bool // no earlier settings
		fault func(t *testing.T, f *fileStore, path string)
		wants []string
		lacks []string
	}{
		"restored file cannot be verified": {
			fault: func(t *testing.T, f *fileStore, _ string) {
				f.replace = func(from, to string) error { damage(t, from, to); return nil }
			},
			wants: []string{unchecked}, lacks: []string{kept, nothing},
		},
		"unsafe file and no way back": {
			fault: func(t *testing.T, f *fileStore, path string) {
				moved, inspect := false, f.inspect
				f.inspect = func(p string, dir bool) error {
					if moved && p == path {
						return &unsafeError{path: p, reason: openToOthers}
					}
					return inspect(p, dir)
				}
				f.replace = func(from, to string) error {
					if moved {
						return errors.New("injected")
					}
					moved = true
					return movePrivate(from, to)
				}
			},
			wants: []string{"Setup cannot save your credentials safely.", "Your earlier settings are now in this file."},
			lacks: []string{kept, nothing},
		},
		"first save and the target cannot be read": {
			first: true,
			fault: func(t *testing.T, f *fileStore, _ string) {
				f.replace = func(_, to string) error {
					if err := os.Mkdir(to, 0o700); err != nil {
						t.Error(err)
					}
					return errors.New("injected")
				}
			},
			wants: []string{unchecked}, lacks: []string{nothing, "earlier settings"},
		},
		"restored although the move reports an error": {
			fault: func(t *testing.T, f *fileStore, _ string) {
				first := true
				f.replace = func(from, to string) error {
					if first {
						first = false
						damage(t, from, to)
						return nil
					}
					if err := movePrivate(from, to); err != nil {
						return err
					}
					return errors.New("injected")
				}
			},
			wants: []string{kept, nothing}, lacks: []string{unchecked},
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			var steps []step
			if tc.first {
				team := w.template(`{"version":1,"bitbucket":{"url":"` + srv.URL + `","projectKey":"APP"}}`)
				steps = []step{ask(templateAsk, team), ask(listPrompt, ""), ask("Token: ", bbToken)}
			} else {
				w.saveSettings(savedDoc(srv.URL))
				steps = []step{ask(listPrompt, "")}
			}
			w.wrapStore = func(f *fileStore) store { tc.fault(t, f, f.file); return f }
			code, screen := w.run(script(append(steps, ask("(none = no agents): ", "none"), ask(savePrompt, "")), pathAnswer("n"))...)
			has(t, screen, tc.wants...)
			lacks(t, screen, tc.lacks...)
			if code != 1 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// REQ-017: the Jira user is suggested only while its sign-in holds. A typed name stays.
func TestJiraUserIsSuggestedOnlyWhileItsSignInHolds(t *testing.T) {
	const flaky = "flaky-token"
	for name, tc := range map[string]struct {
		answers []string // for the new Jira token, until the check is left open
		typed   string   // a Bitbucket user typed before the change
	}{
		"new token stays unchecked":         {answers: []string{flaky}},
		"rejected, then unchecked":          {answers: []string{"wrong-token", flaky}},
		"typed Bitbucket user is not taken": {answers: []string{flaky}, typed: "kim"},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
				if r.Header.Get("Authorization") != "Bearer "+flaky {
					return false
				}
				rw.WriteHeader(http.StatusInternalServerError)
				return true
			}
			w.saveSettings(`{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7","token":"` + jiraToken + `"}}`)
			steps := []step{ask(listPrompt, ""), ask("(none = no agents): ", "none")}
			// A first visit of step 3 with Bitbucket, then back to change the Jira token.
			steps = append(steps,
				ask(savePrompt, "3"),
				ask(listPrompt, "5"), ask("do not use Bitbucket): ", srv.URL), ask("project key: ", "APP"),
				ask(listPrompt, ""), ask("Token: ", bbToken),
				see(savePrompt, func() { has(t, w.con.screen.String(), "Bitbucket user       lee (from Jira, not checked)") }),
			)
			if tc.typed != "" {
				steps = append(steps, ask(savePrompt, "3"), ask("[lee]: ", tc.typed))
			}
			steps = append(steps, ask(savePrompt, "4"), ask(listPrompt, "3"), ask(listPrompt, ""))
			steps = append(steps, ask("New Jira token", tc.answers[0]))
			for _, next := range tc.answers[1:] {
				steps = append(steps, ask("Token (press Enter for other options): ", next))
			}
			steps = append(steps, ask("Choose [1]: ", "2"), ask(savePrompt, ""))
			code, screen := w.run(script(steps, pathAnswer("n"))...)
			shown := cmp.Or(tc.typed, "not set")
			has(t, screen[strings.LastIndex(screen, "Step 3 of 3"):], "Bitbucket user       "+shown+"\n")
			if code != 0 || w.saved().Bitbucket.UserSlug != tc.typed {
				t.Fatalf("exit %d, userSlug %q\n%s", code, w.saved().Bitbucket.UserSlug, screen)
			}
		})
	}
	for name, remove := range map[string][]step{
		"password removed":  {ask(listPrompt, "4"), ask("Choose [1]: ", "3"), ask(listPrompt, "4")},
		"user name removed": {ask(listPrompt, "3"), ask("[lee]: ", "none"), ask(listPrompt, "3")},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(`{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `","apiVersion":"legacy","username":"lee","password":"` + password + `"}}`)
			code, screen := w.run(script(
				[]step{ask(listPrompt, ""), ask("(none = no agents): ", "none"), ask(savePrompt, "3")},
				remove,
				[]step{ask("do not use Confluence): ", srv.URL+"/wiki"), ask(listPrompt, ""),
					keys("User name (press Enter to sign in later): ", "\x03")},
			)...)
			if code != 130 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}
