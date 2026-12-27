package setup

import (
	"cmp"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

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
