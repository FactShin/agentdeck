package install

import (
	"testing"

	"golang.org/x/sys/windows"

	"agentdeck/internal/wire"
)

func accessList(t *testing.T, path string) string {
	t.Helper()
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return descriptor.String()
}

func TestApplyKeepsTheAccessList(t *testing.T) {
	restrict := func(t *testing.T, path string) {
		// Only the owner gets in, and nothing is inherited from the folder.
		descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;OW)(A;;FA;;;SY)")
		if err != nil {
			t.Fatal(err)
		}
		list, _, err := descriptor.DACL()
		if err != nil {
			t.Fatal(err)
		}
		err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, prepare := range map[string]func(*testing.T, string){
		"inherited":  func(*testing.T, string) {},
		"restricted": restrict,
	} {
		t.Run(name, func(t *testing.T) {
			target := target(t, wire.Claude)
			path := write(t, target, `{"a": 1}`)
			prepare(t, path)
			before := accessList(t, path)
			change := applied(t, target)
			for _, file := range []string{path, change.Backup} {
				if got := accessList(t, file); got != before {
					t.Errorf("the access list of the new file is\n%s\nwant\n%s", got, before)
				}
			}
		})
	}
}
