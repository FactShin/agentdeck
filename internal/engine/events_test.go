package engine

import (
	"testing"
	"time"

	"agentdeck/internal/wire"
)

func TestSessionStates(t *testing.T) {
	for _, tt := range []struct {
		name  string
		kinds []wire.Kind
		want  State
	}{
		{"start", []wire.Kind{wire.KindStart}, StateIdle},
		{"compaction while working", []wire.Kind{wire.KindStart, wire.KindPrompt, wire.KindStart}, StateWorking},
		{"compaction when done", []wire.Kind{wire.KindStart, wire.KindDone, wire.KindStart}, StateDone},
		{"working", []wire.Kind{wire.KindStart, wire.KindWorking}, StateWorking},
		{"prompt", []wire.Kind{wire.KindStart, wire.KindPrompt}, StateWorking},
		{"tool finished", []wire.Kind{wire.KindStart, wire.KindResolved}, StateWorking},
		{"ask", []wire.Kind{wire.KindStart, wire.KindAsk}, StateAsking},
		{"working while asking", []wire.Kind{wire.KindAsk, wire.KindWorking}, StateAsking},
		{"notice while asking", []wire.Kind{wire.KindAsk, wire.KindScreenWait}, StateAsking},
		{"notice", []wire.Kind{wire.KindWorking, wire.KindScreenWait}, StateScreen},
		{"working after a notice", []wire.Kind{wire.KindScreenWait, wire.KindWorking}, StateWorking},
		{"done", []wire.Kind{wire.KindWorking, wire.KindDone}, StateDone},
		{"error", []wire.Kind{wire.KindWorking, wire.KindError}, StateError},
		{"interrupted", []wire.Kind{wire.KindWorking, wire.KindInterrupted}, StateIdle},
		{"done after a notice", []wire.Kind{wire.KindScreenWait, wire.KindDone}, StateDone},
		{"end", []wire.Kind{wire.KindWorking, wire.KindEnd}, StateNone},
		{"end of an unknown session", []wire.Kind{wire.KindEnd}, StateNone},
		{"late hook after the end", []wire.Kind{wire.KindStart, wire.KindEnd, wire.KindResolved}, StateNone},
		{"resumed after the end", []wire.Kind{wire.KindStart, wire.KindEnd, wire.KindStart}, StateIdle},
		{"first seen while working", []wire.Kind{wire.KindModelOK}, StateWorking},
		{"model failed, not yet an error", []wire.Kind{wire.KindWorking, wire.KindModelFailed}, StateWorking},
		{"model works again after an error", []wire.Kind{wire.KindError, wire.KindModelOK}, StateWorking},
		{"model call in an idle session", []wire.Kind{wire.KindStart, wire.KindModelOK}, StateIdle},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			r.send(1, tt.kinds...)
			if got := r.View(r.now).Keys[0].State; got != tt.want {
				t.Errorf("state %c, want %c", got, tt.want)
			}
		})
	}
}

// A prompt and the end of a turn leave subagents alone, see turns_test.go.
func TestStoppingClosesEveryRequest(t *testing.T) {
	for kind, state := range map[wire.Kind]string{
		wire.KindError:       "e-----",
		wire.KindInterrupted: "i-----",
		wire.KindEnd:         "------",
	} {
		t.Run(string(kind), func(t *testing.T) {
			r := newRig(t)
			r.ask(1, 1)
			sub := event(1, wire.KindAsk)
			sub.Agent = "sub1"
			sub.Request.ID = requestID(2)
			r.want(r.Event(r.now, hub, sub))
			r.wantStates("a-----")

			r.want(r.send(1, kind), noDecision(1), noDecision(2))
			r.wantStates(state)
			r.want(r.Close(r.now))
		})
	}
}

func TestResolvedClosesTheSameCall(t *testing.T) {
	resolved := func(fp string) wire.Event {
		ev := event(1, wire.KindResolved)
		ev.Fingerprint = fp
		return ev
	}

	t.Run("held", func(t *testing.T) {
		r := newRig(t)
		r.ask(1, 1)
		r.ask(1, 2)
		r.want(r.Event(r.now, hub, resolved("fp9")))
		r.want(r.Event(r.now, hub, resolved("")))
		r.want(r.Event(r.now, hub, resolved("fp2")), noDecision(2))
		r.wantStates("a-----")
		r.want(r.Event(r.now, hub, resolved("fp1")), noDecision(1))
		r.wantStates("w-----")
	})

	t.Run("on the screen", func(t *testing.T) {
		r := newRig(t)
		r.ask(1, 1)
		r.want(r.Pad(r.now, PadStatus{}), noDecision(1))
		r.wantStates("s-----")
		r.send(1, wire.KindWorking)
		r.Event(r.now, hub, resolved("fp9"))
		r.wantStates("s-----")
		r.Event(r.now, hub, resolved("fp1"))
		r.wantStates("w-----")
	})

	t.Run("equal calls close one at a time", func(t *testing.T) {
		r := newRig(t)
		first, second := event(1, wire.KindAsk), event(1, wire.KindAsk)
		second.Request.ID = requestID(2)
		first.Request.Answerable = false
		r.want(r.Event(r.now, hub, first), noDecision(1))
		r.want(r.Event(r.now, hub, second))
		r.want(r.Event(r.now, hub, resolved("fp1")))
		r.wantStates("a-----")
		r.want(r.Event(r.now, hub, resolved("fp1")), noDecision(2))
		r.wantStates("w-----")
	})

	// by returns an event of one agent about the same command as all others.
	by := func(agent string, kind wire.Kind, request int) wire.Event {
		ev := event(1, kind)
		ev.Agent, ev.Fingerprint = agent, "fp"
		if ev.Request != nil {
			ev.Request.ID = requestID(request)
		}
		return ev
	}

	t.Run("equal calls of several agents", func(t *testing.T) {
		r := newRig(t)
		r.Event(r.now, hub, by("sub1", wire.KindAsk, 1))
		r.Event(r.now, hub, by("", wire.KindAsk, 2))
		r.Event(r.now, hub, by("sub2", wire.KindAsk, 3))
		r.want(r.Event(r.now, hub, by("sub2", wire.KindResolved, 0)), noDecision(3))
		r.want(r.Event(r.now, hub, by("", wire.KindResolved, 0)), noDecision(2))
		r.want(r.Event(r.now, hub, by("sub2", wire.KindResolved, 0)))
		r.wantStates("a-----")
	})

	t.Run("an allowed call ends while another agent asks for the same", func(t *testing.T) {
		r := newRig(t)
		r.Event(r.now, hub, by("sub1", wire.KindAsk, 1))
		r.Event(r.now, hub, by("sub2", wire.KindAsk, 2))
		r.tap("a1")
		r.wait(MinShown)
		r.want(r.down("c2"), allowed(1))
		r.want(r.Event(r.now, hub, by("sub1", wire.KindResolved, 0)))
		r.wantStates("a-----")

		r.want(r.Pad(r.now, PadStatus{}), noDecision(2))
		r.Event(r.now, hub, by("sub1", wire.KindResolved, 0))
		r.wantStates("s-----")
		r.Event(r.now, hub, by("sub2", wire.KindResolved, 0))
		r.wantStates("w-----")
	})

	t.Run("only one of the two names the agent", func(t *testing.T) {
		for _, agents := range [][2]string{{"", "sub1"}, {"sub1", ""}} {
			r := newRig(t)
			r.Event(r.now, hub, by(agents[0], wire.KindAsk, 1))
			r.want(r.Event(r.now, hub, by(agents[1], wire.KindResolved, 0)), noDecision(1))
			r.wantStates("w-----")
		}
	})

	t.Run("a late result of an earlier equal call", func(t *testing.T) {
		at := func(ev wire.Event, at time.Time) wire.Event { ev.At = at; return ev }
		r := newRig(t)
		r.Event(r.now, hub, at(by("", wire.KindAsk, 1), start))
		r.want(r.Event(r.now, hub, at(by("", wire.KindResolved, 0), start.Add(-time.Second))))
		r.wantStates("a-----")
		r.want(r.Event(r.now, hub, at(by("", wire.KindResolved, 0), start)), noDecision(1))
	})

	t.Run("of another session", func(t *testing.T) {
		r := newRig(t)
		r.ask(1, 1)
		ev := event(2, wire.KindResolved)
		ev.Fingerprint = "fp1"
		r.want(r.Event(r.now, hub, ev))
		r.wantStates("aw----")
	})
}

// A question of the main agent stays amber while a background agent works on.
func TestOtherAgentsDoNotClearAWait(t *testing.T) {
	r := newRig(t)
	r.send(1, wire.KindScreenWait)
	sub := event(1, wire.KindWorking)
	sub.Agent = "sub1"
	r.Event(r.now, hub, sub)
	r.wantStates("s-----")
	r.send(1, wire.KindWorking)
	r.wantStates("w-----")
}

func TestReminderAboutAnOpenRequest(t *testing.T) {
	r := newRig(t)
	sub := event(1, wire.KindAsk)
	sub.Agent = "sub1"
	sub.Request.Answerable = false
	r.Event(r.now, hub, sub)
	r.send(1, wire.KindScreenWait) // a notification does not name the agent

	sub = event(1, wire.KindResolved)
	sub.Agent = "sub1"
	sub.Fingerprint = "fp1"
	r.Event(r.now, hub, sub)
	r.wantStates("w-----")
}

func TestQuestionWhileARequestIsOpen(t *testing.T) {
	r := newRig(t)
	sub := event(1, wire.KindAsk)
	sub.Agent = "sub1"
	r.Event(r.now, hub, sub)
	question := event(1, wire.KindScreenWait)
	question.Fingerprint = "fp-question"
	r.Event(r.now, hub, question)
	r.wantStates("a-----")

	done := event(1, wire.KindResolved)
	done.Agent = "sub1"
	done.Fingerprint = "fp1"
	r.want(r.Event(r.now, hub, done), noDecision(1))
	r.wantStates("s-----")
}

func TestModelFailure(t *testing.T) {
	t.Run("no retry", func(t *testing.T) {
		r := newRig(t)
		r.ask(1, 1)
		r.send(1, wire.KindModelFailed)
		r.wait(modelRetry - time.Millisecond)
		r.want(r.Tick(r.now))
		r.wantStates("a-----")
		r.wait(time.Millisecond)
		r.want(r.Tick(r.now), noDecision(1))
		r.wantStates("e-----")
	})
	for _, next := range []wire.Kind{wire.KindModelOK, wire.KindPrompt, wire.KindAsk} {
		t.Run("then "+string(next), func(t *testing.T) {
			r := newRig(t)
			r.send(1, wire.KindModelFailed, next)
			before := r.states()
			r.wait(modelRetry)
			r.Tick(r.now)
			r.wantStates(before)
		})
	}
	t.Run("a request of a subagent does not hide it", func(t *testing.T) {
		r := newRig(t)
		r.send(1, wire.KindModelFailed)
		sub := event(1, wire.KindAsk)
		sub.Agent = "sub1"
		r.want(r.Event(r.now, hub, sub))
		r.wait(modelRetry)
		r.want(r.Tick(r.now), noDecision(1))
		r.wantStates("e-----")
	})
	t.Run("another failure starts the time again", func(t *testing.T) {
		r := newRig(t)
		r.send(1, wire.KindModelFailed)
		r.wait(5 * time.Second)
		r.send(1, wire.KindModelFailed)
		r.wait(5 * time.Second)
		r.Tick(r.now)
		r.wantStates("w-----")
		r.wait(3 * time.Second)
		r.Tick(r.now)
		r.wantStates("e-----")
	})
}

func TestEventsOutOfOrder(t *testing.T) {
	send := func(r *rig, kind wire.Kind, at time.Time) []Effect {
		ev := event(1, kind)
		ev.At = at
		return r.Event(r.now, hub, ev)
	}

	t.Run("a late hook does not undo the end of a turn", func(t *testing.T) {
		for _, kind := range []wire.Kind{wire.KindWorking, wire.KindResolved, wire.KindScreenWait, wire.KindModelFailed} {
			r := newRig(t)
			send(r, wire.KindDone, start)
			send(r, kind, start.Add(-time.Second))
			r.wait(modelRetry)
			r.Tick(r.now)
			r.wantStates("d-----")
		}
	})
	t.Run("a late hook does not stop a running turn", func(t *testing.T) {
		for _, kind := range []wire.Kind{wire.KindWorking, wire.KindResolved, wire.KindScreenWait, wire.KindModelFailed} {
			r := newRig(t)
			send(r, wire.KindPrompt, start)
			send(r, kind, start.Add(-time.Second))
			r.wait(modelRetry)
			r.Tick(r.now)
			r.wantStates("w-----")
		}
	})
	t.Run("a late request is refused", func(t *testing.T) {
		r := newRig(t)
		send(r, wire.KindInterrupted, start)
		r.want(send(r, wire.KindAsk, start.Add(-time.Millisecond)), noDecision(1))
		r.wantStates("i-----")
		r.want(send(r, wire.KindAsk, start))
		r.wantStates("a-----")
	})
	t.Run("a late request of a running turn waits at the screen", func(t *testing.T) {
		r := newRig(t)
		send(r, wire.KindPrompt, start)
		r.want(send(r, wire.KindAsk, start.Add(-time.Millisecond)), noDecision(1))
		r.wantStates("s-----")
	})
	t.Run("a clock set back does not silence a session", func(t *testing.T) {
		r := newRig(t)
		send(r, wire.KindDone, start)
		send(r, wire.KindWorking, start.Add(-time.Hour))
		r.wantStates("w-----")
	})
	t.Run("a repeated result does not come back after a look", func(t *testing.T) {
		r := newRig(t)
		send(r, wire.KindDone, start)
		r.tap("a1")
		r.wantStates("i-----")
		send(r, wire.KindDone, start)
		r.wantStates("i-----")
		send(r, wire.KindDone, start.Add(time.Minute))
		r.wantStates("d-----")
	})
}

func TestSessionInfo(t *testing.T) {
	r := newRig(t)
	ev := event(1, wire.KindStart)
	ev.Cwd = "/home/you/code/web-shop/"
	r.Event(r.now, laptop, ev)
	ev.Kind, ev.Cwd = wire.KindWorking, "/home/you/code/web-shop/cmd"
	r.Event(r.now, laptop, ev)
	r.tap("a1")

	want := SessionInfo{
		Ref:    SessionRef{Machine: "laptop", Tool: wire.Claude, ID: sessionID(1)},
		Folder: "web-shop", Cwd: "/home/you/code/web-shop/", PID: 1001,
	}
	if got := r.View(r.now).Showing.Session; got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestFolderName(t *testing.T) {
	for path, want := range map[string]string{
		`C:\Users\you\web-shop`:  "web-shop",
		`C:\Users\you\web-shop\`: "web-shop",
		"/Users/you/notes-app":   "notes-app",
		"/":                      "",
		"":                       "",
		"api-server":             "api-server",
	} {
		if got := folderName(path); got != want {
			t.Errorf("folderName(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestForgetting(t *testing.T) {
	for _, tt := range []struct {
		kind wire.Kind
		kept bool
	}{
		{wire.KindStart, false}, {wire.KindDone, false}, {wire.KindError, false},
		{wire.KindScreenWait, false}, {wire.KindWorking, true},
	} {
		t.Run(string(tt.kind), func(t *testing.T) {
			r := newRig(t, func(o *Options) { o.Alive = func(int) bool { return true } })
			r.send(1, tt.kind)
			r.wait(3*time.Hour - time.Second)
			r.Tick(r.now)
			if r.keyOf(1) == 0 {
				t.Fatal("forgotten too early")
			}
			r.wait(time.Second)
			r.Tick(r.now)
			if kept := r.keyOf(1) != 0; kept != tt.kept {
				t.Errorf("kept = %v, want %v", kept, tt.kept)
			}
		})
	}
}

func TestDeadProcess(t *testing.T) {
	dead := map[int]bool{}
	checks := 0
	r := newRig(t, func(o *Options) {
		o.Alive = func(pid int) bool { checks++; return !dead[pid] }
	})
	r.ask(1, 1)
	r.Event(r.now, laptop, event(2, wire.KindWorking)) // same numbers, other computer
	noPID := event(3, wire.KindWorking)
	noPID.PID = 0
	r.Event(r.now, hub, noPID)
	r.Tick(r.now)
	if checks != 1 {
		t.Fatalf("%d checks, want only the one local process", checks)
	}

	dead[1001], dead[1002], dead[0] = true, true, true
	r.wait(aliveEvery - time.Millisecond)
	r.want(r.Tick(r.now))
	r.wait(time.Millisecond)
	r.want(r.Tick(r.now), noDecision(1))
	r.wantStates("-ww---")
}
