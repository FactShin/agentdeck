package local

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fullControl     = 0x1F01FF // FILE_ALL_ACCESS
	fileDeleteChild = 0x40     // FILE_DELETE_CHILD
	inheritable     = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE

	// Any of these on a link is enough to point it elsewhere or replace it.
	canRedirect = windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_ATTRIBUTES |
		windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_WRITE | windows.GENERIC_ALL
	// Any of these on a folder is enough to replace the links in it.
	canReplaceChild = fileDeleteChild | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_ALL
)

// accounts are the ones allowed into a private folder.
type accounts struct {
	user, system, admins *windows.SID
}

func trustedAccounts() (accounts, error) {
	token, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return accounts{}, fmt.Errorf("find out who is running agentdeck: %w", err)
	}
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return accounts{}, fmt.Errorf("look up the SYSTEM account: %w", err)
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return accounts{}, fmt.Errorf("look up the Administrators group: %w", err)
	}
	return accounts{token.User.Sid, system, admins}, nil
}

func (a accounts) include(sid *windows.SID) bool {
	return sid.Equals(a.user) || sid.Equals(a.system) || sid.Equals(a.admins)
}

// descriptor gives full control to the three accounts, passes it on to
// everything inside, and takes nothing from the folder above.
func (a accounts) descriptor() (*windows.SECURITY_DESCRIPTOR, error) {
	return windows.SecurityDescriptorFromString(fmt.Sprintf(
		"O:%[1]sD:P(A;OICI;FA;;;%[1]s)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)", a.user))
}

// makePrivate sets the access list while creating the folder, so there is no
// moment at which others could open it. Go's own Mkdir ignores the mode here.
func makePrivate(dir string) error {
	who, err := trustedAccounts()
	if err != nil {
		return err
	}
	sd, err := who.descriptor()
	if err != nil {
		return fmt.Errorf("build the access list: %w", err)
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	return windows.CreateDirectory(name, &sa)
}

func verifyPrivate(dir string) error {
	who, err := trustedAccounts()
	if err != nil {
		return err
	}
	// Windows lets an account open a file it has rights on even when it can't
	// open the folder, so what is already inside counts as well.
	if err := refuseOthers(dir, who); err != nil {
		return err
	}
	acl, err := readAccess(dir)
	if err != nil {
		return err
	}
	if acl.isPrivateRoot(who) {
		return nil
	}

	// Nobody else has access now, but the folder above could still add some.
	sd, err := who.descriptor()
	if err != nil {
		return fmt.Errorf("build the access list: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("build the access list: %w", err)
	}
	err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	if err != nil {
		return fmt.Errorf("limit %s to your account: %w", dir, err)
	}
	if acl, err = readAccess(dir); err != nil {
		return err
	}
	if !acl.isPrivateRoot(who) {
		return fmt.Errorf("%s could not be limited to your account. Set %s to a folder on an NTFS drive", dir, homeVariable)
	}
	return refuseOthers(dir, who)
}

func refuseOthers(dir string, who accounts) error {
	return filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		var acl access
		if err == nil {
			acl, err = readAccess(path)
		}
		if errors.Is(err, fs.ErrNotExist) && path != dir {
			return nil // a temporary file that is gone again
		}
		if err != nil {
			return fmt.Errorf("check who can open %s: %w", path, err)
		}
		other, found := acl.firstOther(who)
		switch {
		case !found:
			return nil
		case path == dir:
			return fmt.Errorf("%s can also be opened by %s. Copy your settings out of it, check them, delete the folder and start agentdeck again. It then makes a private one", path, other)
		default:
			return fmt.Errorf("%s can also be opened by %s. Check what is in it, then delete it and make it again in the same folder", path, other)
		}
	})
}

// access is who may do what with one file or folder.
type access struct {
	owner     *windows.SID
	entries   []entry
	open      bool // there is no list at all, which means everyone
	protected bool // takes nothing from the folder above
}

type entry struct {
	sid   *windows.SID // nil for a kind of entry this program does not know
	mask  windows.ACCESS_MASK
	flags uint8
}

// readAccess looks at path itself, not at what a link points to.
func readAccess(path string) (access, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return access{}, err
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	const flags = windows.FILE_FLAG_BACKUP_SEMANTICS | windows.FILE_FLAG_OPEN_REPARSE_POINT
	h, err := windows.CreateFile(name, windows.READ_CONTROL, share, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return access{}, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	defer windows.CloseHandle(h)

	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return access{}, fmt.Errorf("read the access list of %s: %w", path, err)
	}
	return parseAccess(sd)
}

func parseAccess(sd *windows.SECURITY_DESCRIPTOR) (access, error) {
	control, _, err := sd.Control()
	if err != nil {
		return access{}, fmt.Errorf("read the access list: %w", err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return access{}, fmt.Errorf("read the owner: %w", err)
	}
	a := access{owner: owner, protected: control&windows.SE_DACL_PROTECTED != 0}
	dacl, _, err := sd.DACL()
	if errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) || err == nil && dacl == nil {
		a.open = true
		return a, nil
	}
	if err != nil {
		return access{}, fmt.Errorf("read the access list: %w", err)
	}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return access{}, fmt.Errorf("read the access list: %w", err)
		}
		switch ace.Header.AceType {
		case windows.ACCESS_ALLOWED_ACE_TYPE:
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			a.entries = append(a.entries, entry{sid, ace.Mask, ace.Header.AceFlags})
		case windows.ACCESS_DENIED_ACE_TYPE: // only takes access away
		default:
			a.entries = append(a.entries, entry{mask: ace.Mask, flags: ace.Header.AceFlags})
		}
	}
	return a, nil
}

// firstOther names someone outside the trusted accounts who has any access at
// all, or who owns the file and could give it to themselves.
func (a access) firstOther(who accounts) (name string, found bool) {
	if a.open {
		return "everyone", true
	}
	if !who.include(a.owner) {
		return accountName(a.owner), true
	}
	for _, e := range a.entries {
		if e.sid == nil {
			return "an account agentdeck can't identify", true
		}
		if !who.include(e.sid) {
			return accountName(e.sid), true
		}
	}
	return "", false
}

// isPrivateRoot reports whether the folder has the list that descriptor makes,
// as far as the user's own access is concerned.
func (a access) isPrivateRoot(who accounts) bool {
	if !a.protected || a.open {
		return false
	}
	for _, e := range a.entries {
		if e.sid != nil && e.sid.Equals(who.user) && e.mask == fullControl && e.flags == inheritable {
			return true
		}
	}
	return false
}

// othersMay reports whether anyone outside the trusted accounts and Windows
// itself has one of these rights on the file.
func (a access) othersMay(who accounts, rights windows.ACCESS_MASK) bool {
	trusted := func(sid *windows.SID) bool {
		return sid != nil && (who.include(sid) || sid.String() == trustedInstaller)
	}
	if a.open || !trusted(a.owner) {
		return true
	}
	for _, e := range a.entries {
		if e.flags&windows.INHERIT_ONLY_ACE == 0 && e.mask&rights != 0 && !trusted(e.sid) {
			return true
		}
	}
	return false
}

// trustedInstaller is the service that owns Windows' own files. Its id is the
// same on every computer.
const trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

func accountName(sid *windows.SID) string {
	name, domain, _, err := sid.LookupAccount("")
	if err != nil {
		return "the account " + sid.String()
	}
	if domain != "" {
		name = domain + `\` + name
	}
	return name
}

func checkLinkOwner(link, parent string) error {
	who, err := trustedAccounts()
	if err != nil {
		return err
	}
	for path, rights := range map[string]windows.ACCESS_MASK{link: canRedirect, parent: canReplaceChild} {
		acl, err := readAccess(path)
		if err != nil {
			return fmt.Errorf("check who can change %s: %w", path, err)
		}
		if acl.othersMay(who, rights) {
			return errRedirectable(link)
		}
	}
	return nil
}

// replaceFile retries for a moment, because a virus scanner or a reader that
// has the old file open makes the rename fail.
func replaceFile(from, to string) error {
	const tries = 20
	for i := 1; ; i++ {
		err := os.Rename(from, to)
		busy := errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
		if !busy || i == tries {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}
