package hookclient

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agentdeck/internal/local"
	"agentdeck/internal/wire"
)

// approver is a companion that allows everything.
type approver struct{ asked chan wire.Event }

func (approver) Event(wire.Event) {}
func (approver) Status() any      { return struct{}{} }

func (a approver) Ask(event wire.Event, answer func(wire.Decision)) func() {
	a.asked <- event
	answer(wire.Allow)
	return nil
}

// TestWithTheRealServer makes sure that both ends of the socket agree.
func TestWithTheRealServer(t *testing.T) {
	folder, err := os.MkdirTemp("", "deck") // a socket path must stay near 100 characters
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	home := filepath.Join(folder, "h")
	env := func(name string) string {
		if name == "AGENTDECK_HOME" {
			return home
		}
		return ""
	}
	dial := companionDialer(env)
	if answers(dial, time.Second) {
		t.Error("something answers before the server runs")
	}

	ctx, cancel := context.WithCancel(context.Background())
	companion := approver{make(chan wire.Event, 1)}
	served := make(chan error, 1)
	go func() { served <- local.Serve(ctx, home, companion) }()
	for tries := 0; !answers(dial, time.Second); tries++ {
		if tries == 100 {
			t.Fatal("the server does not answer the status question")
		}
		time.Sleep(20 * time.Millisecond)
	}

	var out bytes.Buffer
	Main([]string{"-wait", "10", "codex"}, bytes.NewReader(hookInput(t, askInput)), &out, env)
	if out.String() != allowOutput {
		t.Errorf("printed %q", out.String())
	}
	if event := <-companion.asked; event.Request.Detail != "npm test" {
		t.Errorf("the server got %+v", event.Request)
	}

	cancel()
	if err := <-served; err != nil {
		t.Error(err)
	}
	if answers(dial, time.Second) {
		t.Error("something answers after the server ended")
	}
}

func (approver) Stop() {}
