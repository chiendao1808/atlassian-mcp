//go:build windows

package windows

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
	"golang.org/x/sys/windows"
)

func CurrentUser() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return user.User.Sid, nil
}

// privateAttributes gives full access to this user only and blocks rules from the parent folder.
// The owner is explicit, because an administrator would otherwise create files for the group.
func privateAttributes(inherit string) (*windows.SecurityAttributes, error) {
	user, err := CurrentUser()
	if err != nil {
		return nil, err
	}
	sid := user.String()
	descriptor, err := windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;" + inherit + ";FA;;;" + sid + ")")
	if err != nil {
		return nil, err
	}
	attributes := &windows.SecurityAttributes{SecurityDescriptor: descriptor}
	attributes.Length = uint32(unsafe.Sizeof(*attributes))
	return attributes, nil
}

func CreatePrivateDir(path string) error {
	attributes, err := privateAttributes("OICI")
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	err = windows.CreateDirectory(name, attributes)
	runtime.KeepAlive(attributes)
	return err
}

func CreatePrivateFile(dir string) (*os.File, error) {
	attributes, err := privateAttributes("")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, ".credentials-"+rand.Text()+".tmp")
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, attributes,
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	runtime.KeepAlive(attributes)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}

func InspectPrivate(path string, dir bool) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attributes, err := windows.GetFileAttributes(name)
	if err != nil {
		return err
	}
	if attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != dir {
		return &storage.UnsafeError{Path: path, Reason: storage.NotPlain}
	}
	user, err := CurrentUser()
	if err != nil {
		return err
	}
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := descriptor.Owner()
	if err != nil {
		return err
	}
	if owner == nil || !owner.Equals(user) {
		return &storage.UnsafeError{Path: path, Reason: storage.OtherOwner}
	}
	open := &storage.UnsafeError{Path: path, Reason: storage.OpenToOthers}
	control, _, err := descriptor.Control()
	if err != nil {
		return err
	}
	// A missing list gives everyone access. An unprotected one can change with the parent folder.
	rules, _, err := descriptor.DACL()
	if err != nil || rules == nil || control&windows.SE_DACL_PROTECTED == 0 {
		return open
	}
	for i := range uint32(rules.AceCount) {
		var rule *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(rules, i, &rule); err != nil {
			return err
		}
		if rule.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !(*windows.SID)(unsafe.Pointer(&rule.SidStart)).Equals(user) {
			return open
		}
	}
	return nil
}

func MovePrivate(from, to string) error {
	fromPtr, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	toPtr, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	// Unlike ReplaceFile, this keeps the private access rules of the new file.
	return windows.MoveFileEx(fromPtr, toPtr, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
