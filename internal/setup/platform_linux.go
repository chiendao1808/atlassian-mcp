package setup

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

type ttyConsole struct {
	*os.File
	fd    int
	state *term.State
}

// openConsole uses the controlling terminal, because an install script may own standard input.
func openConsole() (console, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, errNoTerminal
	}
	fd := int(tty.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		tty.Close()
		return nil, errNoTerminal
	}
	c := &ttyConsole{File: tty, fd: fd, state: state}
	if err := hideInput(fd); err != nil {
		_ = c.restore()
		return nil, errCannotHide
	}
	return c, nil
}

func hideInput(fd int) error {
	mode, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return err
	}
	const hidden = unix.ECHO | unix.ECHONL | unix.ICANON | unix.IEXTEN
	mode.Lflag = mode.Lflag&^hidden | unix.ISIG
	mode.Iflag |= unix.ICRNL
	mode.Cc[unix.VMIN], mode.Cc[unix.VTIME] = 1, 0
	// Only Ctrl+C may stop setup from the keyboard. Suspend and quit would skip restore.
	mode.Cc[unix.VSUSP], mode.Cc[unix.VQUIT] = 0, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, mode); err != nil {
		return err
	}
	// The kernel reports success even if it applied only a part.
	mode, err = unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil || mode.Lflag&hidden != 0 {
		return errCannotHide
	}
	return nil
}

func (c *ttyConsole) width() int {
	width, _, err := term.GetSize(c.fd)
	if err != nil {
		return 0
	}
	return width
}

func (c *ttyConsole) restore() error {
	_ = unix.IoctlSetInt(c.fd, unix.TCFLSH, unix.TCIFLUSH)
	return term.Restore(c.fd, c.state)
}

// Linux has no stored user environment besides the shell profile, which setup never reads.
func userEnv(string) string { return "" }

func userPath() (string, error) { return "", nil }

func appendUserPath(string) error { return nil }

func replaceFile(from, to string) error { return os.Rename(from, to) }

// detach keeps Ctrl+C in the terminal from stopping a command halfway.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
