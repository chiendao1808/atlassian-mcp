package setup

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/registration"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The console tests run in a child with its own hidden console. The child types into that console
// only, and its user environment, PATH and agent commands are fakes.

var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procWriteConsoleInput     = kernel32.NewProc("WriteConsoleInputW")
	procReadConsoleOutput     = kernel32.NewProc("ReadConsoleOutputCharacterW")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	procSetConsoleCtrlHandler = kernel32.NewProc("SetConsoleCtrlHandler")
)

type consoleReport struct {
	Code           int
	Screen, Stderr string
	ModeBefore     uint32
	ModeAsking     uint32
	ModeAfter      uint32
	Problem        string
}

type keyRecord struct {
	eventType   uint16
	_           uint16
	keyDown     int32
	repeatCount uint16
	virtualKey  uint16
	scanCode    uint16
	char        uint16
	controlKeys uint32
}

func typeConsole(in windows.Handle, text string) error {
	var records []keyRecord
	for _, u := range utf16.Encode([]rune(text)) {
		for _, down := range []int32{1, 0} {
			records = append(records, keyRecord{eventType: 1, keyDown: down, repeatCount: 1, char: u})
		}
	}
	var written uint32
	ok, _, err := procWriteConsoleInput.Call(uintptr(in), uintptr(unsafe.Pointer(&records[0])), uintptr(len(records)), uintptr(unsafe.Pointer(&written)))
	if ok == 0 {
		return err
	}
	return nil
}

// consoleText is the screen buffer up to the cursor, rows joined, so wrapped text stays whole.
func consoleText(out windows.Handle) string {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(out, &info) != nil {
		return ""
	}
	var text strings.Builder
	row := make([]uint16, info.Size.X)
	for y := int16(0); y <= info.CursorPosition.Y; y++ {
		var n uint32
		procReadConsoleOutput.Call(uintptr(out), uintptr(unsafe.Pointer(&row[0])), uintptr(len(row)), uintptr(uint32(y)<<16), uintptr(unsafe.Pointer(&n)))
		line := string(utf16.Decode(row[:n]))
		if trimmed := strings.TrimRight(line, " "); len(trimmed) < int(info.Size.X)-1 {
			// A short row ended with a new line. Keep one space of a prompt that ends with it.
			line = trimmed + " \n"
		}
		text.WriteString(line)
	}
	return text.String()
}

type consoleStep struct {
	Prompt, Type string
	CtrlC        bool
	Delay        bool // type while the check runs
}

type childPlan struct {
	Home  string
	Steps []consoleStep
}

func childMain(mode string) int {
	var plan childPlan
	if json.Unmarshal([]byte(os.Getenv("SETUP_TEST_PLAN")), &plan) != nil {
		return 2
	}
	report := consoleReport{Code: -1}
	finish := func() int {
		data, _ := json.Marshal(report)
		os.Stdout.Write(data)
		return 0
	}
	sys := &system{
		home: plan.Home, workDir: plan.Home, executable: filepath.Join(plan.Home, ".local", "bin", "atlassian-mcp.exe"),
		getenv:         func(string) string { return "" },
		userEnv:        func(string) string { return "" },
		userPath:       func() (string, error) { return "", nil },
		appendUserPath: func(string) error { return nil },
		openConsole:    openConsole,
		store:          newFileStore(plan.Home),
		agents: &registration.System{
			Home:     plan.Home,
			LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
			Claude:   func(context.Context, ...string) (string, error) { return "", exec.ErrNotFound },
			Replace:  replaceFile,
		},
	}
	var stderr strings.Builder
	if mode == "detached" {
		report.Code = sys.run(context.Background(), &stderr)
		report.Stderr = stderr.String()
		return finish()
	}

	var processes [4]uint32
	if n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&processes[0])), 4); n != 1 {
		report.Problem = "the console is shared; refusing to type into it"
		return finish()
	}
	procSetConsoleCtrlHandler.Call(0, 0) // a parent may have switched Ctrl+C off
	in, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		report.Problem = err.Error()
		return finish()
	}
	out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		report.Problem = err.Error()
		return finish()
	}
	inHandle, outHandle := windows.Handle(in.Fd()), windows.Handle(out.Fd())
	windows.GetConsoleMode(inHandle, &report.ModeBefore)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	done := make(chan int)
	go func() { done <- sys.run(ctx, &stderr) }()

	at := 0
	for _, step := range plan.Steps {
		for {
			screen := consoleText(outHandle)
			if i := strings.Index(screen[min(at, len(screen)):], step.Prompt); i >= 0 {
				at += i + len(step.Prompt)
				break
			}
			select {
			case report.Code = <-done:
				report.Problem, report.Screen = "exited before "+step.Prompt, consoleText(outHandle)
				return finish()
			case <-ctx.Done():
				report.Problem, report.Screen = "no prompt "+step.Prompt, consoleText(outHandle)
				return finish()
			case <-time.After(10 * time.Millisecond):
			}
		}
		if report.ModeAsking == 0 {
			windows.GetConsoleMode(inHandle, &report.ModeAsking)
		}
		if step.CtrlC {
			windows.GenerateConsoleCtrlEvent(windows.CTRL_C_EVENT, 0)
			continue
		}
		if err := typeConsole(inHandle, step.Type); err != nil {
			report.Problem = err.Error()
			return finish()
		}
	}
	report.Code = <-done
	windows.GetConsoleMode(inHandle, &report.ModeAfter)
	report.Screen, report.Stderr = consoleText(outHandle), stderr.String()
	return finish()
}

func runChild(t *testing.T, mode string, flags uint32, plan childPlan) consoleReport {
	t.Helper()
	data, _ := json.Marshal(plan)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0])
	cmd.Dir = plan.Home
	temp := t.TempDir()
	cmd.Env = []string{
		"SETUP_TEST_CHILD=" + mode, "SETUP_TEST_PLAN=" + string(data),
		"SystemRoot=" + os.Getenv("SystemRoot"), "TEMP=" + temp, "TMP=" + temp,
		"USERPROFILE=" + plan.Home, "HOME=" + plan.Home,
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
	out, err := cmd.Output()
	var report consoleReport
	if err != nil || json.Unmarshal(out, &report) != nil {
		t.Fatalf("child failed: %v: %s", err, out)
	}
	if report.Problem != "" {
		t.Fatalf("%s\n%s", report.Problem, report.Screen)
	}
	return report
}

// VP-004 in a real Windows console: modes, stars, Unicode, wrapped Backspace, the raw Ctrl+V
// character, pasted lines and the saved token.
func TestWindowsConsoleSignInAndSave(t *testing.T) {
	home, srv := t.TempDir(), newFakeServer(t, false)
	secret := "con-ü€漢𝄞-" + strings.Repeat("z", 180)
	srv.accept = []string{secret}
	report := runChild(t, "console", windows.CREATE_NEW_CONSOLE, childPlan{Home: home, Steps: []consoleStep{
		{Prompt: templateAsk, Type: "\r"},
		{Prompt: "Jira URL: ", Type: srv.URL + "\r"},
		{Prompt: "[10.7]: ", Type: "\r"},
		{Prompt: "Confluence URL: ", Type: "\r"},
		{Prompt: "Bitbucket URL: ", Type: "\r"},
		{Prompt: listPrompt, Type: "\r"},
		{Prompt: "Token: ", Type: "q\b\x16" + secret + strings.Repeat("y", 40) + strings.Repeat("\b", 40) + "\r\nnone\r\n\r\n"},
		{Prompt: "(none = no agents): ", Type: "none\r"},
		{Prompt: savePrompt, Type: "\r"},
		{Prompt: "[Y/n]: ", Type: "n\r"},
	}})
	if report.Code != 0 {
		t.Fatalf("exit %d\n%s", report.Code, report.Screen)
	}
	has(t, report.Screen, "Ctrl+V does not work here. Right-click to paste.", "Signed in as lee.", "PATH was not changed.")
	lacks(t, report.Screen, "zzzz", "漢", "yyyy")
	if report.ModeAsking&(windows.ENABLE_ECHO_INPUT|windows.ENABLE_LINE_INPUT) != 0 || report.ModeAfter != report.ModeBefore {
		t.Fatalf("console modes before %#x, asking %#x, after %#x", report.ModeBefore, report.ModeAsking, report.ModeAfter)
	}
	file, err := os.ReadFile(filepath.Join(home, ".atlassian-mcp", "credentials.json"))
	if err != nil || !strings.Contains(string(file), `"token": "`+secret+`"`) {
		t.Fatalf("stored token differs: %v", err)
	}
	requirePrivate(t, filepath.Join(home, ".atlassian-mcp"))
	requirePrivate(t, filepath.Join(home, ".atlassian-mcp", "credentials.json"))
}

// Rule 20 in a real console: the Ctrl+C signal, the Ctrl+C character and Ctrl+D.
func TestWindowsConsoleCancel(t *testing.T) {
	for name, step := range map[string]consoleStep{
		"ctrl+c signal":    {Prompt: templateAsk, CtrlC: true},
		"ctrl+c character": {Prompt: templateAsk, Type: "\x03"},
		"ctrl+d":           {Prompt: templateAsk, Type: "\x04"},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			report := runChild(t, "console", windows.CREATE_NEW_CONSOLE, childPlan{Home: home, Steps: []consoleStep{step}})
			has(t, report.Screen, "Setup stopped. No settings were saved.")
			if report.Code != 130 || report.ModeAfter != report.ModeBefore {
				t.Fatalf("exit %d, modes %#x -> %#x", report.Code, report.ModeBefore, report.ModeAfter)
			}
		})
	}
}

// S18: a detached process has no console.
func TestWindowsWithoutConsole(t *testing.T) {
	report := runChild(t, "detached", windows.DETACHED_PROCESS, childPlan{Home: t.TempDir()})
	if report.Code != 1 || !strings.HasPrefix(report.Stderr, "Setup needs an interactive terminal. No settings were saved.\n") {
		t.Fatalf("exit %d, stderr %q", report.Code, report.Stderr)
	}
}

// requirePrivate checks the access list itself: protected, this user as owner and only entry.
func requirePrivate(t *testing.T, path string) {
	t.Helper()
	user, err := currentUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, _ := sd.Owner()
	control, _, _ := sd.Control()
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil || !owner.Equals(user) || control&windows.SE_DACL_PROTECTED == 0 || dacl.AceCount != 1 {
		t.Fatalf("%s is not private: %s", path, sd.String())
	}
}

// VP-005 on NTFS: inherited rules, a junction and a leftover that cannot be deleted.
func TestWindowsUnsafeStorage(t *testing.T) {
	unsafeRun := func(t *testing.T, w *world, wants ...string) {
		t.Helper()
		code, screen := w.run()
		has(t, screen, append(wants, "Setup cannot save your credentials safely. Other users may be able to read:\n")...)
		lacks(t, screen, "Step 1", "chmod")
		if code != 1 {
			t.Fatalf("exit %d", code)
		}
	}
	t.Run("inherited folder", func(t *testing.T) {
		w := newWorld(t)
		dir := filepath.Dir(w.settings())
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		unsafeRun(t, w, "  "+dir+"\n", "Rename or delete this folder, then run setup again.\n")
	})
	t.Run("junction", func(t *testing.T) {
		w := newWorld(t)
		dir, target := filepath.Dir(w.settings()), t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "cmd.exe", "/c", "mklink", "/J", dir, target).CombinedOutput(); err != nil {
			t.Fatalf("junction: %v %s", err, out)
		}
		t.Cleanup(func() { os.Remove(dir) })
		unsafeRun(t, w, "This is not a normal folder, for example a link.\n")
		if entries, _ := os.ReadDir(target); len(entries) != 0 {
			t.Fatal("wrote through the junction")
		}
	})
	t.Run("leftover private file", func(t *testing.T) {
		w, srv := newWorld(t), newFakeServer(t, false)
		w.saveSettings(savedDoc(srv.URL))
		before := w.read(w.settings())
		var held *os.File
		defer func() {
			if held != nil {
				held.Close()
			}
		}()
		w.wrapStore = func(f *fileStore) store {
			// An open handle without delete sharing keeps the new file from being removed.
			f.replace = func(from, _ string) error {
				held, _ = os.Open(from)
				return errors.New("injected")
			}
			return f
		}
		code, screen := w.run(ask(listPrompt, ""), ask("(none = no agents): ", "none"), ask(savePrompt, ""), ask("[Y/n]: ", "n"))
		if held == nil {
			t.Fatalf("no file was held\n%s", screen)
		}
		has(t, screen, "No new credentials were saved.\n", "Your earlier settings were not changed.\n",
			"Setup could not delete this file. Delete it, because it contains credentials:\n  "+held.Name()+"\n")
		if code != 1 || w.read(w.settings()) != before {
			t.Fatalf("exit %d, settings changed=%t", code, w.read(w.settings()) != before)
		}
	})
}

// linkDir makes link a junction to target, which needs no privilege.
func linkDir(t *testing.T, target, link string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "cmd.exe", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("junction: %v %s", err, out)
	}
	t.Cleanup(func() { os.Remove(link) })
}

// holdFile keeps the file from being deleted until the test ends: the handle shares no deletion.
func holdFile(t *testing.T, path string) {
	t.Helper()
	held, err := os.Open(path)
	if err != nil {
		t.Error(err)
		return
	}
	t.Cleanup(func() { held.Close() })
}

// REQ-033: the PATH write leaves out a folder that is there already, in any spelling.
func TestAddToPath(t *testing.T) {
	const dir = `C:\Users\lee\.local\bin`
	t.Setenv("SETUP_TEST_HOME", `C:\Users\lee`)
	for name, tc := range map[string]struct {
		value string
		kind  uint32
		want  string // empty: unchanged
	}{
		"other letter case":   {value: `C:\x;c:\users\LEE\.Local\Bin`, kind: registry.SZ},
		"slash at the end":    {value: dir + `\;C:\x`, kind: registry.SZ},
		"through a variable":  {value: `%SETUP_TEST_HOME%\.local\bin`, kind: registry.EXPAND_SZ},
		"missing":             {value: `%SETUP_TEST_HOME%\bin`, kind: registry.EXPAND_SZ, want: `%SETUP_TEST_HOME%\bin;` + dir},
		"after a semicolon":   {value: `C:\x;`, kind: registry.SZ, want: `C:\x;` + dir},
		"empty":               {value: "", kind: registry.EXPAND_SZ, want: dir},
		"variable kept as is": {value: `%SETUP_TEST_HOME%\.local\bin`, kind: registry.SZ, want: `%SETUP_TEST_HOME%\.local\bin;` + dir},
	} {
		t.Run(name, func(t *testing.T) {
			want := cmp.Or(tc.want, tc.value)
			got, changed := addToPath(tc.value, tc.kind, dir)
			if got != want || changed != (tc.want != "") {
				t.Fatalf("addToPath(%q) = %q, %t", tc.value, got, changed)
			}
		})
	}
}

// REQ-033: a folder with a semicolon cannot be one entry of the PATH, so setup does not add it.
func TestSemicolonInTheProgramFolder(t *testing.T) {
	for _, scope := range []string{"user", "project"} {
		t.Run(scope, func(t *testing.T) {
			w, srv := newWorld(t), newFakeServer(t, false)
			w.saveSettings(savedDoc(srv.URL))
			w.found = []string{"codex"}
			w.exe = filepath.Join(w.home, "a;b", "atlassian-mcp.exe")
			dir := filepath.Dir(w.exe)
			steps := []step{ask(listPrompt, "")}
			if scope == "project" {
				steps = append(steps, ask(savePrompt, "2"), ask("Choose [1]: ", "2"), ask("Project folder ["+w.work+"]: ", ""))
			}
			code, screen := w.run(append(steps, ask(savePrompt, ""))...)
			has(t, screen, "Setup cannot add this folder to your user PATH, because its path contains a semicolon: "+dir+"\n",
				`run: & "`+w.exe+`" setup`+"\n")
			if scope == "project" {
				has(t, screen, "project until you move this folder to a path without a semicolon:\n  "+dir+"\n",
					"  1. Move the folder above, then run setup again.\n")
			}
			lacks(t, screen, "[Y/n]", "PATH    updated")
			if code != 0 || len(w.appended) != 0 {
				t.Fatalf("exit %d, appends %v", code, w.appended)
			}
		})
	}
}

// denyRead opens the file without sharing, as another program may do, until release or the end of
// the test.
func denyRead(t *testing.T, path string) (release func()) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	release = sync.OnceFunc(func() { windows.CloseHandle(handle) })
	t.Cleanup(release)
	return release
}
