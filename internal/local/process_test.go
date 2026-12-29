package local

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

// These tests need a real second process, because Windows reports a killed
// process differently from a closed connection. The test program starts itself
// again with this variable set.
const roleVariable = "AGENTDECK_TEST_ROLE"

func TestMain(m *testing.M) {
	home := os.Getenv(HomeVariable)
	switch os.Getenv(roleVariable) {
	case "":
		os.Exit(m.Run())
	case "companion":
		fmt.Println(Serve(context.Background(), home, newFakeHandler()))
	case "hook":
		path, err := SocketPath(home)
		if err != nil {
			break
		}
		conn, err := net.Dial("unix", path)
		if err != nil {
			break
		}
		line, _ := wire.Encode(ask(1))
		conn.Write(line)
		time.Sleep(time.Minute) // wait to be killed
	}
	os.Exit(1)
}

func startSelf(t *testing.T, role, home string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self)
	cmd.Env = append(os.Environ(), roleVariable+"="+role, HomeVariable+"="+home)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	return cmd
}

func kill(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
}

func TestHookKilled(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	start(t, newServer(h), home)
	hook := startSelf(t, "hook", home)
	a := receive(t, "the request", h.asks)
	kill(t, hook)
	receive(t, "gone", a.left)
	a.answer(wire.Allow)
}

func TestCrash(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	other := startSelf(t, "companion", home)
	waitFor(t, "the other companion", func() bool {
		_, err := Status(context.Background(), home)
		return err == nil
	})
	refuseSecond(t, home)

	conn := dial(t, home)
	write(t, conn, ask(1))
	kill(t, other)
	wantClosed(t, conn)

	start(t, newServer(h), home)
	write(t, dial(t, home), event(1))
	receive(t, "an event", h.events)
}
