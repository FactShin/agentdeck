package engine

import (
	"testing"
	"time"

	"agentdeck/internal/wire"
)

// askFrom sends a request of a subagent of session 1.
func (r *rig) askFrom(agent string, request int) []Effect {
	ev := event(1, wire.KindAsk)
	ev.Agent = agent
	ev.Request.ID = requestID(request)
	ev.Fingerprint = "fp-" + agent
	return r.Event(r.now, hub, ev)
}

func TestSubagentRequestsOutliveATurn(t *testing.T) {
	// Selecting the key looks at a finished turn, which makes it idle.
	for kind, after := range map[wire.Kind]string{wire.KindPrompt: "w-----", wire.KindDone: "i-----"} {
		t.Run(string(kind), func(t *testing.T) {
			r := newRig(t)
			r.want(r.askFrom("", 1))
			r.want(r.askFrom("sub1", 2))
			r.want(r.send(1, kind), noDecision(1))
			r.wantStates("a-----")

			r.tap("a1")
			r.Shown(r.now, r.tag())
			r.wait(time.Second)
			r.want(r.tap("c2"), allowed(2))
			r.wantStates(after)
		})
	}
	for _, kind := range []wire.Kind{wire.KindError, wire.KindInterrupted, wire.KindEnd} {
		r := newRig(t)
		r.askFrom("sub1", 2)
		r.want(r.send(1, kind), noDecision(2))
	}
}

func TestSubagentPromptOnTheScreenAndTurns(t *testing.T) {
	r := newRig(t)
	r.askFrom("sub1", 2)
	r.want(r.Pad(r.now, PadStatus{}), noDecision(2))
	r.send(1, wire.KindPrompt)
	r.wantStates("s-----")
	r.send(1, wire.KindDone)
	r.wantStates("d-----")
}

func TestQuietWorkingSessions(t *testing.T) {
	alive := func(o *Options) { o.Alive = func(int) bool { return true } }
	remote := event(3, wire.KindWorking)
	noProcess := event(2, wire.KindWorking)
	noProcess.Tool, noProcess.PID = wire.Codex, 0

	r := newRig(t, alive)
	r.send(1, wire.KindWorking)
	r.Event(r.now, hub, noProcess)
	r.Event(r.now, laptop, remote)
	r.wantStates("www---")
	r.wait(3*time.Hour - time.Second)
	r.Tick(r.now)
	r.wantStates("www---")
	r.wait(time.Second)
	r.Tick(r.now)
	r.wantStates("w-----")
}

func TestRequestFromAnotherFolder(t *testing.T) {
	const home, other = "/home/you/code/web-shop", "/home/you/code/api"
	send := func(r *rig, kind wire.Kind, cwd string) {
		ev := event(1, kind)
		ev.Tool, ev.Cwd = wire.Codex, cwd
		r.Event(r.now, hub, ev)
	}
	for _, c := range []struct {
		name   string
		before func(*rig)
		cwd    string
		want   string
	}{
		{"same folder", func(r *rig) { send(r, wire.KindPrompt, home) }, home, "go test ./..."},
		{"same folder with a slash", func(r *rig) { send(r, wire.KindPrompt, home) }, home + "/", "go test ./..."},
		{"other folder", func(r *rig) { send(r, wire.KindPrompt, home) }, other, "In " + other + ":\ngo test ./..."},
		{"unknown", func(r *rig) { send(r, wire.KindPrompt, home) }, "", "go test ./..."},
		{"a command came first", func(r *rig) {
			send(r, wire.KindWorking, other)
			send(r, wire.KindPrompt, home)
		}, other, "In " + other + ":\ngo test ./..."},
		{"after a restart", func(r *rig) {
			r.Restore(r.now, []Saved{{Ref: SessionRef{Tool: wire.Codex, ID: sessionID(1)}, Folder: "web-shop", Key: 1}})
			send(r, wire.KindWorking, other)
		}, other, "In " + other + ":\ngo test ./..."},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			c.before(r)
			send(r, wire.KindAsk, c.cwd)
			r.tap("a1")
			got := r.View(r.now).Showing
			if got.Request.Detail != c.want || got.Session.Folder != "web-shop" {
				t.Errorf("folder %q, detail %q, want %q", got.Session.Folder, got.Request.Detail, c.want)
			}
		})
	}
}
