//go:build unix

package local

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

func makePrivate(dir string) error {
	return os.Mkdir(dir, 0o700)
}

func verifyPrivate(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("check %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s was replaced while agentdeck was checking it. Try again", dir)
	}
	if owner(info) != os.Geteuid() {
		return fmt.Errorf("%s belongs to another user. Set %s to a folder of your own", dir, HomeVariable)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		return fmt.Errorf("%s has access mode %04o and needs 0700, so that only you can open it. Run: chmod 700 '%s'", dir, mode, dir)
	}
	return nil
}

func owner(info fs.FileInfo) int {
	return int(info.Sys().(*syscall.Stat_t).Uid)
}

// checkLinkOwner reports whether only the current user and root could replace
// the link. Whoever can write to its folder can do that, unless the folder has
// the sticky bit.
func checkLinkOwner(link, parent string) error {
	for _, path := range []string{link, parent} {
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("check %s: %w", path, err)
		}
		if uid := owner(info); uid != 0 && uid != os.Geteuid() {
			return errRedirectable(link)
		}
		if info.IsDir() && info.Mode().Perm()&0o022 != 0 && info.Mode()&fs.ModeSticky == 0 {
			return errRedirectable(link)
		}
	}
	return nil
}

func replaceFile(from, to string) error { return os.Rename(from, to) }
