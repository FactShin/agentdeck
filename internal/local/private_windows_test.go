package local

import (
	"encoding/binary"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

func me(t *testing.T) string {
	t.Helper()
	who, err := trustedAccounts()
	if err != nil {
		t.Fatal(err)
	}
	return who.user.String()
}

// sddl reads the access list through the path-based call, so it does not
// depend on the code under test.
func sddl(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

// setAccess replaces the access list of path. The list may use {me}.
func setAccess(t *testing.T, path, list string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(strings.ReplaceAll(list, "{me}", me(t)))
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
	if strings.HasPrefix(list, "D:P") {
		info |= windows.PROTECTED_DACL_SECURITY_INFORMATION
	} else {
		info |= windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, info, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
}

func privateHome(t *testing.T) string {
	t.Helper()
	home := newHome(t)
	if err := EnsurePrivate(home); err != nil {
		t.Fatal(err)
	}
	return home
}

const onlyUs = "(A;OICI;FA;;;{me})(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

func TestNewFolderHasItsOwnAccessList(t *testing.T) {
	home := privateHome(t)
	got := sddl(t, home)
	for _, want := range strings.SplitAfter(strings.ReplaceAll(onlyUs, "{me}", me(t)), ")") {
		if !strings.Contains(got, want) {
			t.Errorf("%s is missing from %s", want, got)
		}
	}
	if !strings.HasPrefix(got, "D:P") || strings.Count(got, "(") != 3 {
		t.Errorf("want a protected list of three entries, got %s", got)
	}
}

// Everything that ends up in the folder, the socket included, gets the same
// three accounts and no others.
func TestInherited(t *testing.T) {
	home, h := privateHome(t), newFakeHandler()
	start(t, newServer(h), home)
	log, err := OpenSessionLog(home)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	if err := log.Write(LogEntry{Tool: wire.Claude, State: engine.StateIdle}); err != nil {
		t.Fatal(err)
	}
	if err := WritePrivate(filepath.Join(home, "state.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "pairing"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "pairing", "x"), nil, 0o666); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	filepath.WalkDir(home, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		seen[filepath.Base(path)] = true
		acl, err := readAccess(path)
		if err != nil {
			t.Fatal(err)
		}
		who, err := trustedAccounts()
		if err != nil {
			t.Fatal(err)
		}
		if other, found := acl.firstOther(who); found {
			t.Errorf("%s can be opened by %s", filepath.Base(path), other)
		}
		if len(acl.entries) != 3 {
			t.Errorf("%s has %d entries", filepath.Base(path), len(acl.entries))
		}
		return nil
	})
	for _, name := range []string{"hook.sock", "agentdeck.lock", "agentdeck.log", "state.json", "x"} {
		if !seen[name] {
			t.Errorf("%s was not checked", name)
		}
	}
}

// Windows checks the socket file's own access list when a hook connects.
func TestSocketAccess(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	start(t, newServer(h), home)
	path, _ := SocketPath(home)
	setAccess(t, path, "D:P(A;;FA;;;SY)")
	if conn, err := net.Dial("unix", path); err == nil {
		conn.Close()
		t.Error("connected without having access to the socket file")
	}
}

func TestFolderOpenToOthersIsRefused(t *testing.T) {
	for name, list := range map[string]string{
		"everyone":        "D:P" + onlyUs + "(A;OICI;FA;;;WD)",
		"users may read":  "D:P" + onlyUs + "(A;OICI;FR;;;BU)",
		"only for inside": "D:P" + onlyUs + "(A;OICIIO;FR;;;AU)",
		"creator owner":   "D:P" + onlyUs + "(A;OICIIO;FA;;;CO)",
		"no list":         "D:NO_ACCESS_CONTROL",
	} {
		t.Run(name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "h")
			if err := EnsurePrivate(home); err != nil {
				t.Fatal(err)
			}
			setAccess(t, home, list)
			before := sddl(t, home)
			err := EnsurePrivate(home)
			if err == nil || !strings.Contains(err.Error(), "can also be opened by") {
				t.Errorf("got %v", err)
			}
			if after := sddl(t, home); after != before {
				t.Errorf("the list was changed from %s to %s", before, after)
			}
		})
	}
}

func TestFileOpenToOthersIsRefused(t *testing.T) {
	home := privateHome(t)
	path := filepath.Join(home, "agentdeck.toml")
	if err := WritePrivate(path, nil); err != nil {
		t.Fatal(err)
	}
	setAccess(t, path, "D:P(A;;FA;;;{me})(A;;FR;;;WD)")
	if err := EnsurePrivate(home); err == nil || !strings.Contains(err.Error(), "agentdeck.toml can also be opened by") {
		t.Errorf("got %v", err)
	}
}

// This is what a folder made by hand in a normal user profile looks like.
func TestInheritedAccessBecomesItsOwn(t *testing.T) {
	home := filepath.Join(privateHome(t), "byhand")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, "agentdeck.toml")
	if err := os.WriteFile(file, []byte("role = \"hub\""), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := sddl(t, home); strings.HasPrefix(got, "D:P") {
		t.Fatalf("the test folder is already protected: %s", got)
	}
	if err := EnsurePrivate(home); err != nil {
		t.Fatal(err)
	}
	// Opening up the folder above no longer reaches it.
	setAccess(t, filepath.Dir(home), "D:P"+onlyUs+"(A;OICI;FA;;;WD)")
	if err := EnsurePrivate(home); err != nil {
		t.Error(err)
	}
	if got := readFile(t, file); got != "role = \"hub\"" {
		t.Errorf("the file inside now holds %q", got)
	}
}

func TestFirstOther(t *testing.T) {
	who, err := trustedAccounts()
	if err != nil {
		t.Fatal(err)
	}
	for list, wantOther := range map[string]bool{
		"O:{me}D:P" + onlyUs:                 false,
		"O:SYD:P" + onlyUs:                   false,
		"O:BAD:P" + onlyUs:                   false,
		"O:{me}D:P(D;OICI;FA;;;WD)" + onlyUs: false, // only takes access away
		"O:WDD:P" + onlyUs:                   true,
		"O:{me}":                             true,
		"O:{me}D:P(XA;OICI;FA;;;{me};(1==1))" + onlyUs: true,
	} {
		sd, err := windows.SecurityDescriptorFromString(strings.ReplaceAll(list, "{me}", me(t)))
		if err != nil {
			t.Fatalf("%s: %v", list, err)
		}
		acl, err := parseAccess(sd)
		if err != nil {
			t.Fatalf("%s: %v", list, err)
		}
		if other, found := acl.firstOther(who); found != wantOther {
			t.Errorf("%s: other = %q, %v", list, other, found)
		}
	}
}

// openLink opens the link itself.
func openLink(t *testing.T, link string, rights uint32) windows.Handle {
	t.Helper()
	name, err := windows.UTF16PtrFromString(link)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, rights, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// junction makes a folder that leads to target. Unlike a symbolic link it
// needs no special rights.
func junction(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Mkdir(link, 0o700); err != nil {
		t.Fatal(err)
	}
	// REPARSE_DATA_BUFFER for a mount point: the real path and the path to
	// show, each ended by a zero.
	path := utf16.Encode([]rune(`\??\` + target))
	shown := utf16.Encode([]rune(target))
	names := binary.LittleEndian.AppendUint16(nil, 0)
	for _, n := range []int{2 * len(path), 2*len(path) + 2, 2 * len(shown)} {
		names = binary.LittleEndian.AppendUint16(names, uint16(n))
	}
	for _, part := range [][]uint16{path, {0}, shown, {0}} {
		for _, c := range part {
			names = binary.LittleEndian.AppendUint16(names, c)
		}
	}
	data := binary.LittleEndian.AppendUint32(nil, windows.IO_REPARSE_TAG_MOUNT_POINT)
	data = binary.LittleEndian.AppendUint32(data, uint32(len(names)))
	data = append(data, names...)

	h := openLink(t, link, windows.GENERIC_WRITE)
	defer windows.CloseHandle(h)
	var returned uint32
	err := windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &data[0], uint32(len(data)), nil, 0, &returned, nil)
	if err != nil {
		t.Fatalf("make a junction: %v", err)
	}
	t.Cleanup(func() { os.Remove(link) }) // the link, not what it leads to
}

func TestLinks(t *testing.T) {
	base := privateHome(t)
	real := filepath.Join(base, "real")
	if err := EnsurePrivate(real); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	junction(t, link, real)

	if err := EnsurePrivate(link); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Errorf("a junction as the folder itself: %v", err)
	}
	if err := EnsurePrivate(filepath.Join(link, "h")); err != nil {
		t.Errorf("a junction that only this user can change: %v", err)
	}

	refused := func(why, path string) {
		t.Helper()
		if err := EnsurePrivate(path); err == nil || !strings.Contains(err.Error(), "is a link that someone else") {
			t.Errorf("%s: %v", why, err)
		}
	}
	setAccess(t, base, "D:P"+onlyUs+"(A;;0x40;;;BU)") // may delete what is in it
	refused("others can replace the junction", filepath.Join(link, "h"))
	setAccess(t, base, "D:P"+onlyUs)

	// A link behind a link counts as well.
	second := filepath.Join(real, "second")
	junction(t, second, real)
	if err := EnsurePrivate(filepath.Join(link, "second", "h")); err != nil {
		t.Errorf("two safe junctions: %v", err)
	}
	makeWritable(t, second)
	refused("others can change the second junction", filepath.Join(link, "second", "new"))
	if _, err := os.Lstat(filepath.Join(real, "new")); err == nil {
		t.Error("something was created behind a refused link")
	}
}

// makeWritable lets every user change the junction itself.
func makeWritable(t *testing.T, link string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString("D:(A;;FA;;;" + me(t) + ")(A;;0x1301bf;;;BU)")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	h := openLink(t, link, windows.READ_CONTROL|windows.WRITE_DAC)
	defer windows.CloseHandle(h)
	if err := windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLinkLoop(t *testing.T) {
	base := privateHome(t)
	link := filepath.Join(base, "loop")
	junction(t, link, link)
	if err := EnsurePrivate(filepath.Join(link, "h")); err == nil {
		t.Error("a link to itself was accepted")
	}
}

func TestAbsoluteTarget(t *testing.T) {
	for _, c := range [][2]string{
		{`D:\x`, `D:\x`},
		{`\x`, `C:\x`},
		{`..\x`, `C:\a\x`},
		{`x`, `C:\a\b\x`},
	} {
		if got := absoluteTarget(`C:\a\b`, c[0]); got != c[1] {
			t.Errorf("%s: got %s, want %s", c[0], got, c[1])
		}
	}
}

func BenchmarkEnsurePrivate(b *testing.B) {
	home := filepath.Join(b.TempDir(), "h")
	if err := EnsurePrivate(home); err != nil {
		b.Fatal(err)
	}
	for i := range 10 {
		if err := WritePrivate(filepath.Join(home, fmt.Sprint(i)), nil); err != nil {
			b.Fatal(err)
		}
	}
	for b.Loop() {
		if err := EnsurePrivate(home); err != nil {
			b.Fatal(err)
		}
	}
}
