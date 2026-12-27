package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
