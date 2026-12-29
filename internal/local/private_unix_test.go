//go:build unix

package local

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func modeOf(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestModes(t *testing.T) {
	home := filepath.Join(t.TempDir(), "h")
	if err := EnsurePrivate(home); err != nil {
		t.Fatal(err)
	}
	if got := modeOf(t, home); got != 0o700 {
		t.Errorf("the folder has mode %04o", got)
	}
	file := filepath.Join(home, "state.json")
	if err := WritePrivate(file, nil); err != nil {
		t.Fatal(err)
	}
	if got := modeOf(t, file); got != 0o600 {
		t.Errorf("the file has mode %04o", got)
	}

	for _, mode := range []fs.FileMode{0o755, 0o750, 0o701, 0o500} {
		if err := os.Chmod(home, mode); err != nil {
			t.Fatal(err)
		}
		if err := EnsurePrivate(home); err == nil || !strings.Contains(err.Error(), "chmod 700") {
			t.Errorf("mode %04o: %v", mode, err)
		}
	}
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestLinks(t *testing.T) {
	base := filepath.Join(t.TempDir(), "h")
	real := filepath.Join(base, "real")
	for _, dir := range []string{base, real} {
		if err := EnsurePrivate(dir); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink("real", link); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivate(link); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Errorf("a link as the folder itself: %v", err)
	}
	if err := EnsurePrivate(filepath.Join(link, "h")); err != nil {
		t.Errorf("a link that only this user can change: %v", err)
	}

	if err := os.Chmod(base, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivate(filepath.Join(link, "h")); err == nil || !strings.Contains(err.Error(), "is a link that someone else") {
		t.Errorf("a link that others can replace: %v", err)
	}
	if err := os.Chmod(base, 0o777|fs.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivate(filepath.Join(link, "h")); err != nil {
		t.Errorf("a link in a folder with the sticky bit: %v", err)
	}
}

func TestLinkLoop(t *testing.T) {
	link := filepath.Join(t.TempDir(), "loop")
	if err := os.Symlink("loop", link); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivate(filepath.Join(link, "h")); err == nil {
		t.Error("a link to itself was accepted")
	}
}
