package setup

import (
	"errors"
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
