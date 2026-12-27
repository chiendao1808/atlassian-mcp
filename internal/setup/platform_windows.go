package setup

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/term"
)

var (
	procReplaceFile        = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")
	procSendMessageTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")
)

type winConsole struct {
	in, out *os.File
	state   *term.State
}

// openConsole uses the attached console, because an install script may own standard input.
func openConsole() (console, error) {
	if hiddenConsole() {
		return nil, errNoTerminal
	}
	in, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		return nil, errNoTerminal
	}
	out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		in.Close()
		return nil, errNoTerminal
	}
	state, err := term.GetState(int(in.Fd()))
	if err != nil {
		in.Close()
		out.Close()
		return nil, errNoTerminal
	}
	c := &winConsole{in: in, out: out, state: state}
	if err := hideInput(windows.Handle(in.Fd())); err != nil {
		_ = c.restore()
		return nil, errCannotHide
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
		return errCannotHide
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

// width is that of the buffer, where the console wraps, not of the visible window.
func (c *winConsole) width() int {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(windows.Handle(c.out.Fd()), &info) != nil {
		return 0
	}
	return int(info.Size.X)
}

func (c *winConsole) restore() error {
	_ = windows.FlushConsoleInputBuffer(windows.Handle(c.in.Fd()))
	return term.Restore(int(c.in.Fd()), c.state)
}

func userEnv(name string) string {
	key, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	value, kind, err := key.GetStringValue(name)
	if err != nil {
		return ""
	}
	return expand(value, kind)
}

func expand(value string, kind uint32) string {
	if kind == registry.EXPAND_SZ {
		if expanded, err := registry.ExpandString(value); err == nil {
			return expanded
		}
	}
	return value
}

func userPath() (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	value, kind, err := key.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return expand(value, kind), err
}

// appendUserPath keeps the stored text and type, so entries such as %USERPROFILE%\bin survive.
func appendUserPath(dir string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	value, kind, err := key.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		value, kind = "", registry.EXPAND_SZ
	} else if err != nil {
		return err
	}
	value, changed := addToPath(value, kind, dir)
	if !changed {
		return nil
	}
	if kind == registry.EXPAND_SZ {
		err = key.SetExpandStringValue("Path", value)
	} else {
		err = key.SetStringValue("Path", value)
	}
	if err != nil {
		return err
	}
	announceEnvironment()
	return nil
}

// addToPath leaves out a folder that another program added since setup asked.
func addToPath(value string, kind uint32, dir string) (updated string, changed bool) {
	if onPath(expand(value, kind), dir) {
		return value, false
	}
	if value != "" && !strings.HasSuffix(value, ";") {
		value += ";"
	}
	return value + dir, true
}

// announceEnvironment makes Explorer read the registry again, so that new terminals get the PATH.
func announceEnvironment() {
	const (
		broadcast       = 0xffff
		settingChange   = 0x1a
		abortIfHung     = 0x2
		timeoutInMillis = 5000
	)
	name, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	_, _, _ = procSendMessageTimeout.Call(broadcast, settingChange, 0, uintptr(unsafe.Pointer(name)),
		abortIfHung, timeoutInMillis, uintptr(unsafe.Pointer(&result)))
}

// replaceFile keeps the access rules of an existing agent file, which a plain rename would drop.
func replaceFile(from, to string) error {
	if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
		return os.Rename(from, to)
	}
	fromPtr, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	toPtr, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	if ok, _, err := procReplaceFile.Call(uintptr(unsafe.Pointer(toPtr)), uintptr(unsafe.Pointer(fromPtr)), 0, 0, 0, 0); ok == 0 {
		return err
	}
	return nil
}

// detach keeps Ctrl+C in the console from stopping a command halfway.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}
