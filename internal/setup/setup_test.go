package setup

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/platforms"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
	"github.com/pelletier/go-toml/v2"
)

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
		"Jira (" + srv.URL + "/jira)\n  Get a token in Jira: your avatar > Profile > Personal access tokens.\n" + skipPrompt + stars(jiraToken) + "\n  Checking ... Signed in as lee.\n\n" +
		"Bitbucket (" + srv.URL + "/git)\n  Get a token in Bitbucket: your avatar > Manage account > Personal Access Token.\n  To work on pull requests, the token needs Repository write.\n" + skipPrompt + stars(bbToken) + "\n  Checking ... Connected.\n\n" +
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

// S18: no terminal, or input that cannot be hidden.
func TestNoUsableTerminal(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{console.ErrNoTerminal, "Setup needs an interactive terminal. No settings were saved.\nOn Windows, use PowerShell. In CI, do not run setup: start atlassian-mcp with\nenvironment variables.\n"},
		{console.ErrCannotHide, "Setup cannot hide what you type in this terminal. No settings were saved.\n"},
	} {
		w := newWorld(t)
		sys := w.system(&scriptConsole{})
		sys.openConsole = func() (console.Device, error) { return nil, tc.err }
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
				return platforms.ReplaceFile(from, to)
			}
			if phase == "settings" {
				w.wrapStore = func(f *storage.FileStore) storage.Store {
					return storeHook{FileStore: f, before: func() { w.cancel() }}
				}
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
		keys("Repository write.\n"+skipPrompt, "none\r\n\r\n"),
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

// Leaving a token out does not hide a certificate file that disappeared before saving.
func TestOptionalTokenSaveStillChecksCAFile(t *testing.T) {
	for name, tc := range map[string]struct{ doc, variable string }{
		"Jira":      {`"jira":{"url":"%s","apiVersion":"10.7","caFile":%s}`, "JIRA_CA_FILE"},
		"Bitbucket": {`"bitbucket":{"url":"%s","projectKey":"APP","token":"","userSlug":"lee","caFile":%s}`, "BITBUCKET_CA_FILE"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, srv := newWorld(t), newFakeServer(t, true)
			w.found = []string{"codex"}
			caFile := filepath.Join(w.home, "ca.pem")
			w.write(caFile, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})))
			product := strings.Replace(strings.Replace(tc.doc, "%s", srv.URL, 1), "%s", quoted(caFile), 1)
			w.saveSettings(`{"version":1,"tlsVerify":true,` + product + `}`)
			before := ""
			code, screen := w.run(
				ask(listPrompt, ""),
				ask(skipPrompt, ""),
				see(savePrompt, func() {
					if err := os.Remove(caFile); err != nil {
						t.Error(err)
					}
					before = w.snapshot()
				}),
				ask(savePrompt, ""),
				keys("CA file (none = system default) [", "\x03"), // back in step 1
			)
			has(t, screen, "Cannot save these settings: "+tc.variable+" is not readable.\n")
			lacks(t, screen, "is required", "registered")
			if code != 130 || w.snapshot() != before || len(w.appended) != 0 || len(srv.seen()) != 0 {
				t.Fatalf("exit %d, %d requests\n%s", code, len(srv.seen()), screen)
			}
		})
	}
}

// Saving accepts a missing Jira 10.7 or Bitbucket token and nothing else, and does not change the
// document that it checks.
func TestOptionalTokenValidation(t *testing.T) {
	dir := t.TempDir()
	caFile, lost := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "lost.pem")
	if err := os.WriteFile(caFile, []byte("certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	verify := true
	jira := func(edit func(*config.File, *config.Jira)) *config.File {
		f := &config.File{Version: config.FileVersion, TLSVerify: &verify,
			Jira: &config.Jira{URL: "https://jira.example", APIVersion: "10.7", CAFile: caFile}}
		edit(f, f.Jira)
		return f
	}
	bitbucket := func(edit func(*config.Bitbucket)) *config.File {
		f := &config.File{Version: config.FileVersion, TLSVerify: &verify,
			Bitbucket: &config.Bitbucket{URL: "https://git.example", ProjectKey: "APP", CAFile: caFile}}
		edit(f.Bitbucket)
		return f
	}
	negative := int64(-1)
	for name, tc := range map[string]struct {
		file *config.File
		want string // part of the error; empty means that the document can be saved
	}{
		"Jira without token":      {jira(func(*config.File, *config.Jira) {}), ""},
		"Jira blank token":        {jira(func(_ *config.File, j *config.Jira) { j.Token = " \t " }), ""},
		"Bitbucket without token": {bitbucket(func(*config.Bitbucket) {}), ""},
		"Bitbucket blank token":   {bitbucket(func(b *config.Bitbucket) { b.Token = " \t " }), ""},
		"both without token": {jira(func(f *config.File, _ *config.Jira) {
			f.Bitbucket = &config.Bitbucket{URL: "https://git.example", ProjectKey: "APP"}
		}), ""},
		"Jira CA file lost":      {jira(func(_ *config.File, j *config.Jira) { j.CAFile = lost }), "JIRA_CA_FILE"},
		"Bitbucket CA file lost": {bitbucket(func(b *config.Bitbucket) { b.CAFile = lost }), "BITBUCKET_CA_FILE"},
		"Jira URL":               {jira(func(_ *config.File, j *config.Jira) { j.URL = "ftp://jira.example" }), `"jira.url"`},
		"Jira version":           {jira(func(_ *config.File, j *config.Jira) { j.APIVersion = "9" }), `"jira.apiVersion"`},
		"legacy Jira with token": {jira(func(_ *config.File, j *config.Jira) { j.APIVersion, j.Token = "legacy", jiraToken }), `"jira.token" is only for`},
		"10.7 with password":     {jira(func(_ *config.File, j *config.Jira) { j.Password = password }), `"jira.password"`},
		"no project key":         {bitbucket(func(b *config.Bitbucket) { b.ProjectKey = "" }), `"bitbucket.projectKey"`},
		"shared limit":           {jira(func(f *config.File, _ *config.Jira) { f.ConnectTimeout = "soon" }), "ATLASSIAN_CONNECT_TIMEOUT"},
		"attachment limit":       {jira(func(_ *config.File, j *config.Jira) { j.MaxAttachmentBytes = &negative }), "JIRA_MAX_ATTACHMENT_BYTES"},
		"fault beside a tokenless Jira": {jira(func(f *config.File, _ *config.Jira) {
			f.Bitbucket = &config.Bitbucket{URL: "https://git.example", Token: bbToken}
		}), `"bitbucket.projectKey"`},
	} {
		t.Run(name, func(t *testing.T) {
			before, err := json.Marshal(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			err = validate(tc.file)
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("cannot save: %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("error %v, want %s", err, tc.want)
			}
			if after, err := json.Marshal(tc.file); err != nil || string(after) != string(before) {
				t.Error("validation changed the document")
			}
		})
	}
}

// The closing text names each product without its token and suggests only a request that works.
func TestOptionalTokenClosingAdvice(t *testing.T) {
	const (
		flaky  = "unchecked-token-sentinel"
		jiraEx = "Show my open Jira issues."
		wikiEx = "List the Confluence spaces."
		gitEx  = "List the open pull requests in <repository>."
	)
	note := func(product string) string {
		return "\n" + product + " will not work without a token. Run setup again to add one.\nThen reopen your agents. The server reads settings only at startup.\n"
	}
	jira := func(fields string) string { return `"jira":{"url":"%s/jira",` + fields + `}` }
	bitbucket := func(token string) string {
		return `"bitbucket":{"url":"%s/git","projectKey":"APP","token":"` + token + `","userSlug":"lee"}`
	}
	noJira, noBitbucket := jira(`"apiVersion":"10.7"`), bitbucket("")
	wiki := `"confluence":{"url":"%s/wiki","username":"lee","password":"` + password + `"}`
	skip := ask(skipPrompt, "")
	for name, tc := range map[string]struct {
		products []string
		signIn   []step
		noAgents bool
		missing  []string
		example  string
	}{
		"both missing":            {products: []string{noJira, noBitbucket}, signIn: []step{skip, skip}, missing: []string{"Jira", "Bitbucket"}},
		"both missing, no agents": {products: []string{noJira, noBitbucket}, signIn: []step{skip, skip}, noAgents: true, missing: []string{"Jira", "Bitbucket"}},
		"Bitbucket usable":        {products: []string{noJira, bitbucket(bbToken)}, signIn: []step{skip}, missing: []string{"Jira"}, example: gitEx},
		"Confluence first":        {products: []string{noJira, wiki, bitbucket(bbToken)}, signIn: []step{skip}, missing: []string{"Jira"}, example: wikiEx},
		"unchecked Bitbucket":     {products: []string{noJira, bitbucket(flaky)}, signIn: []step{skip, ask("Choose [1]: ", "2")}, missing: []string{"Jira"}, example: gitEx},
		"legacy Jira": {products: []string{jira(`"apiVersion":"legacy"`), noBitbucket},
			signIn: []step{ask("User name (press Enter to sign in later): ", ""), skip}, missing: []string{"Bitbucket"}, example: jiraEx},
		"Jira usable": {products: []string{jira(`"apiVersion":"10.7","token":"` + jiraToken + `"`), noBitbucket},
			signIn: []step{skip}, missing: []string{"Bitbucket"}, example: jiraEx},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, srv := newWorld(t), newFakeServer(t, false)
			w.secrets = []string{flaky}
			srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
				if r.Header.Get("Authorization") != "Bearer "+flaky {
					return false
				}
				rw.WriteHeader(http.StatusInternalServerError)
				return true
			}
			w.saveSettings(`{"version":1,"tlsVerify":false,` + strings.ReplaceAll(strings.Join(tc.products, ","), "%s", srv.URL) + `}`)
			steps := script([]step{ask(listPrompt, "")}, tc.signIn)
			if tc.noAgents {
				steps = append(steps, ask("(none = no agents): ", "none"))
			} else {
				w.found = []string{"codex"}
			}
			code, screen := w.run(script(append(steps, ask(savePrompt, "")), pathAnswer("n"))...)
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
			for _, product := range []string{"Jira", "Bitbucket"} {
				want := 0
				if slices.Contains(tc.missing, product) {
					want = 1
				}
				if n := strings.Count(screen, note(product)); n != want {
					t.Errorf("%s note shown %d times, want %d\n%s", product, n, want, screen)
				}
			}
			if len(tc.missing) == 2 && strings.Index(screen, note("Jira")) > strings.Index(screen, note("Bitbucket")) {
				t.Errorf("notes are not in product order\n%s", screen)
			}
			if tc.noAgents {
				has(t, screen, "\nDone.\n")
			} else {
				done := "\nDone. Next:\n  1. Close and reopen Codex.\n"
				if tc.example != "" {
					done += "  2. Ask your agent: \"" + tc.example + "\"\n"
				}
				has(t, screen, done+"To change settings later, ")
			}
			if tc.noAgents || tc.example == "" {
				lacks(t, screen, "Ask your agent:")
			}
			lacks(t, screen, "Bitbucket has no saved password")
			if name == "legacy Jira" {
				has(t, screen, "\nJira has no saved password. Ask your agent to sign in to Jira, or\nrun setup again to save a password.\n")
			} else {
				lacks(t, screen, "has no saved password")
			}
		})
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
				return platforms.ReplaceFile(from, to)
			}
			w.onAppend = func() { interrupt("PATH") }
			if tc.failPath {
				w.pathErr = errors.New("injected")
			}
			w.wrapStore = func(f *storage.FileStore) storage.Store {
				return storeHook{FileStore: f, before: func() { interrupt("settings") }}
			}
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

// Rule 20: an interrupt while a save fails keeps the storage message and ends with the list.
func TestInterruptDuringAFailedSave(t *testing.T) {
	for name, tc := range map[string]struct {
		fault   func(w *world, f *storage.FileStore, interrupt func())
		message string
	}{
		"write error": {func(_ *world, f *storage.FileStore, interrupt func()) {
			f.Sync = func(*os.File) error { interrupt(); return errors.New("injected") }
		}, "Setup cannot save your settings in this folder:\n"},
		"unsafe file": {func(_ *world, f *storage.FileStore, interrupt func()) {
			inspect := f.Inspect
			f.Inspect = func(path string, dir bool) error {
				if strings.HasSuffix(path, ".tmp") {
					interrupt()
					return &storage.UnsafeError{Path: path, Reason: storage.OpenToOthers}
				}
				return inspect(path, dir)
			}
		}, "Setup cannot save your credentials safely."},
		"changed file": {func(w *world, f *storage.FileStore, interrupt func()) {
			sync := f.Sync
			f.Sync = func(file *os.File) error {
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
				w.wrapStore = func(f *storage.FileStore) storage.Store {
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
