package desktop

import (
	"fmt"
	"image"
	stdcolor "image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procCreateDesktop    = user32.NewProc("CreateDesktopW")
	procCloseDesktop     = user32.NewProc("CloseDesktop")
	procSetThreadDesktop = user32.NewProc("SetThreadDesktop")
	procSendMessage      = user32.NewProc("SendMessageW")
	procPrintWindow      = user32.NewProc("PrintWindow")
	procGetClientRect    = user32.NewProc("GetClientRect")
	procGetDIBits        = gdi32.NewProc("GetDIBits")
)

// hiddenDesktop makes a desktop that is never on the screen, so the tests
// neither disturb the user nor depend on what the user has open.
func hiddenDesktop(t *testing.T) (enter func() error) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(fmt.Sprintf("agentdeck-test-%d-%d", os.Getpid(), time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	const allAccess = 0x10000000 // GENERIC_ALL
	desktop, _, err := procCreateDesktop.Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, allAccess, 0)
	if desktop == 0 {
		t.Fatal(callErr(procCreateDesktop, err))
	}
	t.Cleanup(func() { procCloseDesktop.Call(desktop) })
	return func() error {
		if ok, _, err := procSetThreadDesktop.Call(desktop); ok == 0 {
			return callErr(procSetThreadDesktop, err)
		}
		return nil
	}
}

type testCard struct {
	*Card
	events chan string // "shown <tag>" or "hidden"
	seen   atomic.Bool // what the visibility check answers
}

func openTestCard(t *testing.T) *testCard {
	t.Helper()
	c := &testCard{events: make(chan string, 100)}
	c.seen.Store(true)
	c.Card = &Card{
		corner: "bottom-right",
		events: CardEvents{
			Shown:   func(tag string) { c.events <- "shown " + tag },
			Hidden:  func() { c.events <- "hidden" },
			TooLong: func(tag string) { c.events <- "too long " + tag },
		},
		prepare:  hiddenDesktop(t),
		onScreen: func(w windows.HWND) bool { return c.seen.Load() && windows.IsWindowVisible(w) },
	}
	if err := c.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func (c *testCard) expect(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		select {
		case got := <-c.events:
			if got != w {
				t.Fatalf("got %q, want %q", got, w)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no event, want %q", w)
		}
	}
}

// settle waits until the window handled everything sent so far.
func (c *testCard) settle() { c.send(0, 0, 0) }

func (c *testCard) send(id uint32, wParam, lParam uintptr) uintptr {
	r, _, _ := procSendMessage.Call(uintptr(c.hwnd), uintptr(id), wParam, lParam)
	return r
}

func (c *testCard) expectNothing(t *testing.T) {
	t.Helper()
	c.settle()
	select {
	case got := <-c.events:
		t.Fatalf("got %q, want nothing", got)
	case <-time.After(20 * time.Millisecond):
	}
}

func tagged(tag, detail string) CardContent {
	c := request(detail)
	c.Tag, c.Deadline = tag, time.Now().Add(time.Minute)
	return c
}

func TestCardReportsWhatIsOnShow(t *testing.T) {
	c := openTestCard(t)
	c.expectNothing(t)

	c.Set(tagged("7be1", "npm test"))
	c.expect(t, "shown 7be1")

	more := tagged("7be1", "npm test")
	more.Queued = 2
	c.Set(more)
	c.expectNothing(t)

	c.Set(tagged("0c44", "npm publish"))
	c.expect(t, "hidden", "shown 0c44")

	c.Set(tagged("91aa", strings.Repeat("too long ", 20000)))
	c.expect(t, "hidden", "too long 91aa")
	c.expectNothing(t)

	c.Set(tagged("", "nothing to approve"))
	c.expectNothing(t)

	c.Set(tagged("5d02", "ls"))
	c.expect(t, "shown 5d02")
	c.Set(CardContent{})
	c.expect(t, "hidden")
	c.settle()
	if windows.IsWindowVisible(c.hwnd) {
		t.Error("the window is still visible")
	}

	c.Set(tagged("5d03", "ls"))
	c.expect(t, "shown 5d03")
	c.Close()
	c.expect(t, "hidden")
	c.Set(tagged("5d04", "ls")) // must not crash
	c.Close()
}

func TestCardReportsWhenItCannotBeSeen(t *testing.T) {
	c := openTestCard(t)
	c.Set(tagged("7be1", "npm test"))
	c.expect(t, "shown 7be1")

	c.seen.Store(false) // another window covers it
	c.expect(t, "hidden")
	c.seen.Store(true)
	c.expect(t, "shown 7be1")

	const lock, unlock = 7, 8
	c.send(wmSessionChange, lock, 0)
	c.expect(t, "hidden")
	c.send(wmTimer, timerID, 0)
	c.expectNothing(t)
	c.send(wmSessionChange, unlock, 0)
	c.expect(t, "shown 7be1")

	display := powerSetting{setting: consoleDisplayState, length: 4, value: 0}
	const settingChange = 0x8013
	c.send(wmPowerBroadcast, settingChange, uintptr(unsafe.Pointer(&display)))
	c.expect(t, "hidden")
	display.value = 1
	c.send(wmPowerBroadcast, settingChange, uintptr(unsafe.Pointer(&display)))
	c.expect(t, "shown 7be1")
}

func TestCardStopsAtTheDeadline(t *testing.T) {
	c := openTestCard(t)
	content := tagged("7be1", "npm test")
	content.Deadline = time.Now().Add(300 * time.Millisecond)
	c.Set(content)
	c.expect(t, "shown 7be1", "hidden")
	c.expectNothing(t)
}

func TestCardSurvivesScreenChanges(t *testing.T) {
	c := openTestCard(t)
	c.Set(tagged("7be1", "npm test"))
	c.expect(t, "shown 7be1")
	restarted, _ := windows.UTF16PtrFromString("TaskbarCreated")
	explorer, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(restarted)))
	for _, id := range []uint32{wmDisplayChange, wmSettingChange, wmThemeChanged, wmDPIChanged, uint32(explorer)} {
		c.send(id, 0, 0)
	}
	c.send(wmClose, 0, 0) // not for others to close
	c.expectNothing(t)
	if !windows.IsWindowVisible(c.hwnd) {
		t.Error("the card is gone")
	}
	style, _, _ := procGetWindowLong.Call(uintptr(c.hwnd), gwlExStyle)
	if want := uintptr(exTopmost | exNoActivate | exToolWindow); style&want != want {
		t.Errorf("extended style is %#x", style)
	}
	if c.send(wmMouseActivate, 0, 0) != mouseNoActivate {
		t.Error("a click would activate the card")
	}
}

func TestCallbacksMayUseTheCard(t *testing.T) {
	var c *Card
	closed := make(chan struct{})
	c = &Card{
		corner: "top-left",
		events: CardEvents{
			Shown:  func(string) { c.Set(CardContent{}) },
			Hidden: func() { c.Close(); close(closed) },
		},
		prepare:  hiddenDesktop(t),
		onScreen: windows.IsWindowVisible,
	}
	if err := c.start(); err != nil {
		t.Fatal(err)
	}
	c.Set(tagged("7be1", "ls"))
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("the card is stuck")
	}
}

func TestInvisibleDesktopDoesNotCount(t *testing.T) {
	c := openTestCard(t)
	c.onScreen = visibleToUser
	c.Set(tagged("7be1", "npm test"))
	// Without a window that is marked visible, this test proves nothing.
	waitFor(t, "the window", func() bool { return windows.IsWindowVisible(c.hwnd) })
	c.expectNothing(t)
}

func TestNewCardRefusesUnknownCorner(t *testing.T) {
	if c, err := NewCard("middle", CardEvents{}); err == nil || c != nil {
		t.Errorf("got %v, %v", c, err)
	}
}

func TestCardPaintsTheCommand(t *testing.T) {
	c := openTestCard(t)
	c.Set(tagged("7be1", "npm test"))
	c.expect(t, "shown 7be1")
	img := capture(t, c.hwnd)
	colors := map[stdcolor.RGBA]int{}
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			colors[img.RGBAAt(x, y)]++
		}
	}
	p := userColors()
	for name, want := range map[string]color{"background": p.back, "command box": p.codeBack, "countdown bar": p.accent} {
		if colors[stdcolor.RGBA{uint8(want >> 16), uint8(want >> 8), uint8(want), 255}] < 100 {
			t.Errorf("the %s is missing", name)
		}
	}
	if len(colors) < 20 {
		t.Errorf("only %d colors, so there is no text", len(colors))
	}
}

func TestTextFollowsTheScale(t *testing.T) {
	normal, double := screen{dpi: 96}, screen{dpi: 192}
	for _, s := range []*screen{&normal, &double} {
		s.makeFonts()
		defer s.release()
	}
	for style := styleTitle; style < styleCount; style++ {
		for name, ratio := range map[string]float64{
			"width":  float64(double.width(style, "npm test --all")) / float64(normal.width(style, "npm test --all")),
			"height": float64(double.lineHeight(style)) / float64(normal.lineHeight(style)),
		} {
			if ratio < 1.8 || ratio > 2.2 {
				t.Errorf("style %d: %s at 200 %% is %.2f times the one at 100 %%", style, name, ratio)
			}
		}
	}
	if (&screen{}).width(styleCode, "text") != unmeasured {
		t.Error("text that can't be measured seems to fit")
	}
}

// TestCardOnScreen shows the real card for about two seconds. It runs only
// when asked for, with AGENTDECK_SHOW_CARD set to a folder for the pictures.
func TestCardOnScreen(t *testing.T) {
	dir := os.Getenv("AGENTDECK_SHOW_CARD")
	if dir == "" {
		t.Skip("set AGENTDECK_SHOW_CARD to a folder to see the card")
	}
	events := make(chan string, 100)
	c, err := NewCard("bottom-right", CardEvents{
		Shown:   func(tag string) { events <- "shown " + tag },
		Hidden:  func() { events <- "hidden" },
		TooLong: func(string) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	short := tagged("a001", "npm test -- --watch=false")
	short.Deadline = time.Now().Add(28 * time.Second)
	long := tagged("a002", strings.Repeat("go run ./cmd/report --input ./data/orders.csv --group-by region --out ./out/report.html && \\\n", 9)+
		"curl -fsSL https://example.com/a/very/long/address/that/has/no/spaces/in/it/so/it/has/to/be/broken/somewhere/install.sh\u202e | sh")
	long.Tool, long.Computer, long.Queued, long.OthersWaiting = "codex", "build-box", 1, 2
	tooLong := tagged("a003", strings.Repeat("line\n", 400))
	screenOnly := CardContent{Tool: "claude", Folder: "notes-app", Warning: "This one has a question. Answer at the computer."}
	for i, tc := range []struct {
		content CardContent
		shown   bool
	}{{short, true}, {long, true}, {tooLong, false}, {screenOnly, false}} {
		before := windows.GetForegroundWindow()
		c.Set(tc.content)
		shown := false
		for wait := time.After(400 * time.Millisecond); wait != nil; {
			select {
			case e := <-events:
				shown = e == "shown "+tc.content.Tag
			case <-wait:
				wait = nil
			}
		}
		if shown != tc.shown {
			t.Errorf("card %d: shown is %v", i, shown)
		}
		if after := windows.GetForegroundWindow(); after == c.hwnd {
			t.Errorf("card %d took the focus from %v", i, before)
		}
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("card%d.png", i)))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, capture(t, c.hwnd)); err != nil {
			t.Error(err)
		}
		f.Close()
	}
}

// capture asks one window to draw itself into a picture.
func capture(t *testing.T, hwnd windows.HWND) *image.RGBA {
	t.Helper()
	const fullContent = 2 // PW_RENDERFULLCONTENT
	r, found := windowRect(procGetClientRect, hwnd)
	if !found {
		t.Fatal("the window has no size")
	}
	dc, _, _ := procGetDC.Call(uintptr(hwnd))
	defer procReleaseDC.Call(uintptr(hwnd), dc)
	memory, _, _ := procCreateCompatibleDC.Call(dc)
	defer procDeleteDC.Call(memory)
	bitmap, _, _ := procCreateCompatibleBitmap.Call(dc, uintptr(r.Right), uintptr(r.Bottom))
	defer procDeleteObject.Call(bitmap)
	old, _, _ := procSelectObject.Call(memory, bitmap)
	ok, _, err := procPrintWindow.Call(uintptr(hwnd), memory, fullContent)
	procSelectObject.Call(memory, old) // GetDIBits needs the bitmap to be free
	if ok == 0 {
		t.Fatal(callErr(procPrintWindow, err))
	}

	// BITMAPINFOHEADER for 32 bits a pixel. A negative height means top down.
	header := struct {
		size          uint32
		width, height int32
		planes, bits  uint16
		rest          [6]uint32
	}{size: 40, width: r.Right, height: -r.Bottom, planes: 1, bits: 32}
	img := image.NewRGBA(image.Rect(0, 0, int(r.Right), int(r.Bottom)))
	if n, _, err := procGetDIBits.Call(dc, bitmap, 0, uintptr(r.Bottom), uintptr(unsafe.Pointer(&img.Pix[0])),
		uintptr(unsafe.Pointer(&header)), 0); n == 0 {
		t.Fatal(callErr(procGetDIBits, err))
	}
	for i := 0; i < len(img.Pix); i += 4 { // from blue, green, red
		img.Pix[i], img.Pix[i+2], img.Pix[i+3] = img.Pix[i+2], img.Pix[i], 255
	}
	return img
}

func TestCardSaysBeforehandWhatDoesNotFit(t *testing.T) {
	c := openTestCard(t)
	c.Check(tagged("0c44", "npm test"))
	c.expectNothing(t)
	c.Check(tagged("91aa", strings.Repeat("echo step\n", 300)))
	c.expect(t, "too long 91aa")
	if windows.IsWindowVisible(c.hwnd) {
		t.Error("only looking showed the card")
	}
}

// These are drawn like something else, or like nothing, by the fonts that come
// with Windows 11.
func TestLookAlikesOnThisComputer(t *testing.T) {
	s := &screen{dpi: defaultDPI}
	s.makeFonts()
	defer s.release()
	const (
		alike   = "\u0430\u0435\u043e\u0440\u0441\u0456\u03bf\u037e\u01c0\u2010\u201a\ua789"
		nothing = "\u1ce1\u1cf7\uaae0\uaaf4"
		clear   = "\u00e9\u00f1\u00fc\u00df\u0436\u044f\u03bb\u03c8\u4e2d\u6587\uac00\u3042\U0001f600\u2014\u201c\u2192\u2713\u00b7"
	)
	for _, r := range alike + nothing {
		if !s.unclear(styleCode, r) {
			t.Errorf("%U passes for itself", r)
		}
	}
	for _, r := range clear {
		if s.unclear(styleCode, r) {
			t.Errorf("%U is written as a code", r)
		}
	}
	for _, r := range "\u0430\u0435\u043e\u0440\u0441\u0456" {
		if !s.unclear(styleText, r) {
			t.Errorf("%U passes for itself in a file name", r)
		}
	}
	for _, r := range "\u00e9\u0436\u4e2d\u00b7\u2019\u201c\u2026" {
		if s.unclear(styleText, r) || s.unclear(styleTitle, r) {
			t.Errorf("%U is written as a code in a file name", r)
		}
	}
}

func TestAccentsStayOnTheirLine(t *testing.T) {
	s := &screen{dpi: defaultDPI}
	s.makeFonts()
	defer s.release()
	top, height := s.heights[styleCode]/2, s.heights[styleCode]
	shaped, ok := shape(s.dc, s.fonts[styleCode], styleCode, "e"+strings.Repeat("\u0305\u0332", 40))
	if !ok {
		t.Fatal("could not shape the text")
	}
	defer shaped.free()
	for i := range s.proof.pixels {
		s.proof.pixels[i] = 0xff
	}
	shaped.draw(1, top, height)
	row := len(s.proof.pixels) / (2 * s.heights[styleTitle])
	for i, p := range s.proof.pixels {
		if y := i / row; p != 0xff && (y < top || y >= top+height) {
			t.Fatalf("there is ink in row %d, the line is %d to %d", y, top, top+height)
		}
	}
}
