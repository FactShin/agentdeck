package engine

import (
	"strings"
	"testing"
	"time"
)

func TestNewRefuses(t *testing.T) {
	for _, tt := range []struct {
		name    string
		control Control
		gesture Gesture
		change  func(*Options)
		want    string // part of the error
	}{
		{name: "unknown control", control: "c9", want: "no such control"},
		{name: "unknown action", control: "c2", gesture: Gesture{Tap: "aprove"}, want: `"aprove"`},
		{name: "unknown hold action", control: "c2", gesture: Gesture{Hold: "Approve"}, want: "hold"},
		{name: "unknown key", control: "c2", gesture: Gesture{Tap: "key:Return"}, want: "unknown key"},
		{name: "no key", control: "c2", gesture: Gesture{Tap: "key:"}, want: "unknown key"},
		{name: "modifier alone", control: "c2", gesture: Gesture{Tap: "key:Shift"}, want: "unknown key"},
		{name: "unknown modifier", control: "c2", gesture: Gesture{Tap: "key:Meta+K"}, want: "unknown modifier"},
		{name: "function key that does not exist", control: "c2", gesture: Gesture{Tap: "key:F25"}, want: "unknown key"},
		{name: "tap on an agent key", control: "a1", gesture: Gesture{Tap: "approve"}, want: "always selects"},
		{name: "waiting tap on an agent key", control: "a1", gesture: Gesture{TapWaiting: "approve"}, want: "always selects"},
		{name: "double on a command key", control: "c2", gesture: Gesture{Double: "approve"}, want: "only agent keys"},
		{name: "approve while held", control: "c2", gesture: Gesture{WhileHeld: "approve"}, want: "only a key combination"},
		{name: "while held and tap", control: "c5", gesture: Gesture{WhileHeld: "key:F13", Tap: "approve"}, want: "can't also"},
		{name: "while held and hold", control: "c5", gesture: Gesture{WhileHeld: "key:F13", Hold: "approve"}, want: "can't also"},
		{name: "holding a turn", control: "kl", gesture: Gesture{Hold: "decline"}, want: "can't be held"},
		{name: "approve by turning", control: "kl", gesture: Gesture{Tap: "approve"}, want: "by accident"},
		{name: "approve by turning while waiting", control: "kr", gesture: Gesture{TapWaiting: "approve"}, want: "by accident"},
		{name: "no hold time", control: "c2", gesture: Gesture{Hold: "approve"},
			change: func(o *Options) { o.HoldAfter = 0 }, want: "hold time"},
		{name: "no double press time", control: "a1", gesture: Gesture{Double: "focus_window"},
			change: func(o *Options) { o.DoubleWithin = 0 }, want: "double press time"},
		{name: "negative time", control: "c2",
			change: func(o *Options) { o.ForgetAfter = -time.Second }, want: "negative"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o := defaults()
			o.Controls = map[Control]Gesture{tt.control: tt.gesture}
			if tt.change != nil {
				tt.change(&o)
			}
			_, err := New(o)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %v, want one with %q", err, tt.want)
			}
		})
	}
}

func TestNewAccepts(t *testing.T) {
	if _, err := New(Options{}); err != nil {
		t.Errorf("empty options: %v", err)
	}
	o := defaults()
	o.Controls = map[Control]Gesture{
		"a6": {Tap: "none", Double: "new_session", Hold: "key:Ctrl+Alt+Win+F24"},
		"c1": {Tap: "none", Hold: "none", WhileHeld: "key:Cmd+K"},
		"kl": {Tap: "decline", TapWaiting: "none"},
	}
	if _, err := New(o); err != nil {
		t.Error(err)
	}
}

func TestTapWaitingNone(t *testing.T) {
	r := newRig(t, func(o *Options) {
		o.Controls["kl"] = Gesture{Tap: "key:PageUp", TapWaiting: "none"}
	})
	r.send(1, "screen_wait")
	r.tap("a1")
	r.want(r.Input(r.now, Input{Control: "kl", Kind: Turn, Steps: 1}))
}
