//go:build !windows

package install

import (
	"os"
	"syscall"
)

// copyAccess gives a new file the owner, group and mode of an existing one.
func copyAccess(from, to string) error {
	old, err := os.Stat(from)
	if err != nil {
		return err
	}
	created, err := os.Stat(to)
	if err != nil {
		return err
	}
	want, okWant := old.Sys().(*syscall.Stat_t)
	have, okHave := created.Sys().(*syscall.Stat_t)
	if okWant && okHave && (want.Uid != have.Uid || want.Gid != have.Gid) {
		if err := os.Chown(to, int(want.Uid), int(want.Gid)); err != nil {
			return err
		}
	}
	return os.Chmod(to, old.Mode().Perm())
}
