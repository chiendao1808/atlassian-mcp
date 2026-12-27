// Package storage keeps the settings file private and restores it after a failed save. Only what is
// the same on every operating system belongs here.
package storage

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
)

// Store keeps the settings file with its plain text credentials.
type Store interface {
	Path() string
	// Check reports whether settings exist and fails with UnsafeError if others could reach them.
	Check() (exists bool, err error)
	// Load reads existing settings. It fails with an fs.PathError if the file cannot be read; other
	// errors, except ErrSettingsChanged, mean that its content is not valid.
	Load() (*config.File, error)
	// Save replaces the settings. After an error the earlier settings are still in place, except
	// with a LeftoverError or UnverifiedError. It fails with ErrSettingsChanged if the file is not
	// as check and load saw it.
	Save(data []byte) error
}

var ErrSettingsChanged = errors.New("the settings file changed while setup was running")

// UnsafeError names a file or folder that is not private.
type UnsafeError struct {
	Path   string
	Reason UnsafeReason
}

type UnsafeReason int

const (
	OpenToOthers UnsafeReason = iota
	OtherOwner
	NotPlain // a link, or a file in place of a folder
)

func (e *UnsafeError) Error() string { return "the file or folder is not private" }

// LeftoverError names a file that setup could not remove or move back.
type LeftoverError struct {
	Path     string
	Earlier  bool // it holds the earlier settings, not new credentials
	original error
}

func (e *LeftoverError) Error() string { return "a private file was left behind" }
func (e *LeftoverError) Unwrap() error { return e.original }

// UnverifiedError means that nobody knows what the settings file holds after a failed save.
type UnverifiedError struct{ original error }

func (e *UnverifiedError) Error() string { return "the settings file could not be verified" }
func (e *UnverifiedError) Unwrap() error { return e.original }

// FileStore saves in a private folder. The functions are the file operations that can fail halfway.
type FileStore struct {
	dir     string
	file    string
	Inspect func(path string, dir bool) error // fails with UnsafeError unless only this user has access
	Sync    func(*os.File) error
	Replace func(from, to string) error

	createDir  func(path string) error
	createFile func(dir string) (*os.File, error)

	checked bool   // check has run, so save compares the file with seen
	seen    []byte // what load read, nil without a file
}

// PrivateOps are the file operations that each operating system does in its own way.
type PrivateOps struct {
	CreateDir  func(path string) error
	CreateFile func(dir string) (*os.File, error)
	Inspect    func(path string, dir bool) error
	Replace    func(from, to string) error
}

func New(home string, ops PrivateOps) *FileStore {
	dir := filepath.Join(home, ".atlassian-mcp")
	return &FileStore{
		dir:     dir,
		file:    filepath.Join(dir, "credentials.json"),
		Inspect: ops.Inspect,
		Sync:    (*os.File).Sync,
		Replace: ops.Replace,

		createDir:  ops.CreateDir,
		createFile: ops.CreateFile,
	}
}

func (s *FileStore) Path() string { return s.file }

func (s *FileStore) Check() (bool, error) {
	exists, err := s.inspectSettings()
	// Until load has read an existing file, save does not replace it.
	s.seen, s.checked = nil, err == nil
	return exists, err
}

func (s *FileStore) Load() (*config.File, error) {
	before, err := s.read()
	if err != nil {
		return nil, err
	}
	file, loadErr := config.LoadFile(s.file)
	// LoadFile opens the file itself. Equal content before and after is what it has seen.
	after, err := s.read()
	if err != nil {
		return nil, err
	}
	if before == nil || !sameSettings(before, after) {
		return nil, ErrSettingsChanged
	}
	s.seen = before
	return file, loadErr
}

// read returns the current settings, or nil without a file.
func (s *FileStore) read() ([]byte, error) {
	data, err := os.ReadFile(s.file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func sameSettings(a, b []byte) bool { return (a == nil) == (b == nil) && bytes.Equal(a, b) }

func (s *FileStore) inspectSettings() (bool, error) {
	if _, err := os.Lstat(s.dir); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err := s.Inspect(s.dir, true); err != nil {
		return false, err
	}
	if _, err := os.Lstat(s.file); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return true, s.Inspect(s.file, false)
}

func (s *FileStore) Save(data []byte) (err error) {
	if _, statErr := os.Lstat(s.dir); errors.Is(statErr, fs.ErrNotExist) {
		if err := s.createDir(s.dir); err != nil {
			return err
		}
		defer func() {
			if err != nil {
				_ = os.Remove(s.dir) // removes only an empty folder
			}
		}()
	}
	if _, err := s.inspectSettings(); err != nil {
		return err
	}
	old, err := s.read()
	if err != nil {
		return err
	}
	if s.checked && !sameSettings(old, s.seen) {
		return ErrSettingsChanged
	}
	next, err := s.writePrivate(data)
	if err != nil {
		return err
	}
	// The server must be able to read what setup saves.
	if _, err := config.LoadFile(next); err != nil {
		return remove(next, err)
	}
	backup := ""
	if old != nil {
		if backup, err = s.writePrivate(old); err != nil {
			return remove(next, err)
		}
	}
	if current, err := s.read(); err != nil || !sameSettings(current, old) {
		if err == nil {
			err = ErrSettingsChanged
		}
		if backup != "" {
			err = remove(backup, err)
		}
		return remove(next, err)
	}
	err = s.Replace(next, s.file)
	if err == nil {
		// The replacement may have kept the access rules of the old file.
		err = s.verify(data)
	}
	if err != nil {
		err = s.rollback(old, data, next, backup, err)
		return remove(next, err)
	}
	if backup != "" {
		return remove(backup, nil)
	}
	return nil
}

// rollback looks at what is really in place, because a failed replacement can stop halfway.
func (s *FileStore) rollback(old, data []byte, next, backup string, cause error) error {
	if backup == "" {
		// Once the temporary file is gone, it is the settings file, whatever that holds now.
		_, err := os.Lstat(next)
		moved := errors.Is(err, fs.ErrNotExist)
		current, err := s.read()
		if moved || err == nil && bytes.Equal(current, data) {
			return remove(s.file, cause)
		}
		if err != nil {
			return &UnverifiedError{original: cause}
		}
		return cause
	}
	if s.verify(old) == nil {
		return remove(backup, cause)
	}
	// What is in place counts, not what the replacement reports.
	_ = s.Replace(backup, s.file)
	if s.verify(old) == nil {
		return remove(backup, cause)
	}
	if _, err := os.Lstat(backup); err != nil {
		return &UnverifiedError{original: cause}
	}
	return &LeftoverError{Path: backup, Earlier: true, original: cause}
}

func (s *FileStore) verify(want []byte) error {
	if err := s.Inspect(s.file, false); err != nil {
		return err
	}
	got, err := os.ReadFile(s.file)
	if err == nil && !bytes.Equal(got, want) {
		err = errors.New("the saved file has other content")
	}
	return err
}

// writePrivate writes a new file next to the settings. It proves that the empty file is private
// before it writes the first byte.
func (s *FileStore) writePrivate(data []byte) (string, error) {
	f, err := s.createFile(s.dir)
	if err != nil {
		return "", err
	}
	name := f.Name()
	if err = s.Inspect(name, false); err == nil {
		if _, err = f.Write(data); err == nil {
			err = s.Sync(f)
		}
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", remove(name, err)
	}
	return name, nil
}

// remove deletes a private file and returns cause, or a LeftoverError if the file is still there.
func remove(path string, cause error) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return &LeftoverError{Path: path, original: cause}
	}
	return cause
}
