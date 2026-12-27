//go:build linux

package linux

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"syscall"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
)

func CreatePrivateDir(path string) error { return os.Mkdir(path, 0o700) }

func CreatePrivateFile(dir string) (*os.File, error) {
	name := filepath.Join(dir, ".credentials-"+rand.Text()+".tmp")
	return os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
}

func InspectPrivate(path string, dir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.IsDir() != dir || !dir && !info.Mode().IsRegular() {
		return &storage.UnsafeError{Path: path, Reason: storage.NotPlain}
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Geteuid() {
		return &storage.UnsafeError{Path: path, Reason: storage.OtherOwner}
	}
	if info.Mode().Perm()&0o077 != 0 {
		return &storage.UnsafeError{Path: path, Reason: storage.OpenToOthers}
	}
	return nil
}

func MovePrivate(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	// Some file systems cannot sync a folder. The new file itself is already on disk.
	if dir, err := os.Open(filepath.Dir(to)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}
