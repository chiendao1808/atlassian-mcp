//go:build linux

package linux

import (
	"os"
	"os/exec"
	"syscall"
)

// Linux has no stored user environment besides the shell profile, which setup never reads.
func UserEnv(string) string { return "" }

func MachinePath() (string, error) { return "", nil }

func UserPath() (string, error) { return "", nil }

func AppendUserPath(string) error { return nil }

func ReplaceFile(from, to string) error { return os.Rename(from, to) }

// Detach keeps Ctrl+C in the terminal from stopping a command halfway.
func Detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
