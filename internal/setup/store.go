package setup

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
)

// store keeps the settings file with its plain text credentials.
type store interface {
	path() string
	// check reports whether settings exist and fails with unsafeError if others could reach them.
	check() (exists bool, err error)
	// load reads existing settings. It fails with an fs.PathError if the file cannot be read; other
	// errors, except errSettingsChanged, mean that its content is not valid.
	load() (*config.File, error)
	// save replaces the settings. After an error the earlier settings are still in place, except
	// with a leftoverError or unverifiedError. It fails with errSettingsChanged if the file is not
	// as check and load saw it.
	save(data []byte) error
}

var errSettingsChanged = errors.New("the settings file changed while setup was running")

// unsafeError names a file or folder that is not private.
type unsafeError struct {
	path   string
	reason unsafeReason
}

type unsafeReason int

const (
	openToOthers unsafeReason = iota
	otherOwner
	notPlain // a link, or a file in place of a folder
)

func (e *unsafeError) Error() string { return "the file or folder is not private" }

// leftoverError names a file that setup could not remove or move back.
type leftoverError struct {
	path     string
	earlier  bool // it holds the earlier settings, not new credentials
	original error
}

func (e *leftoverError) Error() string { return "a private file was left behind" }
func (e *leftoverError) Unwrap() error { return e.original }

// unverifiedError means that nobody knows what the settings file holds after a failed save.
type unverifiedError struct{ original error }

func (e *unverifiedError) Error() string { return "the settings file could not be verified" }
func (e *unverifiedError) Unwrap() error { return e.original }

// fileStore saves in a private folder. The functions are the file operations that can fail halfway.
type fileStore struct {
	dir     string
	file    string
	inspect func(path string, dir bool) error // fails with unsafeError unless only this user has access
	sync    func(*os.File) error
	replace func(from, to string) error

	checked bool   // check has run, so save compares the file with seen
	seen    []byte // what load read, nil without a file
}

func newFileStore(home string) *fileStore {
	dir := filepath.Join(home, ".atlassian-mcp")
	return &fileStore{
		dir:     dir,
		file:    filepath.Join(dir, "credentials.json"),
		inspect: inspectPrivate,
		sync:    (*os.File).Sync,
		replace: movePrivate,
	}
}

func (s *fileStore) path() string { return s.file }

func (s *fileStore) check() (bool, error) {
	exists, err := s.inspectSettings()
	// Until load has read an existing file, save does not replace it.
	s.seen, s.checked = nil, err == nil
	return exists, err
}

func (s *fileStore) load() (*config.File, error) {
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
		return nil, errSettingsChanged
	}
	s.seen = before
	return file, loadErr
}

// read returns the current settings, or nil without a file.
func (s *fileStore) read() ([]byte, error) {
	data, err := os.ReadFile(s.file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func sameSettings(a, b []byte) bool { return (a == nil) == (b == nil) && bytes.Equal(a, b) }

func (s *fileStore) inspectSettings() (bool, error) {
	if _, err := os.Lstat(s.dir); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err := s.inspect(s.dir, true); err != nil {
		return false, err
	}
	if _, err := os.Lstat(s.file); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return true, s.inspect(s.file, false)
}

func (s *fileStore) save(data []byte) (err error) {
	if _, statErr := os.Lstat(s.dir); errors.Is(statErr, fs.ErrNotExist) {
		if err := createPrivateDir(s.dir); err != nil {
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
		return errSettingsChanged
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
			err = errSettingsChanged
		}
		if backup != "" {
			err = remove(backup, err)
		}
		return remove(next, err)
	}
	err = s.replace(next, s.file)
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
func (s *fileStore) rollback(old, data []byte, next, backup string, cause error) error {
	if backup == "" {
		// Once the temporary file is gone, it is the settings file, whatever that holds now.
		_, err := os.Lstat(next)
		moved := errors.Is(err, fs.ErrNotExist)
		current, err := s.read()
		if moved || err == nil && bytes.Equal(current, data) {
			return remove(s.file, cause)
		}
		if err != nil {
			return &unverifiedError{original: cause}
		}
		return cause
	}
	if s.verify(old) == nil {
		return remove(backup, cause)
	}
	// What is in place counts, not what the replacement reports.
	_ = s.replace(backup, s.file)
	if s.verify(old) == nil {
		return remove(backup, cause)
	}
	if _, err := os.Lstat(backup); err != nil {
		return &unverifiedError{original: cause}
	}
	return &leftoverError{path: backup, earlier: true, original: cause}
}

func (s *fileStore) verify(want []byte) error {
	if err := s.inspect(s.file, false); err != nil {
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
func (s *fileStore) writePrivate(data []byte) (string, error) {
	f, err := createPrivateFile(s.dir)
	if err != nil {
		return "", err
	}
	name := f.Name()
	if err = s.inspect(name, false); err == nil {
		if _, err = f.Write(data); err == nil {
			err = s.sync(f)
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

// remove deletes a private file and returns cause, or a leftoverError if the file is still there.
func remove(path string, cause error) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return &leftoverError{path: path, original: cause}
	}
	return cause
}
