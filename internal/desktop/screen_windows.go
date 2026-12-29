package desktop

import (
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// screen holds what the card needs to know about the main monitor and the
// user's display settings. It implements ruler.
type screen struct {
	work    area
	dpi     int
	colors  palette
	border  bool // draw a border, because Windows does not
	animate bool

	dc      uintptr // for measuring text
	fonts   [styleCount]uintptr
	heights [styleCount]int
	proof   proof
}

// refresh reads everything again. Any of it can change while the card is up.
func (s *screen) refresh(hwnd windows.HWND) {
	monitor, _, _ := procMonitorFromWindow.Call(0, primaryMonitor)
	info := monitorInfo{}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := procGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
		s.work = area{int(info.work.Left), int(info.work.Top), int(info.work.Right), int(info.work.Bottom)}
	}
	dpi := monitorDPI(monitor)
	if dpi != s.dpi || s.dc == 0 {
		s.release()
		s.dpi = dpi
		s.makeFonts()
	}
	s.colors = userColors()
	s.animate = systemFlag(spiGetAnimation)
	s.border = !roundCorners(hwnd, s.colors.border)
}

func (s *screen) release() {
	for i, f := range s.fonts {
		if f != 0 {
			procDeleteObject.Call(f)
			s.fonts[i] = 0
		}
	}
	if s.dc != 0 {
		procDeleteDC.Call(s.dc)
		s.dc = 0
	}
	if s.proof.bitmap != 0 {
		procDeleteObject.Call(s.proof.bitmap)
	}
	s.proof = proof{}
}

func (s *screen) makeFonts() {
	const (
		normal, semibold = 400, 600
		variablePitch    = 2 | 2<<4 // VARIABLE_PITCH | FF_SWISS
		fixedPitch       = 1 | 3<<4 // FIXED_PITCH | FF_MODERN
	)
	s.dc, _, _ = procCreateCompatibleDC.Call(0)
	specs := [styleCount]struct {
		face                string
		size, weight, pitch int
	}{
		styleTitle:   {"Segoe UI", 16, semibold, variablePitch},
		styleText:    {"Segoe UI", 14, normal, variablePitch},
		styleCode:    {"Consolas", 14, normal, fixedPitch},
		styleWarning: {"Segoe UI", 14, semibold, variablePitch},
		styleDim:     {"Segoe UI", 13, normal, variablePitch},
	}
	for i, spec := range specs {
		s.fonts[i] = createFont(spec.face, s.px(spec.size), spec.weight, spec.pitch)
		procSelectObject.Call(s.dc, s.fonts[i])
		var tm textMetrics
		procGetTextMetrics.Call(s.dc, uintptr(unsafe.Pointer(&tm)))
		s.heights[i] = int(tm.height+tm.externalLeading) + s.px(1)
	}
	s.makeProof()
}

func createFont(face string, height, weight, pitch int) uintptr {
	const defaultCharset, clearType = 1, 5
	name, err := windows.UTF16PtrFromString(face)
	if err != nil {
		return 0
	}
	f, _, _ := procCreateFont.Call(uintptr(-height), 0, 0, 0, uintptr(weight), 0, 0, 0,
		defaultCharset, 0, 0, clearType, uintptr(pitch), uintptr(unsafe.Pointer(name)))
	return f
}

func (s *screen) px(units int) int { return units * s.dpi / defaultDPI }

func (s *screen) lineHeight(style textStyle) int { return s.heights[style] }

func (s *screen) width(style textStyle, text string) int {
	if text == "" {
		return 0
	}
	t, ok := shape(s.dc, s.fonts[style], style, text)
	if !ok {
		return unmeasured
	}
	defer t.free()
	return t.width()
}

// fit lays the card out in at most 60 percent of the work area.
func (s *screen) fit(c CardContent) cardPage {
	return fitCard(c, s, s.work.width()*6/10, s.work.height()*6/10)
}

func monitorDPI(monitor uintptr) int {
	const effective = 0 // MDT_EFFECTIVE_DPI
	if procGetDpiForMonitor.Find() != nil {
		return defaultDPI
	}
	var x, y uint32
	r, _, _ := procGetDpiForMonitor.Call(monitor, effective, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)))
	if r != 0 || x == 0 {
		return defaultDPI
	}
	return int(x)
}

// userColors follows the light or dark setting for apps, and the high contrast
// themes.
func userColors() palette {
	if colors, on := highContrastColors(); on {
		return colors
	}
	key, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return lightColors
	}
	defer key.Close()
	if light, _, err := key.GetIntegerValue("AppsUseLightTheme"); err == nil && light == 0 {
		return darkColors
	}
	return lightColors
}

func highContrastColors() (palette, bool) {
	const on = 0x1 // HCF_HIGHCONTRASTON
	hc := highContrast{}
	hc.size = uint32(unsafe.Sizeof(hc))
	ok, _, _ := procSystemParametersInfo.Call(spiGetHighContrast, uintptr(hc.size), uintptr(unsafe.Pointer(&hc)), 0)
	if ok == 0 || hc.flags&on == 0 {
		return palette{}, false
	}
	const window, windowText, highlight = 5, 8, 13
	back, text, accent := systemColor(window), systemColor(windowText), systemColor(highlight)
	return palette{
		back: back, text: text, dim: text,
		codeBack: back, code: text,
		warnBack: back, warn: text,
		accent: accent, border: text, track: back,
	}, true
}

func systemColor(index uintptr) color {
	r, _, _ := procGetSysColor.Call(index)
	return swapRedBlue(color(r))
}

// swapRedBlue converts between 0xRRGGBB and the 0xBBGGRR that GDI uses.
func swapRedBlue(c color) color {
	return c&0xff<<16 | c&0xff00 | c>>16&0xff
}

func systemFlag(which uintptr) bool {
	var on int32
	ok, _, _ := procSystemParametersInfo.Call(which, 0, uintptr(unsafe.Pointer(&on)), 0)
	return ok != 0 && on != 0
}

// roundCorners gives the card the rounded corners and border of Windows 11.
// It returns false on systems without them.
func roundCorners(hwnd windows.HWND, border color) bool {
	round := uint32(2) // DWMWCP_ROUND
	if windows.DwmSetWindowAttribute(hwnd, windows.DWMWA_WINDOW_CORNER_PREFERENCE, unsafe.Pointer(&round), 4) != nil {
		return false
	}
	line := uint32(swapRedBlue(border))
	return windows.DwmSetWindowAttribute(hwnd, windows.DWMWA_BORDER_COLOR, unsafe.Pointer(&line), 4) == nil
}
