package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
