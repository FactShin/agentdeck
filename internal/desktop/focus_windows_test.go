package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"agentdeck/internal/engine"
	"golang.org/x/sys/windows"
)

// onHiddenDesktop runs f on a thread whose windows nobody sees. Listing
// windows there finds only the ones that f made.
func onHiddenDesktop(t *testing.T, f func()) {
	t.Helper()
	enter := hiddenDesktop(t)
	done := make(chan error)
	go func() {
		runtime.LockOSThread() // and never back, the thread stays on that desktop
		err := enter()
		if err == nil {
			f()
		}
		done <- err
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

const styleVisible = 0x10000000 // WS_VISIBLE

var procUnregisterClass = user32.NewProc("UnregisterClassW")

func openWindow(t *testing.T, class string, exStyle, style, owner uintptr) windows.HWND {
	t.Helper()
	name, err := windows.UTF16PtrFromString(class)
	if err != nil {
		t.Fatal(err)
	}
	w, _, err := procCreateWindowEx.Call(exStyle, uintptr(unsafe.Pointer(name)), 0, style, 0, 0, 50, 50, owner, 0, 0, 0)
	if w == 0 {
		t.Fatal(callErr(procCreateWindowEx, err))
	}
	return windows.HWND(w)
}

func closeWindow(w windows.HWND) { procDestroyWindow.Call(uintptr(w)) }

func session(pid int) engine.SessionInfo { return engine.SessionInfo{PID: pid} }

// childProcess starts a child without a window that stays until the test ends.
func childProcess(t *testing.T) int {
	t.Helper()
	report := filepath.Join(t.TempDir(), "report")
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), helperEnv+"="+report, helperWaitEnv+"=1m")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	readReport(t, report)
	return child.Process.Pid
}

func TestInFrontNeedsCertainty(t *testing.T) {
	child := childProcess(t)
	onHiddenDesktop(t, func() {
		main := openWindow(t, "Static", 0, stylePopup|styleVisible, 0)
		for _, exStyle := range []uintptr{exToolWindow, exNoActivate} {
			defer closeWindow(openWindow(t, "Static", exStyle, stylePopup|styleVisible, 0))
		}
		defer closeWindow(openWindow(t, "Static", 0, stylePopup|styleVisible, uintptr(main))) // a dialog
		defer closeWindow(openWindow(t, "Static", 0, stylePopup, 0))                          // not visible

		remote := session(child)
		remote.Ref.Machine = "build-box"
		var none []engine.SessionInfo
		for name, tc := range map[string]struct {
			front   windows.HWND
			session engine.SessionInfo
			others  []engine.SessionInfo
			want    bool
		}{
			"its own window":             {main, session(os.Getpid()), none, true},
			"the window of its parent":   {main, session(child), none, true},
			"another window in front":    {main + 2, session(child), none, false},
			"another session shares it":  {main, session(child), []engine.SessionInfo{session(os.Getpid())}, false},
			"another session is unknown": {main, session(child), []engine.SessionInfo{session(0)}, false},
			"another session is remote":  {main, session(child), []engine.SessionInfo{remote}, false},
			"no process id":              {main, session(0), none, false},
			"on another computer":        {main, remote, none, false},
		} {
			if got := inFront(tc.front, tc.session, tc.others); got != tc.want {
				t.Errorf("%s: got %v", name, got)
			}
		}

		second := openWindow(t, "Static", 0, stylePopup|styleVisible, 0)
		if inFront(main, session(child), none) || inFront(second, session(child), none) {
			t.Error("one of two windows counts as certain")
		}
		found := findWindows([][]uint32{sessionProcesses(session(child))})[0]
		if len(found) != 2 {
			t.Errorf("found %d windows, want 2", len(found))
		}
		closeWindow(second)
		closeWindow(main)
		if inFront(main, session(child), none) {
			t.Error("a closed window counts")
		}
	})
}

// TestPseudoConsoleLeadsToTerminal builds what Windows Terminal sets up: a
// hidden stand-in window that is owned by the real one.
func TestPseudoConsoleLeadsToTerminal(t *testing.T) {
	class := windowClass{proc: procDefWindowProc.Addr()}
	class.size = uint32(unsafe.Sizeof(class))
	class.className, _ = windows.UTF16PtrFromString("PseudoConsoleWindow")
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		t.Fatal(callErr(procRegisterClassEx, err))
	}
	defer procUnregisterClass.Call(uintptr(unsafe.Pointer(class.className)), 0)
	onHiddenDesktop(t, func() {
		first := openWindow(t, "Static", 0, stylePopup|styleVisible, 0)
		second := openWindow(t, "Static", 0, stylePopup|styleVisible, 0)
		defer closeWindow(first)
		defer closeWindow(second)
		pseudo := openWindow(t, "PseudoConsoleWindow", exToolWindow|exNoActivate, stylePopup, uintptr(first))
		me := session(os.Getpid())
		if !inFront(first, me, nil) || inFront(second, me, nil) {
			t.Error("the stand-in window does not lead to its terminal")
		}
		closeWindow(pseudo)

		defer closeWindow(openWindow(t, "PseudoConsoleWindow", exToolWindow|exNoActivate, stylePopup, 0))
		if inFront(first, me, nil) {
			t.Error("a stand-in window without a terminal made one of two windows certain")
		}
	})
}

func TestInFrontIsFast(t *testing.T) {
	const calls = 20
	parent := session(os.Getppid()) // slow on Windows, so not in the loop
	start := time.Now()
	for range calls {
		InFront(session(os.Getpid()), []engine.SessionInfo{parent})
	}
	each := time.Since(start) / calls
	t.Logf("%v for each call", each)
	if each > 50*time.Millisecond {
		t.Errorf("a call took %v", each)
	}
}

// newTestFocuser has no key combination and no real windows.
func newTestFocuser() (*Focuser, *[]windows.HWND, *time.Time) {
	raised, now := &[]windows.HWND{}, &time.Time{}
	*now = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return &Focuser{
		chord: FocusChord, registered: true,
		raise: func(w windows.HWND) error { *raised = append(*raised, w); return nil },
		now:   func() time.Time { return *now },
	}, raised, now
}

func TestFocusOnlyAfterARequest(t *testing.T) {
	onHiddenDesktop(t, func() {
		w := openWindow(t, "Static", 0, stylePopup|styleVisible, 0)
		defer closeWindow(w)
		f, raised, now := newTestFocuser()

		f.pressed()
		if len(*raised) != 0 {
			t.Error("a key press without a request raised a window")
		}
		if err := f.Request(session(os.Getpid())); err != nil {
			t.Fatal(err)
		}
		if len(*raised) != 0 {
			t.Error("the window came up before the key press")
		}
		f.pressed()
		f.pressed()
		if len(*raised) != 1 || (*raised)[0] != w {
			t.Errorf("raised %v, want %v once", *raised, w)
		}

		if err := f.Request(session(os.Getpid())); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(focusPending + time.Millisecond)
		f.pressed()
		if len(*raised) != 1 {
			t.Error("a late key press raised the window")
		}

		f.registered = false
		if err := f.Request(session(os.Getpid())); err != nil || len(*raised) != 2 {
			t.Errorf("without a key combination Request has to try at once: %v, %v", *raised, err)
		}
		if f.Chord() != "" {
			t.Errorf("chord is %q, want none", f.Chord())
		}
	})
}

func TestFocusRefusesWhatItCannotFind(t *testing.T) {
	f, _, _ := newTestFocuser()
	remote := session(os.Getpid())
	remote.Ref.Machine = "build-box"
	for _, s := range []engine.SessionInfo{session(0), remote} {
		if f.Request(s) == nil {
			t.Errorf("%+v was accepted", s)
		}
	}
	onHiddenDesktop(t, func() {
		if f.Request(session(os.Getpid())) == nil {
			t.Error("a session without a window was accepted")
		}
	})
}

// TestHotkeyRegistration takes a combination that nothing should use. It sends
// the hotkey message itself and types nothing.
func TestHotkeyRegistration(t *testing.T) {
	chord := Chord{ModCtrl | ModAlt | ModShift | ModWin, 0x85} // F22
	first, err := NewFocuser(chord)
	if err != nil {
		t.Skipf("the combination is taken on this computer: %v", err)
	}
	if first.Chord() != "Ctrl+Alt+Shift+Win+F22" {
		t.Errorf("chord is %q", first.Chord())
	}
	raised := make(chan windows.HWND, 1)
	first.mu.Lock()
	first.raise = func(w windows.HWND) error { raised <- w; return nil }
	first.target, first.until = 42, time.Now().Add(time.Minute)
	first.mu.Unlock()
	procPostThreadMessage.Call(uintptr(first.thread), wmHotkey, hotkeyID, 0)
	select {
	case w := <-raised:
		if w != 42 {
			t.Errorf("raised %v", w)
		}
	case <-time.After(3 * time.Second):
		t.Error("the hotkey message was not handled")
	}

	second, err := NewFocuser(chord)
	if err == nil || second == nil || second.Chord() != "" {
		t.Errorf("a taken combination gave %v, %v", second, err)
	}
	second.Close()
	first.Close()

	again, err := NewFocuser(chord)
	if err != nil {
		t.Errorf("the combination was not given back: %v", err)
	}
	again.Close()

	if _, err := NewFocuser(Chord{ModCtrl, keyF12}); err == nil || errors.Is(err, ErrNotAvailable) {
		t.Errorf("F12 gave %v", err)
	}
}
