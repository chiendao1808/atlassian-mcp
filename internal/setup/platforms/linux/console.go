//go:build linux

// Package linux holds the operations of setup that work only on Linux: terminal, private files and
// system.
package linux

import (
	"os"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

type ttyConsole struct {
	*os.File
	fd    int
	state *term.State
}

// OpenConsole uses the controlling terminal, because an install script may own standard input.
func OpenConsole() (console.Device, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, console.ErrNoTerminal
	}
	fd := int(tty.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		tty.Close()
		return nil, console.ErrNoTerminal
	}
	c := &ttyConsole{File: tty, fd: fd, state: state}
	if err := hideInput(fd); err != nil {
		_ = c.Restore()
		return nil, console.ErrCannotHide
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
		return console.ErrCannotHide
	}
	return nil
}

func (c *ttyConsole) Width() int {
	width, _, err := term.GetSize(c.fd)
	if err != nil {
		return 0
	}
	return width
}

func (c *ttyConsole) Restore() error {
	_ = unix.IoctlSetInt(c.fd, unix.TCFLSH, unix.TCIFLUSH)
	return term.Restore(c.fd, c.state)
}
