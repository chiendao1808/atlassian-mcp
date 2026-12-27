package setup

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/platforms"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
)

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

// S17: messages for storage that setup must not use.
func TestUnsafeStorageMessages(t *testing.T) {
	for name, tc := range map[string]struct {
		reason storage.UnsafeReason
		line   string
	}{
		"other owner": {storage.OtherOwner, "This folder belongs to another user.\n"},
		"link":        {storage.NotPlain, "This is not a normal folder, for example a link.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dir := filepath.Dir(w.settings())
			w.wrapStore = func(f *storage.FileStore) storage.Store {
				return storeHook{FileStore: f, checks: func() error { return &storage.UnsafeError{Path: dir, Reason: tc.reason} }}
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
	faults := map[string]func(t *testing.T, f *storage.FileStore){
		"sync": func(_ *testing.T, f *storage.FileStore) {
			f.Sync = func(*os.File) error { return errors.New("injected") }
		},
		"replace": func(_ *testing.T, f *storage.FileStore) {
			f.Replace = func(string, string) error { return errors.New("injected") }
		},
		"partial replace": func(t *testing.T, f *storage.FileStore) {
			first := true
			f.Replace = func(from, to string) error {
				if first {
					first = false
					if err := os.Remove(to); err != nil {
						t.Error(err)
					}
					return errors.New("injected")
				}
				return platforms.MovePrivate(from, to)
			}
		},
		"read back": func(_ *testing.T, f *storage.FileStore) {
			first := true
			f.Replace = func(from, to string) error {
				if err := platforms.MovePrivate(from, to); err != nil || !first {
					return err
				}
				first = false
				return os.WriteFile(to, []byte("damaged"), 0o600)
			}
		},
		"new file not private": func(_ *testing.T, f *storage.FileStore) {
			inspect := f.Inspect
			f.Inspect = func(path string, dir bool) error {
				if strings.HasSuffix(path, ".tmp") {
					return &storage.UnsafeError{Path: path, Reason: storage.OpenToOthers}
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
			w.wrapStore = func(f *storage.FileStore) storage.Store { fault(t, f); return f }
			code, screen := w.run(script([]step{ask(listPrompt, "7"), ask(listPrompt, ""), ask("Token", "new-"+bbToken), ask(savePrompt, "")}, pathAnswer("n"))...)
			has(t, screen, "No new credentials were saved.\n", "Your earlier settings were not changed.\n")
			lacks(t, screen, "Rename or delete", "registered", "Saved ")
			if code != 1 || w.read(w.settings()) != before || len(w.residue()) != 0 || w.read(filepath.Join(w.home, ".codex", "config.toml")) != "" {
				t.Fatalf("exit %d, settings changed=%t, residue=%v", code, w.read(w.settings()) != before, w.residue())
			}
		})
	}
}

// REQ-007 and S17: without earlier settings, a save that fails after the file is in place removes
// it. The screen says that nothing was saved only if that is true.
func TestNewSettingsThatCannotBeVerified(t *testing.T) {
	for name, tc := range map[string]struct {
		fault func(t *testing.T, f *storage.FileStore, path string)
		held  bool // the file cannot be deleted
	}{
		"other content": {fault: func(t *testing.T, _ *storage.FileStore, path string) {
			if err := os.WriteFile(path, []byte("damaged"), 0o600); err != nil {
				t.Error(err)
			}
		}},
		"cannot be checked": {fault: func(_ *testing.T, f *storage.FileStore, path string) {
			inspect := f.Inspect
			f.Inspect = func(p string, dir bool) error {
				if p == path {
					return errors.New("injected")
				}
				return inspect(p, dir)
			}
		}},
		"cannot be deleted": {held: true, fault: func(t *testing.T, _ *storage.FileStore, path string) {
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
			w.wrapStore = func(f *storage.FileStore) storage.Store {
				f.Replace = func(from, to string) error {
					if err := platforms.MovePrivate(from, to); err != nil {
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
	w.wrapStore = func(f *storage.FileStore) storage.Store {
		moved := false
		f.Replace = func(from, to string) error {
			if moved {
				return errors.New("injected")
			}
			moved = true
			if err := platforms.MovePrivate(from, to); err != nil {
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
			if onWindows {
				// New terminals read the stored values, the machine part first. This terminal finds
				// this program also where a new one would not.
				if tc.otherFirst {
					w.machinePath, w.userPath = other, dir
					w.env["PATH"] = dir
				} else {
					w.userPath = w.env["PATH"]
				}
			}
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
						err = newFileStore(w.home).Save([]byte(other))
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
					w.wrapStore = func(f *storage.FileStore) storage.Store {
						sync := f.Sync
						f.Sync = func(file *os.File) error { apply(); return sync(file) }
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

// S17: "not changed" and "no new credentials" appear only when setup has proven them.
func TestFailedSaveClaimsOnlyWhatIsTrue(t *testing.T) {
	const (
		unchecked = "Setup could not check your settings file after the error. Check it before you run setup again:\n  "
		kept      = "Your earlier settings were not changed."
		nothing   = "No new credentials were saved."
	)
	damage := func(t *testing.T, from, to string) {
		if err := platforms.MovePrivate(from, to); err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(to, []byte("damaged"), 0o600); err != nil {
			t.Error(err)
		}
	}
	for name, tc := range map[string]struct {
		first bool // no earlier settings
		fault func(t *testing.T, f *storage.FileStore, path string)
		wants []string
		lacks []string
	}{
		"restored file cannot be verified": {
			fault: func(t *testing.T, f *storage.FileStore, _ string) {
				f.Replace = func(from, to string) error { damage(t, from, to); return nil }
			},
			wants: []string{unchecked}, lacks: []string{kept, nothing},
		},
		"unsafe file and no way back": {
			fault: func(t *testing.T, f *storage.FileStore, path string) {
				moved, inspect := false, f.Inspect
				f.Inspect = func(p string, dir bool) error {
					if moved && p == path {
						return &storage.UnsafeError{Path: p, Reason: storage.OpenToOthers}
					}
					return inspect(p, dir)
				}
				f.Replace = func(from, to string) error {
					if moved {
						return errors.New("injected")
					}
					moved = true
					return platforms.MovePrivate(from, to)
				}
			},
			wants: []string{"Setup cannot save your credentials safely.", "Your earlier settings are now in this file."},
			lacks: []string{kept, nothing},
		},
		"first save and the target cannot be read": {
			first: true,
			fault: func(t *testing.T, f *storage.FileStore, _ string) {
				f.Replace = func(_, to string) error {
					if err := os.Mkdir(to, 0o700); err != nil {
						t.Error(err)
					}
					return errors.New("injected")
				}
			},
			wants: []string{unchecked}, lacks: []string{nothing, "earlier settings"},
		},
		"restored although the move reports an error": {
			fault: func(t *testing.T, f *storage.FileStore, _ string) {
				first := true
				f.Replace = func(from, to string) error {
					if first {
						first = false
						damage(t, from, to)
						return nil
					}
					if err := platforms.MovePrivate(from, to); err != nil {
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
			w.wrapStore = func(f *storage.FileStore) storage.Store { tc.fault(t, f, f.Path()); return f }
			code, screen := w.run(script(append(steps, ask("(none = no agents): ", "none"), ask(savePrompt, "")), pathAnswer("n"))...)
			has(t, screen, tc.wants...)
			lacks(t, screen, tc.lacks...)
			if code != 1 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// projectSteps saves the settings and registers the found agents for the work folder.
func (w *world) projectSteps() []step {
	return []step{ask(listPrompt, ""), ask(savePrompt, "2"), ask("Choose [1]: ", "2"), ask("Project folder ["+w.work+"]: ", ""), ask(savePrompt, "")}
}

// program writes a file that a terminal can run.
func (w *world) program(path string) {
	w.t.Helper()
	w.write(path, "program")
	if err := os.Chmod(path, 0o755); err != nil {
		w.t.Fatal(err)
	}
}

// fullCommand runs this program by its path.
func (w *world) fullCommand() string {
	if onWindows {
		return `& "` + w.exe + `" setup`
	}
	return "~/.local/bin/" + filepath.Base(w.exe) + " setup"
}

// The first runnable file of the name in one folder decides what the name starts.
func TestFirstRunnableFileDecidesTheCommand(t *testing.T) {
	type fixture struct {
		program, sibling, extensions string
		mine                         bool // a terminal starts this program by its name
	}
	cases := map[string]fixture{
		"only a file named exe": {program: "atlassian-mcp.exe"},
		"the plain name":        {program: "atlassian-mcp", mine: true},
	}
	if onWindows {
		cases = map[string]fixture{
			"a com file comes first":   {program: "atlassian-mcp.exe", sibling: "atlassian-mcp.com"},
			"the exe file comes first": {program: "atlassian-mcp.exe", sibling: "atlassian-mcp.com", extensions: ".EXE;.COM", mine: true},
		}
	}
	for name, tc := range cases {
		prepare := func(t *testing.T) (*world, string) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			dir := filepath.Join(w.home, ".local", "bin")
			// Only the files of this case may be in the folder.
			if err := os.Remove(w.exe); err != nil {
				t.Fatal(err)
			}
			w.exe = filepath.Join(dir, tc.program)
			w.program(w.exe)
			if tc.sibling != "" {
				w.program(filepath.Join(dir, tc.sibling))
			}
			w.env["PATH"], w.env["PATHEXT"] = dir, tc.extensions
			w.userPath = dir // so Windows does not ask
			if tc.mine {
				return w, "atlassian-mcp setup"
			}
			return w, w.fullCommand()
		}

		t.Run(name+"/now", func(t *testing.T) {
			w, command := prepare(t)
			code, screen := w.run(keys(listPrompt, "\x03"))
			has(t, screen, "To start again, run: "+command+"\n")
			if code != 130 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})

		t.Run(name+"/later", func(t *testing.T) {
			w, command := prepare(t)
			w.found = []string{"codex"}
			code, screen := w.run(w.projectSteps()...)
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
			has(t, screen, "To change settings later, run: "+command+"\n")
			switch {
			case tc.mine:
				lacks(t, screen, "Warning: Another atlassian-mcp", "is not on your PATH")
			case onWindows:
				has(t, screen,
					"\nWarning: Another atlassian-mcp comes first on your PATH. Codex cannot start this one in this\nproject until this folder comes first on your PATH:\n  "+filepath.Dir(w.exe)+"\n",
					"  1. Put the folder above first on your PATH, then open a new terminal.\n")
			default:
				has(t, screen,
					"\nWarning: atlassian-mcp is not on your PATH. Codex cannot start it in this\nproject until you add this line to your shell profile (for example ~/.bashrc):\n  export PATH=\"$HOME/.local/bin:$PATH\"\n",
					"  1. Add the line above, then open a new terminal.\n")
			}
		})
	}
}

// A link to the folder, another spelling of it or an empty entry still starts this program.
func TestAliasesOfThisProgramCountAsItself(t *testing.T) {
	// Each case returns the PATH that leads to the alias.
	cases := map[string]struct {
		path func(t *testing.T, w *world) string
		mine bool
	}{
		"a link to the folder": {mine: true, path: func(t *testing.T, w *world) string {
			link := filepath.Join(w.home, "shortcut")
			linkDir(t, filepath.Dir(w.exe), link)
			return link
		}},
	}
	if onWindows {
		cases["quotes and another letter case"] = struct {
			path func(t *testing.T, w *world) string
			mine bool
		}{mine: true, path: func(_ *testing.T, w *world) string { return `"` + strings.ToUpper(filepath.Dir(w.exe)) + `"` }}
	} else {
		// An empty entry is the work folder.
		empty := string(os.PathListSeparator) + filepath.Join(os.TempDir(), "no-program-here")
		cases["an empty entry with a link to this program"] = struct {
			path func(t *testing.T, w *world) string
			mine bool
		}{mine: true, path: func(t *testing.T, w *world) string {
			linkDir(t, w.exe, filepath.Join(w.work, "atlassian-mcp"))
			return empty
		}}
		cases["an empty entry with another program"] = struct {
			path func(t *testing.T, w *world) string
			mine bool
		}{path: func(_ *testing.T, w *world) string {
			w.program(filepath.Join(w.work, "atlassian-mcp"))
			return empty + string(os.PathListSeparator) + filepath.Dir(w.exe)
		}}
	}
	for name, tc := range cases {
		prepare := func(t *testing.T) (*world, string) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			w.env["PATH"] = tc.path(t, w)
			if onWindows {
				w.userPath = w.env["PATH"]
			}
			if tc.mine {
				return w, "atlassian-mcp setup"
			}
			return w, w.fullCommand()
		}
		t.Run(name+"/now", func(t *testing.T) {
			w, command := prepare(t)
			code, screen := w.run(keys(listPrompt, "\x03"))
			has(t, screen, "To start again, run: "+command+"\n")
			if code != 130 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
		t.Run(name+"/later", func(t *testing.T) {
			w, command := prepare(t)
			w.found = []string{"codex"}
			// Windows asks to add the folder if the stored PATH names it only through a link.
			var answer []step
			if onWindows && name == "a link to the folder" {
				answer = []step{ask("[Y/n]: ", "n")}
			}
			code, screen := w.run(script(w.projectSteps(), answer)...)
			has(t, screen, "To change settings later, run: "+command+"\n")
			if tc.mine {
				lacks(t, screen, "Warning: Another atlassian-mcp", "is not on your PATH")
			}
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// Linux uses every PATH entry as written, also with spaces or tabs around it, and an empty entry
// is the work folder. Windows trims the entries and skips the empty ones.
func TestPathWhitespace(t *testing.T) {
	type fixture struct {
		folder string                            // of this program, if not the usual one
		rival  func(w *world, bin string) string // the folder of another program
		path   func(w *world, bin string) []string
		want   lookup
	}
	inWork := func(w *world, _ string) string { return w.work }
	var cases map[string]fixture
	if onWindows {
		cases = map[string]fixture{
			"spaces around the folder of this program": {want: findsThis, path: func(_ *world, bin string) []string { return []string{"  " + bin + "  "} }},
			"empty and blank entries":                  {want: findsThis, rival: inWork, path: func(_ *world, bin string) []string { return []string{"", "   ", bin} }},
		}
	} else {
		asItIs := func(_ *world, bin string) []string { return []string{bin} }
		cases = map[string]fixture{
			"another program in a folder with an ending space": {
				want:  findsOther,
				rival: func(_ *world, bin string) string { return bin + " " },
				path:  func(_ *world, bin string) []string { return []string{bin + " ", bin} },
			},
			"a missing folder with an ending space": {
				want: findsNothing,
				path: func(_ *world, bin string) []string { return []string{bin + " "} },
			},
			"this program in a folder with an ending space": {want: findsThis, folder: "bin ", path: asItIs},
			"this program in a folder with an ending tab":   {want: findsThis, folder: "bin\t", path: asItIs},
			"a relative folder with a leading space": {
				want:  findsOther,
				rival: func(w *world, _ string) string { return filepath.Join(w.work, " rel") },
				path:  func(_ *world, bin string) []string { return []string{" rel", bin} },
			},
			"a folder named by one space": {
				want:  findsOther,
				rival: func(w *world, _ string) string { return filepath.Join(w.work, " ") },
				path:  func(_ *world, bin string) []string { return []string{" ", bin} },
			},
			"a missing folder named by one space": {
				want: findsThis, rival: inWork,
				path: func(_ *world, bin string) []string { return []string{" ", bin} },
			},
			"an empty first entry": {
				want: findsOther, rival: inWork,
				path: func(_ *world, bin string) []string { return []string{"", bin} },
			},
			"an empty last entry after this program": {
				want: findsThis, rival: inWork,
				path: func(_ *world, bin string) []string { return []string{bin, ""} },
			},
			"an empty last entry after a missing folder": {
				want: findsOther, rival: inWork,
				path: func(w *world, _ string) []string { return []string{filepath.Join(w.home, "missing"), ""} },
			},
		}
	}
	for name, tc := range cases {
		prepare := func(t *testing.T) (*world, string) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			if tc.folder != "" {
				w.exe = filepath.Join(w.home, ".local", tc.folder, filepath.Base(w.exe))
				w.program(w.exe)
			}
			bin := filepath.Dir(w.exe)
			if tc.rival != nil {
				w.program(filepath.Join(tc.rival(w, bin), filepath.Base(w.exe)))
			}
			w.env["PATH"] = strings.Join(tc.path(w, bin), string(os.PathListSeparator))
			if onWindows {
				w.userPath = w.env["PATH"]
			}
			if tc.want == findsThis {
				return w, "atlassian-mcp setup"
			}
			return w, w.fullCommand()
		}
		t.Run(name+"/now", func(t *testing.T) {
			w, command := prepare(t)
			code, screen := w.run(keys(listPrompt, "\x03"))
			has(t, screen, "To start again, run: "+command+"\n")
			if code != 130 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
		t.Run(name+"/later", func(t *testing.T) {
			w, command := prepare(t)
			w.found = []string{"codex"}
			code, screen := w.run(w.projectSteps()...)
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
			has(t, screen, "To change settings later, run: "+command+"\n")
			switch tc.want {
			case findsThis:
				lacks(t, screen, "Warning: Another atlassian-mcp", "is not on your PATH")
			case findsOther:
				has(t, screen, "\nWarning: Another atlassian-mcp comes first on your PATH. Codex cannot start this one in this\nproject until ")
			default:
				has(t, screen, "\nWarning: atlassian-mcp is not on your PATH. Codex cannot start it in this\nproject until ")
			}
		})
	}
}

// The notice for a project names the agents that were registered, in the order of setup.
func TestProjectNoticeNamesTheRegisteredAgents(t *testing.T) {
	for name, tc := range map[string]struct {
		found []string
		fail  string // the file of this name cannot be written
		none  bool   // the user chooses no agents
		names string // empty: no notice
		ready string
		code  int
	}{
		"one agent":  {found: []string{"codex"}, names: "Codex"},
		"two agents": {found: []string{"claude", "codex"}, names: "Claude Code and Codex"},
		"all agents": {found: []string{"claude", "codex", "cursor", "kiro", "omp"}, names: "Claude Code, Codex, Cursor, Kiro and OMP"},
		"one of two fails": {found: []string{"codex", "cursor"}, fail: "mcp.json", names: "Codex",
			ready: "Codex is ready after you close and reopen it.\n", code: 1},
		"every agent fails": {found: []string{"cursor"}, fail: "mcp.json", code: 1},
		"no agents":         {found: []string{"codex"}, none: true},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			w.found = tc.found
			dir := filepath.Dir(w.exe)
			notice := "\nSetup cannot check the PATH that " + tc.names + " will get. If " + tc.names + " cannot start\natlassian-mcp in this project, add this line to your shell profile\n(for example ~/.bashrc), then open a new terminal:\n  export PATH=\"$HOME/.local/bin:$PATH\"\n"
			if onWindows {
				w.userPath, w.machineErr = dir, errors.New("injected")
				notice = "\nSetup cannot check the PATH of new terminals. " + tc.names + " can start atlassian-mcp in\nthis project only if this folder is on your PATH:\n  " + dir + "\n"
			} else {
				w.env["PATH"] = dir
			}
			w.replace = func(from, to string) error {
				if filepath.Base(to) == tc.fail {
					return errors.New("injected")
				}
				return os.Rename(from, to)
			}
			steps := w.projectSteps()
			if tc.none {
				steps = []step{steps[0], ask(savePrompt, "1"), ask("Agents to set up", "none"), steps[1], steps[2], steps[3], steps[4]}
			}
			code, screen := w.run(steps...)
			switch {
			case tc.names == "":
				lacks(t, screen, "Setup cannot check the PATH", "Warning: atlassian-mcp", "shell profile")
			case tc.code != 0:
				has(t, screen, notice+"\nSetup is not complete. Your settings are saved.\n  1. Check that you can change this file: ", tc.ready)
				lacks(t, screen, "After step 1")
			default:
				has(t, screen, notice+"\nDone. Next:\n  1. Close and reopen "+tc.names+".\n")
			}
			if code != tc.code {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// Every save error says what is left on the disk. A file that setup could not delete may hold the
// new credentials, also when the earlier settings file is as before.
func TestHeldFileAfterAFailedSave(t *testing.T) {
	// holdAll keeps every file beside the settings from being deleted.
	holdAll := func(t *testing.T, w *world) {
		for _, name := range w.residue() {
			holdFile(t, filepath.Join(filepath.Dir(w.settings()), name))
		}
	}
	for name, tc := range map[string]struct {
		fault func(t *testing.T, w *world, f *storage.FileStore)
		want  func(w *world) string
		kept  bool // the screen says that the earlier settings were not changed
	}{
		"settings changed": {
			fault: func(t *testing.T, w *world, f *storage.FileStore) {
				// The first file has the new settings, the second the copy of the earlier ones. A file
				// can be held only after setup closed it.
				first := ""
				f.Sync = func(file *os.File) error {
					if first == "" {
						first = file.Name()
						return file.Sync()
					}
					if err := os.WriteFile(w.settings(), []byte(strings.Replace(w.read(w.settings()), `"lee"`, `"kim"`, 1)), 0o600); err != nil {
						t.Error(err)
					}
					holdFile(t, first)
					return file.Sync()
				}
			},
			want: func(w *world) string {
				return "Your settings file changed while setup was running:\n  " + w.settings() + "\nSetup did not overwrite it. Run setup again.\n"
			},
		},
		"replace fails": {
			fault: func(t *testing.T, w *world, f *storage.FileStore) {
				f.Replace = func(string, string) error { holdAll(t, w); return errors.New("injected") }
			},
			want: func(w *world) string {
				return "Setup cannot save your settings in this folder:\n  " + filepath.Dir(w.settings()) + "\n"
			},
			kept: true,
		},
		"the copy of the earlier settings is not private": {
			fault: func(t *testing.T, _ *world, f *storage.FileStore) {
				inspect, first := f.Inspect, ""
				f.Inspect = func(path string, dir bool) error {
					switch {
					case !strings.HasSuffix(path, ".tmp"):
						return inspect(path, dir)
					case first == "":
						first = path
						return inspect(path, dir)
					}
					holdFile(t, first)
					return &storage.UnsafeError{Path: path, Reason: storage.OpenToOthers}
				}
			},
			want: func(*world) string {
				return "Setup cannot save your credentials safely. Other users may be able to read:\n"
			},
			kept: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			before := w.read(w.settings())
			w.wrapStore = func(f *storage.FileStore) storage.Store { tc.fault(t, w, f); return f }
			code, screen := w.run(script([]step{ask(listPrompt, ""), ask("(none = no agents): ", "none"), ask(savePrompt, "")}, pathAnswer("n"))...)
			has(t, screen, tc.want(w))
			held := w.residue()
			if len(held) == 0 {
				t.Fatalf("no file was left\n%s", screen)
			}
			for _, file := range held {
				has(t, screen, "Setup could not delete this file. Delete it, because it contains credentials:\n  "+
					filepath.Join(filepath.Dir(w.settings()), file)+"\n")
			}
			lacks(t, screen, "No new credentials were saved.", "registered", "Saved ")
			if tc.kept {
				has(t, screen, "Your earlier settings were not changed.\n")
				if w.read(w.settings()) != before {
					t.Error("the earlier settings changed")
				}
			} else if !strings.Contains(w.read(w.settings()), `"kim"`) {
				t.Error("the other change was overwritten")
			}
			if code != 1 {
				t.Fatalf("exit %d\n%s", code, screen)
			}
		})
	}
}

// Echoes in other spellings are refused too, also a part of a longer name. A short password has no
// lower limit.
func TestOtherSpellingsOfAnEchoAreRefused(t *testing.T) {
	const padded = "password-sentinel-x" // its Basic value ends with "="
	pair := []byte("lee:" + padded)
	basic, unpadded := base64.StdEncoding.EncodeToString(pair), base64.RawStdEncoding.EncodeToString(pair)
	if !strings.HasSuffix(basic, "=") || unpadded != strings.TrimRight(basic, "=") {
		t.Fatalf("%q and %q do not differ only by padding", basic, unpadded)
	}
	for name, tc := range map[string]struct{ password, echo string }{
		"inside a longer name in other case": {password, "x-" + strings.ToUpper(password) + "-y"},
		"Basic value with padding":           {padded, basic},
		"Basic value without its padding":    {padded, unpadded},
		"short password":                     {"q7", "aQ7a"},
		"token percent encoded":              {"", "jira%2Dtoken%2Dsentinel"},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			echoName(srv, "Jira", tc.echo)
			auth := `"apiVersion":"10.7","token":"` + jiraToken + `"`
			if tc.password != "" {
				srv.accept = append(srv.accept, tc.password)
				auth = `"apiVersion":"legacy","username":"lee","password":"` + tc.password + `"`
			}
			w.saveSettings(`{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `",` + auth + `}}`)
			// Try again once, then continue without checking.
			code, screen := w.run(script([]step{ask(listPrompt, ""), ask("Choose [1]: ", "1"), ask("Choose [1]: ", "2"),
				ask("(none = no agents): ", "none"), ask(savePrompt, "")}, pathAnswer("n"))...)
			if got := strings.Count(screen, "Jira gave an unexpected answer (200)."); got != 2 {
				t.Errorf("%d unexpected answers, want 2", got)
			}
			has(t, screen, "Not checked: Jira. It may not work until you can reach it.\n")
			lacks(t, screen, "Signed in as", tc.echo)
			if saved := w.saved().Jira; code != 0 || tc.password != "" && (saved.Username != "lee" || saved.Password != tc.password) {
				t.Fatalf("exit %d, user %q\n%s", code, saved.Username, screen)
			}
		})
	}
}

// The name of an earlier sign-in is not used again after the server echoes the new token.
func TestEchoAfterAValidSignInDropsTheEarlierName(t *testing.T) {
	const next = "next-token-sentinel"
	w, srv := newWorld(t), newFakeServer(t, false)
	srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+next {
			return false
		}
		io.WriteString(rw, `{"name":"`+next+`"}`)
		return true
	}
	w.saveSettings(`{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7","token":"` + jiraToken + `"}}`)
	code, screen := w.run(script([]step{
		ask(listPrompt, ""), ask("(none = no agents): ", "none"),
		ask(savePrompt, "3"),
		ask(listPrompt, "5"), ask("do not use Bitbucket): ", srv.URL), ask("project key: ", "APP"),
		ask(listPrompt, ""), ask("Token: ", bbToken),
		ask(savePrompt, "4"), ask(listPrompt, "3"), ask(listPrompt, ""),
		ask("New Jira token", next),
		ask("Choose [1]: ", "2"), ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	has(t, screen[strings.LastIndex(screen, "Step 3 of 3"):], "Bitbucket user       not set\n")
	lacks(t, screen, next)
	if saved := w.saved(); code != 0 || saved.Jira.Token != next || saved.Bitbucket.UserSlug != "" {
		t.Fatalf("exit %d, Bitbucket user %q\n%s", code, saved.Bitbucket.UserSlug, screen)
	}
}

// The name of an earlier sign-in is not used again after the server echoes the same token in a
// later check.
func TestEchoInALaterCheckDropsTheEarlierName(t *testing.T) {
	w, srv := newWorld(t), newFakeServer(t, false)
	w.saveSettings(`{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `","apiVersion":"10.7","token":"` + jiraToken + `"}}`)
	echoFromNowOn := func() {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		echoName(srv, "Jira", jiraToken)
	}
	code, screen := w.run(script([]step{
		ask(listPrompt, ""), ask("(none = no agents): ", "none"),
		ask(savePrompt, "3"), // connection settings
		ask(listPrompt, "5"), ask("do not use Bitbucket): ", srv.URL), ask("project key: ", "APP"),
		ask(listPrompt, ""), ask("Token: ", bbToken),
		ask(savePrompt, "4"), // connection settings
		see("TLS verification       off", echoFromNowOn),
		ask(listPrompt, "7"), // TLS verification on: every credential is checked again
		see("TLS verification       on", func() {}),
		ask(listPrompt, ""),
		ask("Choose [1]: ", "2"), // continue without checking
		ask(savePrompt, ""),
	}, pathAnswer("n"))...)
	first, last := screen[:strings.LastIndex(screen, "Step 2 of 3")], screen[strings.LastIndex(screen, "Step 2 of 3"):]
	has(t, first, "Checking ... Signed in as lee.\n", "Bitbucket user       lee (from Jira, not checked)\n")
	has(t, last, "Checking ... Jira gave an unexpected answer (200).", "Bitbucket user       not set\n")
	lacks(t, last, "Signed in as")
	if saved := w.saved(); code != 0 || !*saved.TLSVerify || saved.Jira.Token != jiraToken || saved.Bitbucket.UserSlug != "" {
		t.Fatalf("exit %d, Bitbucket user %q\n%s", code, saved.Bitbucket.UserSlug, screen)
	}
}

// A blocked redirect shows the parts of the other address that are safe and "?" for the others. The
// typed host, http and https are always shown.
func TestBlockedRedirectHidesOnlyWhatEchoesTheCredential(t *testing.T) {
	// The Basic value of this password has a slash, which ends the host of an address early.
	const slashed = "ab??????"
	basic := base64.StdEncoding.EncodeToString([]byte("lee:" + slashed))
	if !strings.Contains(basic, "/") {
		t.Fatalf("%q has no slash", basic)
	}
	for name, tc := range map[string]struct {
		password string // empty: the Jira token
		location string
		shown    string
	}{
		"token as the scheme":                 {location: jiraToken + "://other.example/", shown: "?://other.example"},
		"host that is a part of the password": {password: password, location: "https://sentinel/", shown: "https://?"},
		"Basic value cut at a slash":          {password: slashed, location: "http://" + basic + "/", shown: "http://?"},
		"password as the port":                {password: "8443", location: "https://other.example:8443/", shown: "https://other.example:?"},
		"password inside the port":            {password: "844", location: "https://other.example:8443/", shown: "https://other.example:?"},
		"zero and digits of the port":         {password: "084", location: "https://other.example:8443/", shown: "https://other.example:8443"},
		"password http":                       {password: "http", location: "http://other.example/", shown: "http://other.example"},
		"password https":                      {password: "https", location: "https://other.example/", shown: "https://other.example"},
		"typed host inside the password":      {password: "x-127.0.0.1-x", location: "https://127.0.0.1:9/", shown: "https://127.0.0.1:9"},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			srv.override = func(rw http.ResponseWriter, r *http.Request) bool {
				rw.Header().Set("Location", tc.location)
				rw.WriteHeader(http.StatusFound)
				return true
			}
			auth := `"apiVersion":"10.7","token":"` + jiraToken + `"`
			if tc.password != "" {
				auth = `"apiVersion":"legacy","username":"lee","password":"` + tc.password + `"`
			}
			w.saveSettings(`{"version":1,"tlsVerify":false,"jira":{"url":"` + srv.URL + `",` + auth + `}}`)
			code, screen := w.run(ask(listPrompt, ""), keys("do not use Jira)", "\x03"))
			has(t, screen, "    to    "+tc.shown+"\n")
			if code != 130 || len(srv.seen()) != 1 {
				t.Fatalf("exit %d, requests %d\n%s", code, len(srv.seen()), screen)
			}
		})
	}
}

// Finding the program in this terminal does not prove that agents of a project can start it.
func TestProjectProgramFoundInThisTerminal(t *testing.T) {
	prepare := func(t *testing.T) (*world, string) {
		w, srv := newWorld(t), newFakeServer(t, false)
		w.saveSettings(savedDoc(srv.URL))
		w.found = []string{"codex"}
		w.program(w.exe)
		dir := filepath.Dir(w.exe)
		w.env["PATH"] = dir
		return w, dir
	}

	t.Run("new terminals are not proven", func(t *testing.T) {
		w, dir := prepare(t)
		code, screen := w.run(script(w.projectSteps(), pathAnswer("n"))...)
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, screen)
		}
		if onWindows {
			has(t, screen, "PATH was not changed.\n",
				"\nWarning: atlassian-mcp is not on your PATH. Codex cannot start it in this\nproject until you add this folder to your user PATH:\n  "+dir+"\n",
				"  1. Add the folder above, then open a new terminal.\n",
				"To change settings later, run: "+w.fullCommand()+"\n")
			return
		}
		has(t, screen,
			"Setup cannot check the PATH that Codex will get. If Codex cannot start\natlassian-mcp in this project, add this line to your shell profile\n(for example ~/.bashrc), then open a new terminal:\n  export PATH=\"$HOME/.local/bin:$PATH\"\n",
			"To change settings later, run: atlassian-mcp setup\n")
		lacks(t, screen, "is not on your PATH", "Add the line above")
	})

	// Windows: the stored PATH has the folder. Linux: the settings are for all projects.
	t.Run("nothing to add", func(t *testing.T) {
		w, dir := prepare(t)
		steps := []step{ask(listPrompt, ""), ask(savePrompt, "")}
		if onWindows {
			w.userPath = dir
			steps = w.projectSteps()
		}
		code, screen := w.run(steps...)
		has(t, screen, "To change settings later, run: atlassian-mcp setup\n")
		lacks(t, screen, "Warning: atlassian-mcp", "Setup cannot check the PATH", "shell profile")
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, screen)
		}
	})
}
