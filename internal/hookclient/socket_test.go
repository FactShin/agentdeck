package hookclient

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"agentdeck/internal/local"
)

// listen opens the companion's socket in a new private folder.
func listen(t *testing.T) (home string, listener *net.UnixListener) {
	t.Helper()
	folder, err := os.MkdirTemp("", "deck") // a socket path must stay near 100 characters
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(folder) })
	home = filepath.Join(folder, "h")
	if err := local.EnsurePrivate(home); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err = net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(home, "run", "hook.sock"), Net: "unix"})
	if err != nil {
		t.Skipf("no Unix sockets here: %v", err)
	}
	t.Cleanup(func() { listener.Close() })
	// A hook that never comes must not leave a test waiting.
	if err := listener.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return home, listener
}

func homeAt(dir string) func(string) string {
	return func(name string) string {
		if name == "AGENTDECK_HOME" {
			return dir
		}
		return ""
	}
}

// Someone who can write to the folder could put a companion of their own there.
func TestRefusesAFolderThatOthersCanOpen(t *testing.T) {
	home, _ := listen(t)
	dial := companionDialer(homeAt(home))
	conn, err := dial(context.Background())
	if err != nil {
		t.Fatalf("a private folder was refused: %v", err)
	}
	conn.Close()

	if runtime.GOOS == "windows" {
		out, err := exec.Command("icacls", home, "/grant", "*S-1-1-0:(OI)(CI)F").CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	} else if err := os.Chmod(home, 0o777); err != nil {
		t.Fatal(err)
	}
	if conn, err := dial(context.Background()); err == nil {
		conn.Close()
		t.Error("a folder that everyone can write to was accepted")
	}
}

func TestDoesNotCreateTheFolder(t *testing.T) {
	home := filepath.Join(t.TempDir(), "h")
	dial := companionDialer(homeAt(home))
	if _, err := dial(context.Background()); err == nil {
		t.Error("connected to nothing")
	}
	if _, err := os.Lstat(home); err == nil {
		t.Error("the hook created the folder")
	}
}
