package desktop

import (
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Card is a small window that shows what the pad's Approve key would allow.
// It never takes the keyboard focus and has no buttons, because approving has
// to be a key press on the pad.
//
// Its methods can be called from any goroutine and do not wait for drawing.
type Card struct {
	corner string
	events CardEvents
	calls  *callQueue
	done   chan struct{} // closed when the window is gone

	mu     sync.Mutex
	next   CardContent
	checks []CardContent
	posted bool         // an update message is on its way
	hwnd   windows.HWND // 0 once the window is gone

	// Replaced in tests, which draw on a desktop nobody sees.
	prepare  func() error
	onScreen func(windows.HWND) bool
}

// NewCard makes the card, hidden at first. corner is top-left, top-right,
// bottom-left or bottom-right.
//
// The events run one at a time on a goroutine of their own, and the last
// Hidden can arrive just after Close returned.
func NewCard(corner string, events CardEvents) (*Card, error) {
	c := &Card{corner: corner, events: events, onScreen: visibleToUser}
	if err := c.start(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Card) start() error {
	if err := checkCorner(c.corner); err != nil {
		return err
	}
	c.calls = newCallQueue()
	c.done = make(chan struct{})
	ready := make(chan error)
	go c.run(ready)
	if err := <-ready; err != nil {
		return fmt.Errorf("open the pop-up card: %w", err)
	}
	return nil
}

// run owns the window. A window belongs to one thread, and the thread is given
// up afterwards because its DPI setting must not reach other goroutines.
func (c *Card) run(ready chan<- error) {
	runtime.LockOSThread()
	defer c.calls.close()
	defer close(c.done)
	if c.prepare != nil {
		if err := c.prepare(); err != nil {
			ready <- err
			return
		}
	}
	w, err := openCardWindow(c)
	if err != nil {
		ready <- err
		return
	}
	c.mu.Lock()
	c.hwnd = w.hwnd
	c.mu.Unlock()
	ready <- nil
	runMessages(nil)
}

// Set shows the content, or hides the card if it is the zero value.
func (c *Card) Set(content CardContent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next = content
	if c.hwnd != 0 && !c.posted {
		c.posted = post(c.hwnd, msgUpdate)
	}
}

// Check finds out whether a request that is not on show yet would fit. If not,
// TooLong is called.
func (c *Card) Check(content CardContent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hwnd != 0 {
		c.checks = append(c.checks, content)
		post(c.hwnd, msgCheck)
	}
}

func (c *Card) takeChecks() []CardContent {
	c.mu.Lock()
	defer c.mu.Unlock()
	list := c.checks
	c.checks = nil
	return list
}

// Close removes the window and waits until it is gone.
func (c *Card) Close() {
	c.mu.Lock()
	if c.hwnd != 0 {
		post(c.hwnd, msgClose)
	}
	c.mu.Unlock()
	<-c.done
}

func (c *Card) take() CardContent {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.posted = false
	return c.next
}

func post(hwnd windows.HWND, id uint32) bool {
	r, _, _ := procPostMessage.Call(uintptr(hwnd), uintptr(id), 0, 0)
	return r != 0
}

const (
	msgUpdate = wmApp + 1 // the content changed
	msgLayout = wmApp + 2 // the screen, scale or colors changed
	msgClose  = wmApp + 3
	msgCheck  = wmApp + 4 // see whether something fits

	timerID = 1
)

// cardWindow is the part of the card that only its own thread touches.
type cardWindow struct {
	card *Card
	hwnd windows.HWND
	screen

	content       CardContent
	began         time.Time // when this request was first drawn
	page          cardPage
	drawn         footer
	painted       bool
	layoutPending bool
	announced     bool // Shown was called and Hidden was not yet

	locked     bool
	displayOff bool
	power      uintptr // display notification handle

	taskbarCreated uint32 // sent when Explorer starts again
}

// cardWindows finds the card for a window handle inside the window procedure.
var cardWindows sync.Map // windows.HWND to *cardWindow

var registerCardClass = sync.OnceValues(func() (*uint16, error) {
	name, err := windows.UTF16PtrFromString("agentdeck-card")
	if err != nil {
		return nil, err
	}
	var module windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &module); err != nil {
		return nil, err
	}
	class := windowClass{proc: windows.NewCallback(cardProc), instance: module, className: name}
	class.size = uint32(unsafe.Sizeof(class))
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return nil, callErr(procRegisterClassEx, err)
	}
	return name, nil
})

func openCardWindow(c *Card) (*cardWindow, error) {
	class, err := registerCardClass()
	if err != nil {
		return nil, err
	}
	title, err := windows.UTF16PtrFromString("agentdeck")
	if err != nil {
		return nil, err
	}
	// Windows 10 1703 and later. Without it Windows scales the card itself,
	// which is blurry but correct.
	if procSetThreadDpiContext.Find() == nil {
		procSetThreadDpiContext.Call(perMonitorAwareV2)
	}
	r, _, err := procCreateWindowEx.Call(
		exNoActivate|exTopmost|exToolWindow,
		uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), stylePopup,
		0, 0, 1, 1, 0, 0, 0, 0)
	if r == 0 {
		return nil, callErr(procCreateWindowEx, err)
	}
	w := &cardWindow{card: c, hwnd: windows.HWND(r)}
	cardWindows.Store(w.hwnd, w)
	w.watchSession()
	w.watchDisplay()
	restarted, err := windows.UTF16PtrFromString("TaskbarCreated")
	if err != nil {
		return nil, err
	}
	id, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(restarted)))
	w.taskbarCreated = uint32(id)
	return w, nil
}

func cardProc(hwnd windows.HWND, id uint32, wParam, lParam uintptr) uintptr {
	if w, ok := cardWindows.Load(hwnd); ok {
		if r, handled := w.(*cardWindow).handle(id, wParam, lParam); handled {
			return r
		}
	}
	r, _, _ := procDefWindowProc.Call(uintptr(hwnd), uintptr(id), wParam, lParam)
	return r
}

func (w *cardWindow) handle(id uint32, wParam, lParam uintptr) (result uintptr, handled bool) {
	switch id {
	case msgUpdate:
		w.update()
	case msgLayout:
		w.layoutPending = false
		w.show()
	case msgCheck:
		w.checkRoom()
	case msgClose:
		procDestroyWindow.Call(uintptr(w.hwnd))
	case wmPaint:
		w.paint()
	case wmEraseBackground:
		return 1, true
	case wmMouseActivate:
		return mouseNoActivate, true
	case wmTimer:
		w.tick()
	case wmClose: // only msgClose may close it
	case wmSessionChange:
		w.sessionChanged(wParam)
	case wmPowerBroadcast:
		w.powerChanged(wParam, lParam)
		return 1, true
	case wmDestroy:
		w.destroyed()
	case wmDisplayChange, wmDPIChanged, wmSettingChange, wmThemeChanged, wmSysColorChange, w.taskbarCreated:
		w.layoutSoon()
		return 0, false
	default:
		return 0, false
	}
	return 0, true
}

func (w *cardWindow) checkRoom() {
	list := w.card.takeChecks()
	if len(list) == 0 {
		return
	}
	w.screen.refresh(w.hwnd)
	for _, content := range list {
		if !w.fit(content).complete {
			w.tooLong(content.Tag)
		}
	}
}

func (w *cardWindow) tooLong(tag string) {
	w.card.calls.add(func() { w.card.events.TooLong(tag) })
}

func (w *cardWindow) update() {
	next := w.card.take()
	if next == w.content {
		return
	}
	if !next.sameRequest(w.content) {
		// The old request goes away before the new one is drawn, so there is
		// no moment in which a press could mean either.
		w.setAnnounced(false)
		w.began = time.Now()
	}
	w.content = next
	w.show()
}

// layoutSoon handles a burst of setting changes with one new layout.
func (w *cardWindow) layoutSoon() {
	if !w.layoutPending && !w.content.empty() {
		w.layoutPending = post(w.hwnd, msgLayout)
	}
}

func (w *cardWindow) show() {
	if w.content.empty() {
		procKillTimer.Call(uintptr(w.hwnd), timerID)
		procShowWindow.Call(uintptr(w.hwnd), windows.SW_HIDE)
		w.setAnnounced(false)
		return
	}
	w.screen.refresh(w.hwnd)
	w.page = w.fit(w.content)
	if !w.page.complete {
		w.setAnnounced(false)
		if w.content.Tag != "" {
			w.tooLong(w.content.Tag)
		}
	}
	at := place(w.card.corner, w.work, w.page.width, w.page.height, w.px(cardMargin))
	procShowWindow.Call(uintptr(w.hwnd), windows.SW_SHOWNOACTIVATE)
	// Windows can ignore the first ShowWindow of a program that was started
	// hidden, so the card is shown by position as well.
	procSetWindowPos.Call(uintptr(w.hwnd), hwndTopmost,
		uintptr(at.left), uintptr(at.top), uintptr(at.width()), uintptr(at.height()),
		swpNoActivate|swpShowWindow)

	interval := 250 * time.Millisecond
	if w.animate {
		interval = 100 * time.Millisecond
	}
	procSetTimer.Call(uintptr(w.hwnd), timerID, uintptr(interval.Milliseconds()), 0)
	w.repaint()
	w.check()
}

func (w *cardWindow) repaint() {
	w.painted = false
	procInvalidateRect.Call(uintptr(w.hwnd), 0, 0)
	procUpdateWindow.Call(uintptr(w.hwnd)) // paints before it returns
}

func (w *cardWindow) tick() {
	if w.content.empty() {
		return
	}
	if !w.painted {
		w.repaint()
	} else if now := w.footerNow(); now != w.drawn {
		area := windows.Rect{Top: int32(w.page.countdown), Right: int32(w.page.width), Bottom: int32(w.page.height)}
		procInvalidateRect.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&area)), 0)
		procUpdateWindow.Call(uintptr(w.hwnd))
	}
	w.check()
}

// check works out whether the user can see the whole request, and says so if
// that changed.
func (w *cardWindow) check() {
	inTime := w.content.Deadline.IsZero() || time.Now().Before(w.content.Deadline)
	seen := w.content.Tag != "" && w.page.complete && w.painted && inTime &&
		!w.locked && !w.displayOff && w.card.onScreen(w.hwnd)
	if seen && !w.announced {
		procDwmFlush.Call() // returns when the frame reached the screen
	}
	w.setAnnounced(seen)
}

func (w *cardWindow) setAnnounced(seen bool) {
	if seen == w.announced {
		return
	}
	w.announced = seen
	if !seen {
		w.card.calls.add(w.card.events.Hidden)
		return
	}
	tag := w.content.Tag
	w.card.calls.add(func() { w.card.events.Shown(tag) })
}

func (w *cardWindow) destroyed() {
	w.card.mu.Lock()
	w.card.hwnd = 0
	w.card.mu.Unlock()
	w.setAnnounced(false)
	w.unwatch()
	w.screen.release()
	cardWindows.Delete(w.hwnd)
	procPostQuitMessage.Call(0)
}
