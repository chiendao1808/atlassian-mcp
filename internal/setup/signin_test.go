package setup

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chiendao1808/atlassian-mcp/internal/auth"
	"github.com/chiendao1808/atlassian-mcp/internal/bitbucket"
	bitbucketclient "github.com/chiendao1808/atlassian-mcp/internal/bitbucket/client"
	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/confluence"
	confluenceclient "github.com/chiendao1808/atlassian-mcp/internal/confluence/client"
	"github.com/chiendao1808/atlassian-mcp/internal/jira"
	jiraclient "github.com/chiendao1808/atlassian-mcp/internal/jira/client"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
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
		ask("Token: ", "bad-token"),
		ask("Token (press Enter for other options): ", ""),
		ask(tokenMenu, "4"),
	)
	has(t, screen,
		"Checking ... Rejected (401). The token may be wrong, expired or revoked.\n",
		tokenMenu,
		"Setup stopped. No settings were saved.\n",
	)
	if n := strings.Count(screen, "> Personal Access Token."); n < 3 {
		t.Fatalf("Bitbucket token guidance shown %d times, want at every token prompt", n)
	}
	if code != 130 || w.read(w.settings()) != "" {
		t.Fatalf("exit %d", code)
	}
}

// An initial Enter or spaces leaves a token out: no menu, no request and no second question, and
// the file keeps every other value.
func TestOptionalTokenSkipAndSave(t *testing.T) {
	for name, tc := range map[string]struct {
		manual          bool // typed addresses with TLS verification off, else a template and CA files
		jira, bitbucket string
		missing         []string
	}{
		"template, both left out":    {jira: "", bitbucket: "   ", missing: []string{"jira.token", "bitbucket.token"}},
		"template, Jira left out":    {jira: "", bitbucket: bbToken, missing: []string{"jira.token"}},
		"manual, Bitbucket left out": {manual: true, jira: jiraToken, bitbucket: "   ", missing: []string{"bitbucket.token"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, srv := newWorld(t), newFakeServer(t, !tc.manual)
			w.found = []string{"codex"}
			jiraURL, bbURL := srv.URL+"/jira", srv.URL+"/git"
			caFile := ""
			var steps []step
			if tc.manual {
				steps = []step{
					ask(templateAsk, ""), ask("Jira URL: ", jiraURL), ask("[10.7]: ", ""), ask("Confluence URL: ", ""),
					ask("Bitbucket URL: ", bbURL), ask("project key: ", "APP"), ask(listPrompt, ""),
				}
			} else {
				caFile = filepath.Join(w.home, "ca.pem")
				w.write(caFile, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})))
				team := w.template(`{"version":1,"tlsVerify":true,"jira":{"url":"` + jiraURL + `","apiVersion":"10.7"},"bitbucket":{"url":"` + bbURL + `","projectKey":"APP"}}`)
				steps = []step{
					ask(templateAsk, team),
					ask(listPrompt, "3"), ask("[system default]: ", caFile),
					ask(listPrompt, "7"), ask("[system default]: ", caFile),
					ask(listPrompt, ""),
				}
			}
			code, screen := w.run(script(steps, []step{
				ask(skipPrompt, tc.jira),
				ask(skipPrompt, tc.bitbucket),
				ask(savePrompt, "3"), ask("Bitbucket user (none = leave empty)", "lee"),
				ask(savePrompt, "4"), ask(listPrompt, ""), // back through unchanged settings
				ask(savePrompt, ""),
			}, pathAnswer("n"))...)

			blocks := []string{
				"Jira (" + jiraURL + ")\n  Get a token in Jira: your avatar > Profile > Personal access tokens.\n" + skipPrompt,
				"Bitbucket (" + bbURL + ")\n  Get a token in Bitbucket: your avatar > Manage account > Personal Access Token.\n" +
					"  To work on pull requests, the token needs Repository write.\n" + skipPrompt,
			}
			entered := 0
			for i, answer := range []string{tc.jira, tc.bitbucket} {
				if strings.TrimSpace(answer) == "" {
					has(t, screen, blocks[i]+stars(answer)+"\n"+skipLine)
				} else {
					entered++
					has(t, screen, blocks[i]+stars(answer)+"\n  Checking ... ")
				}
			}
			lacks(t, screen, "Choose [1]", "Not checked:", "saved password", "sign in to")
			if n, m := strings.Count(screen, "  Token: "), strings.Count(screen, skipLine); n != 2 || m != len(tc.missing) {
				t.Errorf("%d token questions and %d skip lines\n%s", n, m, screen)
			}
			if n := len(srv.seen()); code != 0 || n != entered || w.read(filepath.Join(w.home, ".codex", "config.toml")) == "" {
				t.Fatalf("exit %d, %d requests\n%s", code, n, screen)
			}
			verify, ca := "false", ""
			if !tc.manual {
				verify, ca = "true", `,"caFile":`+quoted(caFile)
			}
			jiraField := ""
			if token := strings.TrimSpace(tc.jira); token != "" {
				jiraField = `,"token":"` + token + `"`
			}
			w.wantSettings(`{"version":1,"tlsVerify":` + verify +
				`,"jira":{"url":"` + jiraURL + `","apiVersion":"10.7"` + jiraField + ca +
				`},"bitbucket":{"url":"` + bbURL + `","projectKey":"APP","token":"` + strings.TrimSpace(tc.bitbucket) + `","userSlug":"lee"` + ca + `}}`)
			w.savedWithout(tc.missing...)
		})
	}
}

// After a rejection the user can enter another token or leave it out. Neither the rejected token nor
// the saved one that it replaced is saved, and stopping writes nothing.
func TestOptionalTokenAfterRejection(t *testing.T) {
	const stale, bad = "stale-token-sentinel", "rejected-token-sentinel"
	jiraOnly := func(url, token string) string {
		return `{"version":1,"tlsVerify":false,"jira":{"url":"` + url + `","apiVersion":"10.7"` + token + `}}`
	}
	noAgents := script([]step{ask("(none = no agents): ", "none"), ask(savePrompt, "")}, pathAnswer("n"))
	setup := func(t *testing.T) (*world, *fakeServer) {
		t.Parallel()
		w, srv := newWorld(t), newFakeServer(t, false)
		w.secrets = []string{stale, bad}
		return w, srv
	}
	forbid := func(srv *fakeServer) {
		srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
			if r.Header.Get("Authorization") != "Bearer "+bad {
				return false
			}
			rw.WriteHeader(http.StatusForbidden)
			return true
		}
	}

	t.Run("saved token, 401", func(t *testing.T) {
		w, srv := setup(t)
		w.saveSettings(jiraOnly(srv.URL, `,"token":"`+stale+`"`))
		code, screen := w.run(script([]step{ask(listPrompt, ""), ask(tokenRetry, ""), ask(tokenMenu, "3")}, noAgents)...)
		// A saved token was not typed in this run, so the plain text warning precedes the retry.
		paste := ""
		if onWindows {
			paste = " Right-click to paste."
		}
		has(t, screen, "Rejected (401). The token may be wrong, expired or revoked.\n"+
			"Warning: Credentials are saved as plain text. Any program you run can read them.\nFile: "+w.settings()+
			"\nWhat you type or paste shows as *."+paste+"\n"+tokenRetry+"\n"+tokenMenu+"3\n"+skipLine)
		lacks(t, screen, "Not checked:")
		if n := len(srv.seen()); code != 0 || n != 1 {
			t.Fatalf("exit %d, %d requests\n%s", code, n, screen)
		}
		w.wantSettings(jiraOnly(srv.URL, ""))
		w.savedWithout("jira.token")
	})

	t.Run("replacement, 403", func(t *testing.T) {
		w, srv := setup(t)
		forbid(srv)
		w.saveSettings(savedDoc(srv.URL))
		code, screen := w.run(script([]step{
			ask(listPrompt, "7"), ask(listPrompt, ""),
			ask("New Bitbucket token (press Enter to keep the saved one): ", bad),
			ask(tokenRetry, ""), ask(tokenMenu, "3"),
		}, noAgents)...)
		has(t, screen, "Rejected (403). The token may be wrong, expired or revoked.\n", tokenMenu+"3\n"+skipLine)
		if n := strings.Count(screen, "> Personal Access Token."); n != 2 {
			t.Errorf("Bitbucket token help shown %d times, want at both token questions", n)
		}
		for _, request := range srv.seen() {
			if strings.HasSuffix(request, " Bearer "+bbToken) {
				t.Error("the replaced token was sent")
			}
		}
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, screen)
		}
		w.wantSettings(strings.Replace(savedDoc(srv.URL), `"token":"`+bbToken+`"`, `"token":""`, 1))
		w.savedWithout("bitbucket.token")
	})

	// Leaving the token out after a rejected replacement removes the saved token for good: it does
	// not come back when the address changes and returns.
	t.Run("rejected replacement, address changed and restored", func(t *testing.T) {
		for name, tc := range map[string]struct {
			tokenRow, urlRow, path, prompt, old, saved, field string
		}{
			"Jira": {tokenRow: "3", urlRow: "1", path: "/jira", prompt: "New Jira token (press Enter to keep the saved one): ",
				old: jiraToken, saved: `,"token":"` + jiraToken + `"`, field: "jira.token"},
			"Bitbucket": {tokenRow: "7", urlRow: "5", path: "/git", prompt: "New Bitbucket token (press Enter to keep the saved one): ",
				old: bbToken, saved: bbToken, field: "bitbucket.token"},
		} {
			t.Run(name, func(t *testing.T) {
				w, srv := setup(t)
				other := newFakeServer(t, false)
				w.saveSettings(savedDoc(srv.URL))
				original, changed := srv.URL+tc.path, other.URL+tc.path
				code, screen := w.run(script([]step{
					ask(listPrompt, tc.tokenRow), ask(listPrompt, ""),
					ask(tc.prompt, bad),
					ask(tokenRetry, ""), ask(tokenMenu, "3"),
					ask("(none = no agents): ", "none"),
					ask(savePrompt, "4"), ask(listPrompt, tc.urlRow), ask("["+original+"]: ", changed), ask(listPrompt, ""),
					ask(skipPrompt, ""),
					ask(savePrompt, "4"), ask(listPrompt, tc.urlRow), ask("["+changed+"]: ", original), ask(listPrompt, ""),
					ask(skipPrompt, ""), // asked again, so nothing was restored
					ask(savePrompt, ""),
				}, pathAnswer("n"))...)
				if code != 0 || len(other.seen()) != 0 {
					t.Fatalf("exit %d, %d requests to the changed address\n%s", code, len(other.seen()), screen)
				}
				for _, request := range srv.seen() {
					if strings.HasSuffix(request, " Bearer "+tc.old) {
						t.Error("the replaced token was sent")
					}
				}
				w.wantSettings(strings.Replace(savedDoc(srv.URL), tc.saved, "", 1))
				w.savedWithout(tc.field)
			})
		}
	})

	t.Run("retry and settings, then leave it out", func(t *testing.T) {
		w, srv := setup(t)
		forbid(srv)
		team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7"}}`)
		code, screen := w.run(script([]step{
			ask(templateAsk, team), ask(listPrompt, ""),
			ask("Token: ", bad),
			ask(tokenRetry, ""), ask(tokenMenu, ""), // Enter retries
			ask(tokenRetry, ""), ask(tokenMenu, "1"),
			ask(tokenRetry, ""), ask(tokenMenu, "2"),
			ask(listPrompt, ""),
			ask(skipPrompt, ""),
		}, noAgents)...)
		has(t, screen, skipPrompt+"\n"+skipLine)
		if n := len(srv.seen()); code != 0 || n != 1 {
			t.Fatalf("exit %d, %d requests\n%s", code, n, screen)
		}
		w.savedWithout("jira.token")
	})

	const jiraProbe, bbProbe = "/jira/rest/api/2/myself Bearer ", "/git/rest/api/1.0/dashboard/pull-requests Bearer "
	for name, tc := range map[string]struct {
		accepted, rejection string
		steps               []step
		probes              []string
	}{
		"saved Jira token, 401, then accepted": {
			accepted: jiraToken, rejection: "Rejected (401). ",
			steps:  []step{ask(listPrompt, ""), ask(tokenRetry, ""), ask(tokenMenu, ""), ask(tokenRetry, jiraToken)},
			probes: []string{jiraProbe + stale, jiraProbe + jiraToken, bbProbe + bbToken},
		},
		"Bitbucket replacement, 403, then accepted": {
			accepted: bbToken, rejection: "Rejected (403). ",
			steps: []step{
				ask(listPrompt, "7"), ask(listPrompt, ""),
				ask("New Bitbucket token (press Enter to keep the saved one): ", bad),
				ask(tokenRetry, ""), ask(tokenMenu, "1"), ask(tokenRetry, bbToken),
			},
			probes: []string{jiraProbe + jiraToken, bbProbe + bad, bbProbe + bbToken},
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := setup(t)
			forbid(srv)
			w.saveSettings(strings.Replace(savedDoc(srv.URL), tc.accepted, stale, 1))
			code, screen := w.run(script(tc.steps, noAgents)...)
			has(t, screen, tc.rejection)
			if got := srv.seen(); !slices.Equal(got, tc.probes) {
				t.Errorf("%d requests, want %d: the rejected token, then the accepted one, never a replaced one", len(got), len(tc.probes))
			}
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
			w.wantSettings(savedDoc(srv.URL))
			w.saved()
		})
	}

	for name, saved := range map[string]bool{"stop, saved file": true, "stop, no file": false} {
		t.Run(name, func(t *testing.T) {
			w, srv := setup(t)
			forbid(srv)
			var steps []step
			ending := "Setup stopped. No settings were saved.\n"
			if saved {
				w.saveSettings(jiraOnly(srv.URL, `,"token":"`+stale+`"`))
				steps = []step{ask(listPrompt, "")}
				ending = "Setup stopped. Your earlier settings were not changed.\n"
			} else {
				team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7"}}`)
				steps = []step{ask(templateAsk, team), ask(listPrompt, ""), ask("Token: ", bad)}
			}
			before := w.read(w.settings())
			code, screen := w.run(append(steps, ask(tokenRetry, ""), ask(tokenMenu, "4"))...)
			has(t, screen, ending)
			lacks(t, screen, skipLine)
			if code != 130 || w.read(w.settings()) != before {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// A rerun of tokenless settings offers and asks again, and an old token never follows a changed
// address.
func TestOptionalTokenRerun(t *testing.T) {
	const envJira, envBitbucket = "environment-jira-sentinel", "environment-bitbucket-sentinel"

	t.Run("declined offers", func(t *testing.T) {
		t.Parallel()
		w, srv := newWorld(t), newFakeServer(t, false)
		w.secrets = []string{envJira, envBitbucket}
		w.env["JIRA_BASE_URL"], w.env["JIRA_ACCESS_TOKEN"] = srv.URL+"/jira", envJira
		w.env["BITBUCKET_BASE_URL"], w.env["BITBUCKET_BEARER_TOKEN"] = srv.URL+"/git", envBitbucket
		doc := func(jira, bitbucket string) string {
			return `{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `/jira","apiVersion":"10.7"` + jira +
				`},"bitbucket":{"url":"` + srv.URL + `/git","projectKey":"APP","token":"` + bitbucket + `","userSlug":"lee"}}`
		}
		w.saveSettings(doc("", ""))
		rerun := func(jira, bitbucket string) string {
			t.Helper()
			code, screen := w.run(script([]step{
				ask(listPrompt, ""),
				ask("Use it? [Y/n]: ", "n"), ask(skipPrompt, jira),
				ask("Use it? [Y/n]: ", "n"), ask(skipPrompt, bitbucket),
				ask("(none = no agents): ", "none"), ask(savePrompt, ""),
			}, pathAnswer("n"))...)
			settings, _, _ := strings.Cut(screen, "Step 2 of 3")
			lacks(t, settings, "****", "Jira token ", "Bitbucket token ", "Cannot")
			has(t, screen, "  Found JIRA_ACCESS_TOKEN in your environment for this URL.\n",
				"  Found BITBUCKET_BEARER_TOKEN in your environment for this URL.\n")
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
			return screen
		}

		rerun("", "")
		if n := len(srv.seen()); n != 0 {
			t.Fatalf("%d requests without a token", n)
		}
		w.wantSettings(doc("", ""))

		rerun(jiraToken, bbToken)
		want := []string{"/jira/rest/api/2/myself Bearer " + jiraToken, "/git/rest/api/1.0/dashboard/pull-requests Bearer " + bbToken}
		if got := srv.seen(); !slices.Equal(got, want) {
			t.Errorf("%d requests, want one with each typed token", len(got))
		}
		w.wantSettings(doc(`,"token":"`+jiraToken+`"`, bbToken))
		w.saved()
	})

	for name, restore := range map[string]bool{"changed address left out": false, "original address restored": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, srv, other := newWorld(t), newFakeServer(t, false), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			original, changed := srv.URL+"/jira", other.URL+"/jira"
			steps := []step{
				ask(listPrompt, "1"), ask("["+original+"]: ", changed), ask(listPrompt, ""),
				ask(skipPrompt, ""),
				ask("(none = no agents): ", "none"),
			}
			if restore {
				steps = append(steps, ask(savePrompt, "4"), ask(listPrompt, "1"), ask("["+changed+"]: ", original), ask(listPrompt, ""))
			}
			code, screen := w.run(script(append(steps, ask(savePrompt, "")), pathAnswer("n"))...)
			if n := len(other.seen()); code != 0 || n != 0 {
				t.Fatalf("exit %d, %d requests to the changed address\n%s", code, n, screen)
			}
			if restore {
				w.wantSettings(savedDoc(srv.URL))
				w.saved()
				return
			}
			w.wantSettings(strings.Replace(savedDoc(srv.URL), original+`","apiVersion":"10.7","token":"`+jiraToken+`"`, changed+`","apiVersion":"10.7"`, 1))
			w.savedWithout("jira.token")
		})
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

// A space after the address of a team does not change the origin that setup shows, neither for the
// http warning nor for a blocked redirect.
func TestMixedURLOriginWithASpaceAfterTheAddress(t *testing.T) {
	w, srv, target := newWorld(t), newFakeServer(t, false), newFakeServer(t, false)
	targets := recordTargets(srv)
	record := srv.override
	srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
		record(rw, r)
		http.Redirect(rw, r, target.URL+"/login", http.StatusFound)
		return true
	}
	base := srv.URL + "/my wiki%2F "
	team := w.template(`{"version":1,"jira":{"url":"` + base + `","apiVersion":"10.7"}}`)
	code, screen := w.run(
		ask(templateAsk, team), ask(listPrompt, ""),
		ask("Token: ", jiraToken),
		keys("Jira URL (none = do not use Jira): ", "\x03"),
	)
	has(t, screen,
		"Warning: The Jira URL uses http. Your credentials are sent without encryption.\n",
		"Jira ("+base+")\n",
		"    from  "+srv.URL+"\n    to    "+target.URL+"\n",
	)
	if got := targets(); code != 130 || !slices.Equal(got, []string{"/my%20wiki%2F/rest/api/2/myself"}) || len(target.seen()) != 0 {
		t.Fatalf("exit %d, requests %q, %d requests to the target\n%s", code, got, len(target.seen()), screen)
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

// recordTargets collects the request lines as they arrive, with their escapes.
func recordTargets(srv *fakeServer) func() []string {
	var targets []string
	srv.override = func(_ http.ResponseWriter, r *http.Request) bool {
		srv.mu.Lock()
		targets = append(targets, r.RequestURI)
		srv.mu.Unlock()
		return false
	}
	return func() []string {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		out := targets
		targets = nil
		return out
	}
}

// Sign-in and the clients that the agents start send the same context path to the server, and the
// address stays as the user or the team wrote it.
func TestContextPathIsTheSameForSetupAndClients(t *testing.T) {
	for name, tc := range map[string]struct {
		suffix, prefix string
		team           bool // the address comes from a team template
	}{
		"encoded slash":                         {suffix: "/a%2Fb", prefix: "/a%2Fb"},
		"encoded slash and ending slash":        {suffix: "/a%2Fb/", prefix: "/a%2Fb"},
		"space":                                 {suffix: "/my wiki", prefix: "/my%20wiki"},
		"encoded percent sign":                  {suffix: "/a%25b", prefix: "/a%25b"},
		"encoded escape":                        {suffix: "/a%252Fb", prefix: "/a%252Fb"},
		"plain":                                 {},
		"space, encoded slash and ending slash": {suffix: "/my wiki%2F/", prefix: "/my%20wiki%2F"},
		"space before an encoded slash":         {suffix: "/my wiki%2Fb", prefix: "/my%20wiki%2Fb"},
		"accented letter before encoded slash":  {suffix: "/é%2Fb", prefix: "/%C3%A9%2Fb"},
		"space after a team address":            {suffix: "/wiki ", prefix: "/wiki", team: true},
		"space inside, before the ending slash": {suffix: "/wiki /", prefix: "/wiki%20"},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			targets := recordTargets(srv)
			base := srv.URL + tc.suffix
			steps := []step{ask(listPrompt, "")}
			if tc.team {
				team := w.template(`{"version":1,"jira":{"url":"` + base + `","apiVersion":"10.7"},"confluence":{"url":"` + base +
					`"},"bitbucket":{"url":"` + base + `","projectKey":"APP"}}`)
				steps = []step{ask(templateAsk, team), ask(listPrompt, ""), ask("Token: ", jiraToken),
					ask("[lee]: ", ""), ask("Password: ", password), ask("Token: ", bbToken)}
			} else {
				w.saveSettings(`{"version":1,"tlsVerify":false,
"jira":{"url":"` + base + `","apiVersion":"10.7","token":"` + jiraToken + `"},
"confluence":{"url":"` + base + `","username":"lee","password":"` + password + `"},
"bitbucket":{"url":"` + base + `","projectKey":"APP","token":"` + bbToken + `","userSlug":"lee"}}`)
			}
			code, screen := w.run(script(steps, []step{ask("(none = no agents): ", "none"), ask(savePrompt, "")}, pathAnswer("n"))...)
			want := []string{
				tc.prefix + "/rest/api/2/myself",
				tc.prefix + "/rest/api/user/current",
				tc.prefix + "/rest/api/1.0/dashboard/pull-requests?limit=1",
			}
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
			// A wrong request of setup must not hide what the clients send.
			if got := targets(); !slices.Equal(got, want) {
				t.Errorf("setup: requests %q, want %q", got, want)
			}
			has(t, screen, "Jira ("+base+")\n", "Confluence ("+base+")\n", "Bitbucket ("+base+")\n")

			file := w.saved()
			if file.Jira.URL != base || file.Confluence.URL != base || file.Bitbucket.URL != base {
				t.Errorf("saved %q, %q and %q, want %q", file.Jira.URL, file.Confluence.URL, file.Bitbucket.URL, base)
			}
			env := map[string]string{
				"JIRA_BASE_URL": base, "JIRA_API_VERSION": "10.7", "JIRA_ACCESS_TOKEN": jiraToken,
				"CONFLUENCE_BASE_URL": base,
				"BITBUCKET_BASE_URL":  base, "BITBUCKET_PROJECT_KEY": "APP", "BITBUCKET_BEARER_TOKEN": bbToken,
			}
			for source, lookup := range map[string]func(string) string{
				"file":        file.Lookup,
				"environment": func(name string) string { return env[name] },
			} {
				shared, _, err := config.LoadShared(lookup)
				if err != nil {
					t.Fatal(err)
				}
				jiraConfig, _, jiraErr := jira.LoadConfig(lookup, shared)
				confluenceConfig, _, confluenceErr := confluence.LoadConfig(lookup, shared)
				bitbucketConfig, _, bitbucketErr := bitbucket.LoadConfig(lookup, shared)
				if err := errors.Join(jiraErr, confluenceErr, bitbucketErr); err != nil {
					t.Fatal(err)
				}
				ctx, cred := context.Background(), auth.NewCredential("lee", password)
				err = errors.Join(
					jiraclient.New(jiraConfig.BaseURL.String(), srv.Client(), 0).GetJSON(ctx, cred, "myself", nil, nil),
					confluenceclient.New(confluenceConfig.BaseURL.String(), srv.Client(), 0).GetJSON(ctx, cred, "user/current", nil, nil),
					bitbucketclient.New(bitbucketConfig.BaseURL.String(), "APP", bbToken, srv.Client(), 0, bitbucketclient.Options{}).
						DoJSON(ctx, http.MethodGet, bitbucketclient.Endpoint{Path: "/dashboard/pull-requests"}, map[string][]string{"limit": {"1"}}, nil, nil),
				)
				if got := targets(); err != nil || !slices.Equal(got, want) {
					t.Errorf("clients from the %s: requests %q, want %q (%v)", source, got, want, err)
				}
			}
		})
	}
}

// An address that is not valid is refused by the file, the environment and the dialogue, and
// nothing is sent to it.
func TestContextPathRefusesInvalidAddresses(t *testing.T) {
	const (
		notValid = "is not a valid URL"
		scheme   = "must start with https:// or http://"
		extra    = "must not include a user name, query or fragment"
	)
	escapes := []string{"/a%zz", "/a b%zz", "/a%", "/a b%2", "/50% b"}
	for _, suffix := range escapes {
		base := "https://wiki.example" + suffix
		file := &config.File{
			Version:    config.FileVersion,
			Jira:       &config.Jira{URL: base, APIVersion: "10.7", Token: jiraToken},
			Confluence: &config.Confluence{URL: base},
			Bitbucket:  &config.Bitbucket{URL: base, ProjectKey: "APP", Token: bbToken},
		}
		if got := file.ModuleErrors(); len(got) != 3 || got[0].Reason != notValid || got[1].Reason != notValid || got[2].Reason != notValid {
			t.Errorf("file with %q: %v", suffix, got)
		}
		env := map[string]string{
			"JIRA_BASE_URL": base, "CONFLUENCE_BASE_URL": base,
			"BITBUCKET_BASE_URL": base, "BITBUCKET_PROJECT_KEY": "APP", "BITBUCKET_BEARER_TOKEN": bbToken,
		}
		lookup := func(name string) string { return env[name] }
		_, _, jiraErr := jira.LoadConfig(lookup, config.Shared{})
		_, _, confluenceErr := confluence.LoadConfig(lookup, config.Shared{})
		_, _, bitbucketErr := bitbucket.LoadConfig(lookup, config.Shared{})
		if jiraErr == nil || confluenceErr == nil || bitbucketErr == nil {
			t.Errorf("environment with %q: %v, %v, %v", suffix, jiraErr, confluenceErr, bitbucketErr)
		}
	}

	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(`{"version":1,"confluence":{"url":"` + srv.URL + `/wiki"}}`)
	steps := []step{ask(listPrompt, "2")}
	type refusal struct{ address, reason string }
	refusals := []refusal{
		{"ftp" + strings.TrimPrefix(srv.URL, "http") + "/wiki", scheme},
		{srv.URL + "/wiki?q=1", extra},
		{srv.URL + "/wiki#part", extra},
		{strings.Replace(srv.URL, "://", "://lee@", 1) + "/wiki", extra},
	}
	for _, suffix := range escapes {
		refusals = append(refusals, refusal{srv.URL + suffix, notValid})
	}
	var want strings.Builder
	for _, r := range refusals {
		steps = append(steps, ask("]: ", r.address))
		want.WriteString("The URL " + r.reason + ".\n")
	}
	code, screen := w.run(append(steps, keys("]: ", "\x03"))...)
	var got strings.Builder
	for line := range strings.Lines(screen) {
		if _, message, found := strings.Cut(line, "The URL "); found {
			got.WriteString("The URL " + strings.TrimRight(message, "\r\n") + "\n")
		}
	}
	if code != 130 || got.String() != want.String() || len(srv.seen()) != 0 {
		t.Fatalf("exit %d, %d requests\n%s", code, len(srv.seen()), screen)
	}
}

// A question mark or number sign with nothing after it is accepted from the environment. The
// clients then send the targets that they sent before.
func TestContextPathWithABareQueryOrFragment(t *testing.T) {
	for _, tc := range []struct{ suffix, prefix, query string }{
		{"?", "", "?"},
		{"/?", "", "?"},
		{"/wiki?", "/wiki", "?"},
		{"/wiki/?", "/wiki", "?"},
		{"/wiki//?", "/wiki", "?"},
		{"/a%2Fb/?", "/a%2Fb", "?"},
		{"#", "", ""},
		{"/#", "", ""},
		{"/wiki#", "/wiki", ""},
		{"/wiki/#", "/wiki", ""},
		{"/wiki/?#", "/wiki", "?"},
	} {
		t.Run(tc.suffix, func(t *testing.T) {
			srv := newFakeServer(t, false)
			targets := recordTargets(srv)
			base := srv.URL + tc.suffix
			env := map[string]string{
				"JIRA_BASE_URL": base, "CONFLUENCE_BASE_URL": base,
				"BITBUCKET_BASE_URL": base, "BITBUCKET_PROJECT_KEY": "APP", "BITBUCKET_BEARER_TOKEN": bbToken,
			}
			lookup := func(name string) string { return env[name] }
			jiraConfig, _, jiraErr := jira.LoadConfig(lookup, config.Shared{})
			confluenceConfig, _, confluenceErr := confluence.LoadConfig(lookup, config.Shared{})
			bitbucketConfig, _, bitbucketErr := bitbucket.LoadConfig(lookup, config.Shared{})
			if err := errors.Join(jiraErr, confluenceErr, bitbucketErr); err != nil {
				t.Fatal(err)
			}
			ctx, cred := context.Background(), auth.NewCredential("lee", password)
			err := errors.Join(
				jiraclient.New(jiraConfig.BaseURL.String(), srv.Client(), 0).GetJSON(ctx, cred, "myself", nil, nil),
				confluenceclient.New(confluenceConfig.BaseURL.String(), srv.Client(), 0).GetJSON(ctx, cred, "user/current", nil, nil),
				bitbucketclient.New(bitbucketConfig.BaseURL.String(), "APP", bbToken, srv.Client(), 0, bitbucketclient.Options{}).
					DoJSON(ctx, http.MethodGet, bitbucketclient.Endpoint{Path: "/dashboard/pull-requests"}, map[string][]string{"limit": {"1"}}, nil, nil),
			)
			want := []string{
				tc.prefix + "/rest/api/2/myself" + tc.query,
				tc.prefix + "/rest/api/user/current" + tc.query,
				tc.prefix + "/rest/api/1.0/dashboard/pull-requests?limit=1",
			}
			if got := targets(); err != nil || !slices.Equal(got, want) {
				t.Errorf("requests %q, want %q (%v)", got, want, err)
			}
		})
	}
}

// Only spellings of the same address share a credential. An encoded slash is not a slash, also in
// an address that has to be encoded in other places.
func TestMixedURLComparison(t *testing.T) {
	const host = "https://wiki.example"
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{host + "/wiki", "HTTPS://WIKI.Example:443/wiki//", true},
		{host + "/my wiki", host + "/my%20wiki", true},
		{host + "/é", host + "/%C3%A9", true},
		{host + "/my wiki%2F", host + "/my wiki%2F/", true},
		{host + "/my wiki%2F", host + "/my%20wiki%2F", true},
		{host + "/é%2Fb", host + "/%C3%A9%2Fb", true},
		{host + "/wiki ", host + "/wiki", true},
		{" " + host + "/wiki\t", host + "/wiki", true},
		{host + "/wiki", "http://wiki.example/wiki", false},
		{host + "/wiki", "https://other.example/wiki", false},
		{host + "/wiki", "https://wiki.example:8443/wiki", false},
		{host + "/wiki", host + "/Wiki", false},
		{host + "/wiki /", host + "/wiki", false},
		{host + "/a%2Fb", host + "/a/b", false},
		{host + "/a%252Fb", host + "/a%2Fb", false},
		{host + "/a;b", host + "/a%3Bb", false},
		{host + "/a%2fb", host + "/a%2Fb", false},
		{host + "/%41", host + "/A", false},
		{host + "/my wiki%2F", host + "/my wiki", false},
		{host + "/my wiki%2Fb", host + "/my wiki/b", false},
		{host + "/a b%252Fc", host + "/a b%2Fc", false},
		{host + "/a b;c", host + "/a b%3Bc", false},
		{host + "/a b%2fc", host + "/a b%2Fc", false},
		{host + "/a b%41", host + "/a bA", false},
	} {
		if got := sameServer(tc.a, tc.b); got != tc.same {
			t.Errorf("sameServer(%q, %q) = %t", tc.a, tc.b, got)
		}
		if got := sameServer(tc.b, tc.a); got != tc.same {
			t.Errorf("sameServer(%q, %q) = %t", tc.b, tc.a, got)
		}
	}
}

// promptAfterScript keeps the first prompt that follows the script and cancels there. It accepts
// an offer from the environment instead, so that a wrong offer shows the request that it causes.
type promptAfterScript struct {
	*scriptConsole
	next *string
}

func (c promptAfterScript) Write(p []byte) (int, error) {
	n, err := c.scriptConsole.Write(p)
	c.mu.Lock()
	screen := c.screen.String()
	after := len(c.steps) == 0 && len(screen) > c.at
	c.mu.Unlock()
	if after && strings.HasSuffix(string(p), ": ") {
		prompt := screen[strings.LastIndex(screen, "\n")+1:]
		if *c.next == "" {
			*c.next = prompt
		}
		if strings.HasSuffix(prompt, "Use it? [Y/n]: ") {
			c.in <- []byte("\r")
		} else {
			c.in <- []byte("\x03")
		}
	}
	return n, err
}

// runToNextPrompt plays the script like run and returns the prompt that comes after it.
func runToNextPrompt(w *world, steps ...step) (code int, screen, next string) {
	w.t.Helper()
	con := &scriptConsole{steps: steps, in: make(chan []byte, len(steps)+8), done: make(chan struct{})}
	w.con = con
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	w.cancel = cancel
	sys := w.system(con)
	sys.openConsole = func() (console.Device, error) { return promptAfterScript{con, &next}, nil }
	code = sys.run(ctx, io.Discard)
	con.mu.Lock()
	defer con.mu.Unlock()
	screen = con.screen.String()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || len(con.steps) > 0 {
		w.t.Fatalf("script stopped (exit %d)\n%s", code, screen)
	}
	return code, screen, next
}

// A saved or environment credential goes to another spelling of its address, but never to another
// context path: not after a direct edit, not through a third address and not from the environment.
func TestMixedURLNeedsItsOwnCredential(t *testing.T) {
	const dropped = "The saved Confluence password is for the old URL. You will enter a new one in step 2.\n"
	for name, tc := range map[string]struct {
		from, to string
		same     bool
	}{
		"encoded slash after a space": {from: "/my wiki", to: "/my wiki%2F"},
		"slash or encoded slash":      {from: "/team a/b", to: "/team a%2Fb"},
		"raw or encoded space":        {from: "/my wiki", to: "/my%20wiki", same: true},
	} {
		for _, route := range []string{"edited", "changed through another address", "environment"} {
			t.Run(name+"/"+route, func(t *testing.T) {
				w, srv := newWorld(t), newFakeServer(t, false)
				targets := recordTargets(srv)
				from, to := srv.URL+tc.from, srv.URL+tc.to
				edit := func(old, address string) []step {
					return []step{ask(listPrompt, "2"), ask("Confluence URL (none = do not use Confluence) ["+old+"]: ", address)}
				}
				var steps []step
				fresh := "  User name (press Enter to sign in later): "
				switch route {
				case "edited":
					steps = edit(from, to)
				case "changed through another address":
					steps = script(edit(from, srv.URL+"/other"), edit(srv.URL+"/other", to))
				case "environment":
					w.env["JIRA_BASE_URL"], w.env["JIRA_ACCESS_TOKEN"] = from, jiraToken
					team := w.template(`{"version":1,"jira":{"url":"` + to + `","apiVersion":"10.7"}}`)
					steps = []step{ask(templateAsk, team)}
					fresh = "  Token: "
				}
				if route != "environment" {
					w.saveSettings(`{"version":1,"tlsVerify":false,"confluence":{"url":"` + from + `","username":"lee","password":"` + password + `"}}`)
				}
				code, screen, next := runToNextPrompt(w, append(steps, ask(listPrompt, ""))...)
				if code != 130 {
					t.Fatalf("exit %d\n%s", code, screen)
				}
				sent := targets()
				if tc.same {
					if len(sent) != 1 || len(srv.seen()) != 1 || strings.HasSuffix(srv.seen()[0], " ") || next == fresh {
						t.Errorf("requests %q, next prompt %q: the credential must stay usable\n%s", sent, next, screen)
					}
					if route == "edited" {
						lacks(t, screen, dropped)
					}
					return
				}
				if len(sent) != 0 {
					t.Errorf("requests %q with a credential of %q", sent, tc.from)
				}
				if next != fresh {
					t.Errorf("next prompt %q, want %q", next, fresh)
				}
				if route == "environment" {
					lacks(t, screen, "Found JIRA_ACCESS_TOKEN")
				} else {
					has(t, screen, dropped)
				}
			})
		}
	}
}

// Names and queries that callers give to the clients keep their encoding.
func TestClientsKeepRawNamesAndQueries(t *testing.T) {
	srv := newFakeServer(t, false)
	targets := recordTargets(srv)
	ctx, cred := context.Background(), auth.NewCredential("lee", password)
	jiraClient := jiraclient.New(srv.URL, srv.Client(), 0)
	confluenceClient := confluenceclient.New(srv.URL, srv.Client(), 0)
	query := map[string][]string{"q": {"a b", "%2F"}}
	var want []string
	for _, tc := range []struct{ raw, sent string }{
		{"50%", "50%25"}, {"a b", "a%20b"}, {"a%2Fb", "a%252Fb"}, {"..", ".."}, {"x?y=z", "x%3Fy=z"},
	} {
		// The server knows none of these names; only the request counts.
		_ = jiraClient.GetJSON(ctx, cred, "issue/"+tc.raw, query, nil)
		_ = confluenceClient.GetJSON(ctx, cred, "content/"+tc.raw, query, nil)
		want = append(want, "/rest/api/2/issue/"+tc.sent+"?q=a+b&q=%252F", "/rest/api/content/"+tc.sent+"?q=a+b&q=%252F")
	}
	_ = bitbucketclient.New(srv.URL, "APP", bbToken, srv.Client(), 0, bitbucketclient.Options{}).
		DoJSON(ctx, http.MethodGet, bitbucketclient.Endpoint{Path: "/projects/APP/repos/a%2Fb"}, query, nil, nil)
	want = append(want, "/rest/api/1.0/projects/APP/repos/a%2Fb?q=a+b&q=%252F")
	if got := targets(); !slices.Equal(got, want) {
		t.Fatalf("requests %q, want %q", got, want)
	}
}

// answering is the scripted console that also answers prompts which only some runs show.
type answering struct {
	*scriptConsole
	answers map[string]string // by the end of the screen
}

func (a answering) Write(p []byte) (int, error) {
	n, err := a.scriptConsole.Write(p)
	a.mu.Lock()
	screen := a.screen.String()
	a.mu.Unlock()
	for prompt, answer := range a.answers {
		if len(p) > 0 && strings.HasSuffix(screen, prompt) {
			a.in <- []byte(answer + "\r")
		}
	}
	return n, err
}

// The menu of a check that did not succeed.
const uncheckedMenu = "  1. Try again\n  2. Continue without checking\n  3. Change settings\n  Choose [1]: "

// runAnswering plays the script like run, and leaves a failed check unchecked whenever the menu
// appears. The caller decides which text must not be on the screen.
func runAnswering(w *world, steps ...step) (int, string) {
	w.t.Helper()
	con := &scriptConsole{steps: steps, in: make(chan []byte, len(steps)+8), done: make(chan struct{})}
	w.con = con
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	w.cancel = cancel
	sys := w.system(con)
	sys.openConsole = func() (console.Device, error) {
		return answering{con, map[string]string{uncheckedMenu: "2", "  Password: ": password}}, nil
	}
	code := sys.run(ctx, io.Discard)
	con.mu.Lock()
	defer con.mu.Unlock()
	screen := con.screen.String()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || len(con.steps) > 0 {
		w.t.Fatalf("script stopped (exit %d)\n%s", code, screen)
	}
	return code, screen
}

// echoName makes the server answer the sign-in of one product with name as the user name.
func echoName(srv *fakeServer, product, name string) {
	srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
		switch {
		case product == "Jira" && strings.HasSuffix(r.URL.Path, "/rest/api/2/myself"):
			io.WriteString(rw, `{"name":`+quoted(name)+`}`)
		case product == "Confluence" && strings.HasSuffix(r.URL.Path, "/rest/api/user/current"):
			io.WriteString(rw, `{"type":"known","username":`+quoted(name)+`}`)
		default:
			return false
		}
		return true
	}
}

// A server that returns the credential as the user name has not signed anyone in.
func TestEchoedCredentialIsNotAUserName(t *testing.T) {
	basic := base64.RawStdEncoding.EncodeToString([]byte("lee:" + password))
	for name, tc := range map[string]struct{ product, echo, doc string }{
		"token":                  {"Jira", jiraToken, `"jira":{"url":"%s","apiVersion":"10.7","token":"` + jiraToken + `"}`},
		"password in other case": {"Jira", strings.ToUpper(password), `"jira":{"url":"%s","apiVersion":"legacy","username":"lee","password":"` + password + `"}`},
		"password percent encoded": {"Jira", "password%2Dsentinel",
			`"jira":{"url":"%s","apiVersion":"legacy","username":"lee","password":"` + password + `"}`},
		"Basic value without padding": {"Jira", basic, `"jira":{"url":"%s","apiVersion":"legacy","username":"lee","password":"` + password + `"}`},
		"Confluence password":         {"Confluence", password, `"confluence":{"url":"%s","username":"lee","password":"` + password + `"}`},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			echoName(srv, tc.product, tc.echo)
			w.saveSettings(`{"version":1,"tlsVerify":false,` + strings.Replace(tc.doc, "%s", srv.URL, 1) + `}`)
			code, screen := runAnswering(w, script([]step{ask(listPrompt, ""), ask("(none = no agents): ", "none"), ask(savePrompt, "")}, pathAnswer("n"))...)
			has(t, screen,
				"Checking ... "+tc.product+" gave an unexpected answer (200).\n  Use the base address only, without a page path.\n"+uncheckedMenu,
				"Not checked: "+tc.product+". It may not work until you can reach it.\n")
			lacks(t, screen, "Signed in as", tc.echo)
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// The token that a server returns as the user name is not suggested, saved or sent on.
func TestEchoedTokenIsNotReused(t *testing.T) {
	setup := func(t *testing.T) (*world, *fakeServer, []step) {
		w, srv := newWorld(t), newFakeServer(t, false)
		echoName(srv, "Jira", jiraToken)
		team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7"},"confluence":{"url":"` + srv.URL +
			`/wiki"},"bitbucket":{"url":"` + srv.URL + `","projectKey":"APP"}}`)
		return w, srv, []step{ask(templateAsk, team), ask(listPrompt, ""), ask("Token: ", jiraToken)}
	}

	t.Run("not suggested for Confluence", func(t *testing.T) {
		w, _, steps := setup(t)
		code, screen := runAnswering(w, append(steps, keys("User name (", "\x03"))...)
		has(t, screen, "User name (press Enter to sign in later): ")
		lacks(t, screen, jiraToken)
		if code != 130 {
			t.Fatalf("exit %d\n%s", code, screen)
		}
	})

	rest := []step{ask("User name (", ""), ask("Token: ", bbToken), ask("(none = no agents): ", "none"), ask(savePrompt, "")}
	t.Run("not saved", func(t *testing.T) {
		w, _, steps := setup(t)
		code, screen := runAnswering(w, script(steps, rest, pathAnswer("n"))...)
		saved := w.saved()
		if code != 0 || saved.Jira.Token != jiraToken || saved.Confluence.Username != "" || saved.Bitbucket.UserSlug != "" {
			t.Fatalf("exit %d, Confluence user %q, Bitbucket user %q\n%s", code, saved.Confluence.Username, saved.Bitbucket.UserSlug, screen)
		}
		has(t, screen, "Bitbucket user       not set\n")
	})

	t.Run("not sent to Confluence", func(t *testing.T) {
		w, srv, steps := setup(t)
		_, screen := runAnswering(w, script(steps, rest, pathAnswer("n"))...)
		for _, request := range srv.seen() {
			path, authorization, _ := strings.Cut(request, " ")
			if strings.HasSuffix(path, "/rest/api/user/current") {
				t.Fatalf("Confluence got a sign-in: %s %s\n%s", path, authorization, screen)
			}
		}
	})
}

// A name equal to the entered one stays valid, even if a short password is part of it.
func TestEnteredUserNameIsNotAnEcho(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	srv.accept = append(srv.accept, "le")
	echoName(srv, "Jira", "Lee")
	w.saveSettings(`{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `","apiVersion":"legacy","username":"lee","password":"le"}}`)
	code, screen := w.run(script([]step{ask(listPrompt, ""), ask("(none = no agents): ", "none"), ask(savePrompt, "")}, pathAnswer("n"))...)
	has(t, screen, "Checking ... Signed in as Lee.\n")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, screen)
	}
}

// A redirect that carries the token in its host shows no host and is not followed.
func TestEchoedTokenInARedirectIsHidden(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
		http.Redirect(rw, r, "https://"+jiraToken+".example/", http.StatusFound)
		return true
	}
	team := w.template(`{"version":1,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7"}}`)
	code, screen := w.run(
		ask(templateAsk, team), ask(listPrompt, ""),
		ask("Token: ", jiraToken),
		keys("Jira URL (none = do not use Jira): ", "\x03"),
	)
	has(t, screen, "    to    https://?\n", "  Your token was not sent to the second address.\n")
	lacks(t, screen, jiraToken)
	if code != 130 || len(srv.seen()) != 1 {
		t.Fatalf("exit %d, origin requests %d\n%s", code, len(srv.seen()), screen)
	}
}
