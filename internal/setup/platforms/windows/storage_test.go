//go:build windows

package windows

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
	"golang.org/x/sys/windows"
)

// A file or folder without an access list gives everyone access, also when it is protected from the
// rules of its parent folder.
func TestNoAccessListIsOpenToOthers(t *testing.T) {
	user, err := CurrentUser()
	if err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]bool{"file": false, "folder": true} {
		t.Run(name, func(t *testing.T) {
			// The object stays empty and is removed with the private test folder.
			path := filepath.Join(t.TempDir(), "object")
			var err error
			if dir {
				err = os.Mkdir(path, 0o700)
			} else {
				err = os.WriteFile(path, nil, 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			// The owner is set too, because an administrator creates files for the group.
			if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
				windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
				user, nil, nil, nil); err != nil {
				t.Fatal(err)
			}

			descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
				windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
			if err != nil {
				t.Fatal(err)
			}
			owner, _, err := descriptor.Owner()
			if err != nil || !owner.Equals(user) {
				t.Fatalf("precondition: the owner is not this user: %v", err)
			}
			control, _, err := descriptor.Control()
			if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
				t.Fatalf("precondition: the list is not protected: %v", err)
			}
			// An absent list is an error here, so this proves a list that is present and empty.
			rules, _, err := descriptor.DACL()
			if err != nil || rules != nil {
				t.Fatalf("precondition: want a null list, got %v (error %v)", rules, err)
			}

			var unsafe *storage.UnsafeError
			if err := InspectPrivate(path, dir); !errors.As(err, &unsafe) || unsafe.Reason != storage.OpenToOthers {
				t.Fatalf("InspectPrivate = %#v, want open to others", err)
			}
		})
	}
}
