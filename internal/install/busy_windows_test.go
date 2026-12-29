package install

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

// lockForSaving opens a file the way an editor does that lets others read, but
// not replace it.
func lockForSaving(t *testing.T, path string) (file *os.File, release func()) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	file = os.NewFile(uintptr(handle), path)
	return file, func() { file.Close() }
}
