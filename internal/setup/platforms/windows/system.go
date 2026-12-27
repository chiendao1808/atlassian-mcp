//go:build windows

package windows

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/pathlist"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	procReplaceFile        = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")
	procSendMessageTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")
)

func UserEnv(name string) string {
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

// MachinePath is the part of the PATH that all users get. Windows puts it before the user PATH.
func MachinePath() (string, error) {
	return storedPath(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`)
}

func UserPath() (string, error) {
	return storedPath(registry.CURRENT_USER, "Environment")
}

func storedPath(root registry.Key, environment string) (string, error) {
	key, err := registry.OpenKey(root, environment, registry.QUERY_VALUE)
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

// AppendUserPath keeps the stored text and type, so entries such as %USERPROFILE%\bin survive.
func AppendUserPath(dir string) error {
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
	if pathlist.OnPath(expand(value, kind), dir) {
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

// ReplaceFile keeps the access rules of an existing agent file, which a plain rename would drop.
func ReplaceFile(from, to string) error {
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

// Detach keeps Ctrl+C in the console from stopping a command halfway.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}
