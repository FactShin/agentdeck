package desktop

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"

	"agentdeck/internal/engine"
	"golang.org/x/sys/windows"
)

// Focuser brings the window of a session to the front.
//
// Windows only lets a background program do that right after the user pressed
// a key meant for it. So the companion registers a key combination, and the
// pad types it: call Request, then send Chord to the pad.
type Focuser struct {
	chord      Chord
	registered bool
	thread     uint32
	done       chan struct{}

	raise func(windows.HWND) error
	now   func() time.Time

	mu     sync.Mutex
	target windows.HWND
	until  time.Time
}

const (
	hotkeyID     = 1
	focusPending = time.Second // how long a request waits for the key
)

// NewFocuser registers the key combination. The Focuser works even when the
// error is not nil: Chord is then empty and Request tries to raise the window
// by itself, which Windows usually refuses by only flashing the taskbar.
func NewFocuser(chord Chord) (*Focuser, error) {
	f := &Focuser{chord: chord, raise: raiseWindow, now: time.Now, done: make(chan struct{})}
	ready := make(chan error)
	go f.run(ready)
	if err := <-ready; err != nil {
		return f, fmt.Errorf("a double press may only flash the taskbar button: %w", err)
	}
	return f, nil
}

// run owns the key combination, which belongs to the thread that registered it.
func (f *Focuser) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(f.done)
	if err := f.chord.check(); err != nil {
		ready <- err
		return
	}
	r, _, err := procRegisterHotKey.Call(0, hotkeyID, uintptr(f.chord.Mods|modNoRepeat), uintptr(f.chord.Key))
	if r == 0 {
		if errors.Is(err, windows.ERROR_HOTKEY_ALREADY_REGISTERED) {
			err = errors.New("another program uses it. Close that program and restart agentdeck")
		}
		ready <- fmt.Errorf("register %s: %w", f.chord, err)
		return
	}
	defer procUnregisterHotKey.Call(0, hotkeyID)
	f.thread = windows.GetCurrentThreadId()
	f.registered = true
	ready <- nil
	runMessages(func(m message) {
		if m.id == wmHotkey && m.wParam == hotkeyID {
			f.pressed()
		}
	})
}

// Chord is the key combination to send to the pad after Request, such as
// "Ctrl+Alt+Shift+F24". It is empty if there is none to send.
func (f *Focuser) Chord() string {
	if !f.registered {
		return ""
	}
	return f.chord.String()
}

// Request remembers the session's window for one second. The window comes to
// the front when the key combination arrives in that time. An error means that
// there is nothing to wait for.
func (f *Focuser) Request(session engine.SessionInfo) error {
	if session.Ref.Machine != "" {
		return errors.New("that session runs on another computer")
	}
	found := findWindows([][]uint32{sessionProcesses(session)})[0]
	if len(found) == 0 {
		return errors.New("can't find the window of that session")
	}
	// With several to choose from, the topmost is the one used last.
	target := found[0]
	if !f.registered {
		return f.raise(target)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.target, f.until = target, f.now().Add(focusPending)
	return nil
}

// pressed runs inside the hotkey message, which is what gives this process the
// right to change the foreground window.
func (f *Focuser) pressed() {
	f.mu.Lock()
	target, until := f.target, f.until
	f.target = 0
	f.mu.Unlock()
	if target == 0 || f.now().After(until) {
		return
	}
	// If Windows refuses, it flashes the taskbar button, and the user sees that.
	_ = f.raise(target)
}

// Close gives the key combination back.
func (f *Focuser) Close() {
	if f.registered {
		procPostThreadMessage.Call(uintptr(f.thread), wmQuit, 0, 0)
	}
	<-f.done
}

func raiseWindow(w windows.HWND) error {
	if minimized, _, _ := procIsIconic.Call(uintptr(w)); minimized != 0 {
		// The plain call would wait for the other program.
		procShowWindowAsync.Call(uintptr(w), windows.SW_RESTORE)
	}
	if ok, _, _ := procSetForegroundWindow.Call(uintptr(w)); ok == 0 {
		return errors.New("Windows did not let agentdeck bring the window forward")
	}
	return nil
}
