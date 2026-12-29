package local

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(homeVariable, filepath.Join(dir, "a", "..", "b"))
	if got, err := Home(); err != nil || got != filepath.Join(dir, "b") {
		t.Errorf("got %q, %v", got, err)
	}
	t.Setenv(homeVariable, filepath.Join("some", "folder"))
	if got, err := Home(); err == nil {
		t.Errorf("a relative path gave %q", got)
	}

	t.Setenv(homeVariable, "")
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	if got, err := Home(); err != nil || got != filepath.Join(dir, ".agentdeck") {
		t.Errorf("got %q, %v", got, err)
	}
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if got, err := Home(); err == nil {
		t.Errorf("without a home folder got %q", got)
	}
}

func TestEnsurePrivate(t *testing.T) {
	home := filepath.Join(t.TempDir(), "new", "h")
	for range 2 {
		if err := EnsurePrivate(home); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(home, "file")
	if err := WritePrivate(file, nil); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivate(file); err == nil || !strings.Contains(err.Error(), "is a file") {
		t.Errorf("a file was accepted: %v", err)
	}
	if err := EnsurePrivate("h"); err == nil {
		t.Error("a relative path was accepted")
	}
}

func TestEnsurePrivateAtTheSameTime(t *testing.T) {
	home := filepath.Join(t.TempDir(), "h")
	var all sync.WaitGroup
	for range 10 {
		all.Go(func() {
			if err := EnsurePrivate(home); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
}

func TestWritePrivate(t *testing.T) {
	home := filepath.Join(t.TempDir(), "h")
	if err := EnsurePrivate(home); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "state.json")
	for _, text := range []string{"first and longer", "second"} {
		if err := WritePrivate(path, []byte(text)); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, path); got != text {
			t.Errorf("got %q, want %q", got, text)
		}
	}

	// Writers and readers at the same time always see one whole version.
	var all sync.WaitGroup
	for i := range 5 {
		text := strings.Repeat(fmt.Sprint(i), 5000)
		all.Go(func() {
			if err := WritePrivate(path, []byte(text)); err != nil {
				t.Error(err)
			}
		})
		all.Go(func() {
			got, err := os.ReadFile(path)
			if err == nil && string(got) != "second" && string(got) != strings.Repeat(string(got[:1]), 5000) {
				t.Errorf("read %d mixed bytes", len(got))
			}
		})
	}
	all.Wait()

	if err := WritePrivate(filepath.Join(home, "missing", "x"), nil); err == nil {
		t.Error("wrote into a folder that does not exist")
	}
	files, err := os.ReadDir(home)
	if err != nil || len(files) != 1 {
		t.Errorf("temporary files stayed behind: %v, %v", files, err)
	}
}
