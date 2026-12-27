//go:build windows

// Package windows holds the operations of setup that work only on Windows: console, private files
// and system.
package windows

import (
	"os"
	"strings"
	"unsafe"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

type winConsole struct {
	in, out *os.File
	state   *term.State
}

// OpenConsole uses the attached console, because an install script may own standard input.
func OpenConsole() (console.Device, error) {
	if hiddenConsole() {
		return nil, console.ErrNoTerminal
	}
	in, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		return nil, console.ErrNoTerminal
	}
	out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		in.Close()
		return nil, console.ErrNoTerminal
	}
	state, err := term.GetState(int(in.Fd()))
	if err != nil {
		in.Close()
		out.Close()
		return nil, console.ErrNoTerminal
	}
	c := &winConsole{in: in, out: out, state: state}
	if err := hideInput(windows.Handle(in.Fd())); err != nil {
		_ = c.Restore()
		return nil, console.ErrCannotHide
	}
	return c, nil
}

func hideInput(in windows.Handle) error {
	const hidden = windows.ENABLE_ECHO_INPUT | windows.ENABLE_LINE_INPUT | windows.ENABLE_VIRTUAL_TERMINAL_INPUT
	var mode uint32
	if err := windows.GetConsoleMode(in, &mode); err != nil {
		return err
	}
	// Processed input is what makes the console itself paste on Ctrl+V. It also turns Ctrl+C
	// into a signal, which works while no question is open.
	if err := windows.SetConsoleMode(in, mode&^hidden|windows.ENABLE_PROCESSED_INPUT); err != nil {
		return err
	}
	if err := windows.GetConsoleMode(in, &mode); err != nil {
		return err
	}
	if mode&hidden != 0 {
		return console.ErrCannotHide
	}
	return nil
}

// hiddenConsole finds a Git Bash window without console support. It gives programs a console that
// nobody can see, so the questions would wait there forever.
func hiddenConsole() bool {
	for _, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		if term.IsTerminal(int(f.Fd())) {
			return false
		}
	}
	for _, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		var buffer [2 + windows.MAX_PATH]uint16 // FILE_NAME_INFO: a uint32 length in bytes, then the name
		err := windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileNameInfo,
			(*byte)(unsafe.Pointer(&buffer[0])), uint32(unsafe.Sizeof(buffer)))
		if err != nil {
			continue
		}
		name := windows.UTF16ToString(buffer[2:])
		if strings.Contains(name, "-pty") && (strings.Contains(name, "msys-") || strings.Contains(name, "cygwin-")) {
			return true
		}
	}
	return false
}

func (c *winConsole) Read(p []byte) (int, error) { return c.in.Read(p) }

func (c *winConsole) Write(p []byte) (int, error) { return c.out.Write(p) }

// Width is that of the buffer, where the console wraps, not of the visible window.
func (c *winConsole) Width() int {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(windows.Handle(c.out.Fd()), &info) != nil {
		return 0
	}
	return int(info.Size.X)
}

func (c *winConsole) Restore() error {
	_ = windows.FlushConsoleInputBuffer(windows.Handle(c.in.Fd()))
	return term.Restore(int(c.in.Fd()), c.state)
}
