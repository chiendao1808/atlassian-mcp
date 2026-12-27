package setup

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/platforms"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
	"golang.org/x/sys/unix"
)

// childMain runs the real command on the real console of a private pseudo terminal. Its home is
// the private folder that the parent passes, and Linux has no stored user environment.
func childMain(string) int { return Run(context.Background(), os.Stderr) }

type terminalChild struct {
	t      *testing.T
	master *os.File
	slave  *os.File
	cmd    *exec.Cmd
	mu     sync.Mutex
	output strings.Builder
	at     int
	stderr strings.Builder
	exited chan struct{}
}

func openPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("no pseudo terminal: %v", err)
	}
	master = os.NewFile(uintptr(fd), "ptmx")
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err = os.OpenFile("/dev/pts/"+strconv.Itoa(number), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { slave.Close(); master.Close() })
	return master, slave
}

// startChild gives the command a controlling terminal while standard input is a closed pipe, as
// under "curl ... | bash".
func startChild(t *testing.T, home string, controlling bool) *terminalChild {
	t.Helper()
	c := &terminalChild{t: t, exited: make(chan struct{})}
	c.master, c.slave = openPTY(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	c.cmd = exec.CommandContext(ctx, os.Args[0])
	c.cmd.Env = []string{"SETUP_TEST_CHILD=run", "HOME=" + home, "PATH=" + filepath.Join(home, "no-tools")}
	c.cmd.Dir = home
	c.cmd.Stdin = strings.NewReader("")
	c.cmd.Stdout, c.cmd.Stderr = &c.stderr, &c.stderr
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if controlling {
		c.cmd.ExtraFiles = []*os.File{c.slave}
		c.cmd.SysProcAttr.Setctty, c.cmd.SysProcAttr.Ctty = true, 3
	}
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, err := c.master.Read(buffer)
			c.mu.Lock()
			c.output.Write(buffer[:n])
			c.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	go func() { c.cmd.Wait(); close(c.exited) }()
	return c
}

func (c *terminalChild) screen() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.ReplaceAll(c.output.String(), "\r\n", "\n")
}

func (c *terminalChild) await(prompt string) {
	c.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		screen := c.screen()
		if i := strings.Index(screen[c.at:], prompt); i >= 0 {
			c.at += i + len(prompt)
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("no %q on the terminal:\n%s\n%s", prompt, screen, c.stderr.String())
		}
	}
}

func (c *terminalChild) type_(prompt, text string) {
	c.t.Helper()
	c.await(prompt)
	if _, err := io.WriteString(c.master, text); err != nil {
		c.t.Fatal(err)
	}
}

func (c *terminalChild) exit() int {
	c.t.Helper()
	select {
	case <-c.exited:
		return c.cmd.ProcessState.ExitCode()
	case <-time.After(15 * time.Second):
		c.t.Fatalf("setup did not exit:\n%s", c.screen())
		return -1
	}
}

func (c *terminalChild) modes() unix.Termios {
	c.t.Helper()
	mode, err := unix.IoctlGetTermios(int(c.slave.Fd()), unix.TCGETS)
	if err != nil {
		c.t.Fatal(err)
	}
	return *mode
}

// VP-004 on a real Linux terminal: echo off while asking, stars, paste, and the saved modes.
func TestLinuxTerminalSignInAndSave(t *testing.T) {
	home, srv := t.TempDir(), newFakeServer(t, false)
	secret := "pty-ü€漢𝄞-" + strings.Repeat("z", 120)
	srv.accept = []string{secret}
	c := startChild(t, home, true)
	before := c.modes()
	c.type_(templateAsk, "\r")
	if m := c.modes(); m.Lflag&(unix.ECHO|unix.ICANON) != 0 || m.Lflag&unix.ISIG == 0 {
		t.Fatalf("modes while asking: %#x", m.Lflag)
	}
	c.type_("Jira URL: ", srv.URL+"\r")
	c.type_("[10.7]: ", "\r")
	c.type_("Confluence URL: ", "\r")
	c.type_("Bitbucket URL: ", "\r")
	c.type_(listPrompt, "\r")
	// A wrong character, the raw Ctrl+V character, an arrow key and pasted extra lines.
	c.type_("Token: ", "q\x7f\x16\x1b[D"+secret+"\nnone\n\n")
	c.type_("(none = no agents): ", "none\r")
	c.type_(savePrompt, "\r")
	if code := c.exit(); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, c.screen(), c.stderr.String())
	}
	screen := c.screen()
	has(t, screen, "Ctrl+V does not work here. Right-click to paste.\n  Token: ", stars(secret), "Signed in as lee.",
		"export PATH=\""+filepath.Dir(c.cmd.Path)+":$PATH\"")
	lacks(t, screen, "zzzz", "漢", "Right-click to paste.\n\nJira")
	if after := c.modes(); after != before {
		t.Fatalf("terminal modes not restored: %+v != %+v", after, before)
	}
	for path, mode := range map[string]os.FileMode{".atlassian-mcp": 0o700, ".atlassian-mcp/credentials.json": 0o600} {
		info, err := os.Stat(filepath.Join(home, path))
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("%s: %v %v, want %o", path, info, err, mode)
		}
	}
	data, _ := os.ReadFile(filepath.Join(home, ".atlassian-mcp", "credentials.json"))
	if !strings.Contains(string(data), `"token": "`+secret+`"`) {
		t.Fatalf("stored token differs")
	}
}

// Rule 20: Ctrl+C, Ctrl+D and termination signals restore the terminal and exit 130.
func TestLinuxCancelAndSignals(t *testing.T) {
	for name, act := range map[string]func(c *terminalChild){
		"ctrl+c":  func(c *terminalChild) { io.WriteString(c.master, "\x03") },
		"ctrl+d":  func(c *terminalChild) { io.WriteString(c.master, "\x04") },
		"SIGINT":  func(c *terminalChild) { c.cmd.Process.Signal(syscall.SIGINT) },
		"SIGTERM": func(c *terminalChild) { c.cmd.Process.Signal(syscall.SIGTERM) },
		"SIGHUP":  func(c *terminalChild) { c.cmd.Process.Signal(syscall.SIGHUP) },
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			c := startChild(t, home, true)
			before := c.modes()
			c.await(templateAsk)
			act(c)
			if code := c.exit(); code != 130 {
				t.Fatalf("exit %d\n%s\n%s", code, c.screen(), c.stderr.String())
			}
			c.await("Setup stopped. No settings were saved.\nTo start again, run: ")
			if after := c.modes(); after != before {
				t.Fatal("terminal modes not restored")
			}
			if _, err := os.Stat(filepath.Join(home, ".atlassian-mcp")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("canceled setup left a settings folder")
			}
		})
	}
}

// S18: no controlling terminal.
func TestLinuxWithoutTerminal(t *testing.T) {
	home := t.TempDir()
	c := startChild(t, home, false)
	if code := c.exit(); code != 1 || !strings.HasPrefix(c.stderr.String(), "Setup needs an interactive terminal. No settings were saved.\n") {
		t.Fatalf("exit %d, stderr %q", code, c.stderr.String())
	}
}

// VP-005 on a native file system: access of others, links and a foreign owner.
func TestLinuxUnsafeStorage(t *testing.T) {
	dirOf := func(w *world) string { return filepath.Dir(w.settings()) }
	check := func(t *testing.T, w *world, wants ...string) {
		t.Helper()
		code, screen := w.run()
		has(t, screen, append(wants, "Setup cannot save your credentials safely. Other users may be able to read:\n")...)
		lacks(t, screen, "Step 1")
		if code != 1 {
			t.Fatalf("exit %d", code)
		}
	}
	chmod := func(t *testing.T, path string, mode os.FileMode) {
		t.Helper()
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("open folder", func(t *testing.T) {
		w := newWorld(t)
		os.Mkdir(dirOf(w), 0o700)
		chmod(t, dirOf(w), 0o755)
		check(t, w, "  "+dirOf(w)+"\n", "Run these commands, then run setup again:\n  chmod 700 ~/.atlassian-mcp\n")
	})
	t.Run("open file", func(t *testing.T) {
		w := newWorld(t)
		w.saveSettings(savedDoc("http://127.0.0.1:1"))
		chmod(t, w.settings(), 0o644)
		check(t, w, "  "+w.settings()+"\n", "  chmod 700 ~/.atlassian-mcp\n  chmod 600 ~/.atlassian-mcp/credentials.json\n")
	})
	t.Run("linked folder", func(t *testing.T) {
		w := newWorld(t)
		target := t.TempDir()
		if err := os.Symlink(target, dirOf(w)); err != nil {
			t.Fatal(err)
		}
		check(t, w, "This is not a normal folder, for example a link.\n")
		if entries, _ := os.ReadDir(target); len(entries) != 0 {
			t.Fatal("wrote through the link")
		}
	})
	t.Run("foreign owner", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root owns the probe folder")
		}
		var unsafe *storage.UnsafeError
		if err := platforms.InspectPrivate("/etc", true); !errors.As(err, &unsafe) || unsafe.Reason != storage.OtherOwner {
			t.Fatalf("inspect /etc = %v, want another owner", err)
		}
	})
	// A file that cannot be removed is named, so that the user can delete it.
	t.Run("leftover private file", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores folder permissions")
		}
		w := newWorld(t)
		w.saveSettings(savedDoc("http://127.0.0.1:1"))
		files := newFileStore(w.home)
		files.Replace = func(string, string) error {
			chmod(t, dirOf(w), 0o500)
			return errors.New("injected")
		}
		err := files.Save([]byte(savedDoc("http://127.0.0.1:2")))
		chmod(t, dirOf(w), 0o700)
		var left *storage.LeftoverError
		if !errors.As(err, &left) {
			t.Fatalf("save = %v", err)
		}
		if _, statErr := os.Stat(left.Path); statErr != nil || !strings.Contains(w.read(w.settings()), "127.0.0.1:1") {
			t.Fatalf("leftover %q: %v", left.Path, statErr)
		}
	})
}

func linkDir(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(link) })
}

// holdFile keeps the file from being deleted until the test ends: its folder is read only.
func holdFile(t *testing.T, path string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can delete the file anyway")
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Error(err)
		return
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
}

// denyRead takes away the read permission until release or the end of the test.
func denyRead(t *testing.T, path string) (release func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can read the file anyway")
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	release = func() { os.Chmod(path, 0o600) }
	t.Cleanup(release)
	return release
}
