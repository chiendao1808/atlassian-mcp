//go:build windows

package windows

import (
	"cmp"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// The PATH of all users is read and expanded as stored. It is not printed, because it belongs to
// this computer.
func TestMachinePath(t *testing.T) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	want, kind, err := key.GetStringValue("Path")
	if err != nil {
		t.Fatal(err)
	}
	if kind == registry.EXPAND_SZ {
		if want, err = registry.ExpandString(want); err != nil {
			t.Fatal(err)
		}
	}
	got, err := MachinePath()
	if err != nil || got != want || got == "" {
		t.Fatalf("MachinePath gave %d characters (error %v), the stored value expands to %d", len(got), err, len(want))
	}
}

// REQ-033: the PATH write leaves out a folder that is there already, in any spelling.
func TestAddToPath(t *testing.T) {
	const dir = `C:\Users\lee\.local\bin`
	t.Setenv("SETUP_TEST_HOME", `C:\Users\lee`)
	for name, tc := range map[string]struct {
		value string
		kind  uint32
		want  string // empty: unchanged
	}{
		"other letter case":   {value: `C:\x;c:\users\LEE\.Local\Bin`, kind: registry.SZ},
		"slash at the end":    {value: dir + `\;C:\x`, kind: registry.SZ},
		"through a variable":  {value: `%SETUP_TEST_HOME%\.local\bin`, kind: registry.EXPAND_SZ},
		"missing":             {value: `%SETUP_TEST_HOME%\bin`, kind: registry.EXPAND_SZ, want: `%SETUP_TEST_HOME%\bin;` + dir},
		"after a semicolon":   {value: `C:\x;`, kind: registry.SZ, want: `C:\x;` + dir},
		"empty":               {value: "", kind: registry.EXPAND_SZ, want: dir},
		"variable kept as is": {value: `%SETUP_TEST_HOME%\.local\bin`, kind: registry.SZ, want: `%SETUP_TEST_HOME%\.local\bin;` + dir},
	} {
		t.Run(name, func(t *testing.T) {
			want := cmp.Or(tc.want, tc.value)
			got, changed := addToPath(tc.value, tc.kind, dir)
			if got != want || changed != (tc.want != "") {
				t.Fatalf("addToPath(%q) = %q, %t", tc.value, got, changed)
			}
		})
	}
}
