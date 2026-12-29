package desktop

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// footer is the part of the card that changes by itself.
type footer struct {
	text string
	bar  int // length in pixels
}

func (w *cardWindow) footerNow() footer {
	if w.content.Deadline.IsZero() {
		return footer{}
	}
	left := max(time.Until(w.content.Deadline), 0)
	f := footer{text: countdownText(left)}
	if !w.animate { // the bar moves once a second, together with the text
		left = (left + time.Second - 1).Truncate(time.Second)
	}
	if total := w.content.Deadline.Sub(w.began); total > 0 {
		f.bar = min(int(int64(w.page.width)*int64(left)/int64(total)), w.page.width)
	}
	return f
}

func (w *cardWindow) paint() {
	var info paintInfo
	dc, _, _ := procBeginPaint.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&info)))
	if dc == 0 {
		return
	}
	defer procEndPaint.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&info)))
	w.drawn = w.footerNow()
	w.painted = w.drawBuffered(dc, info.rect)
}

// drawBuffered draws off screen and copies the result, so nothing flickers.
func (w *cardWindow) drawBuffered(dc uintptr, dirty windows.Rect) bool {
	const copySource = 0x00cc0020 // SRCCOPY
	buffer, _, _ := procCreateCompatibleDC.Call(dc)
	if buffer == 0 {
		return false
	}
	defer procDeleteDC.Call(buffer)
	width, height := uintptr(w.page.width), uintptr(w.page.height)
	bitmap, _, _ := procCreateCompatibleBitmap.Call(dc, width, height)
	if bitmap == 0 {
		return false
	}
	defer procDeleteObject.Call(bitmap)
	old, _, _ := procSelectObject.Call(buffer, bitmap)
	defer procSelectObject.Call(buffer, old)

	if !w.draw(buffer, dirty) {
		return false
	}
	ok, _, _ := procBitBlt.Call(dc, uintptr(dirty.Left), uintptr(dirty.Top),
		uintptr(dirty.Right-dirty.Left), uintptr(dirty.Bottom-dirty.Top),
		buffer, uintptr(dirty.Left), uintptr(dirty.Top), copySource)
	return ok != 0
}

// draw puts the page on dc and reports whether every piece of it worked.
func (w *cardWindow) draw(dc uintptr, dirty windows.Rect) bool {
	const transparent = 1
	page, colors := w.page, w.colors
	width := page.width
	ok := fill(dc, area{0, 0, width, page.height}, colors.back)
	for _, box := range page.boxes {
		pad := w.px(cardPadding)
		ok = fill(dc, area{pad, box.top, width - pad, box.bottom}, colors.boxColor(box.style)) && ok
	}
	procSetBkMode.Call(dc, transparent)
	for _, line := range page.lines {
		if line.y+w.lineHeight(line.style) < int(dirty.Top) || line.y > int(dirty.Bottom) {
			continue
		}
		if line.continued && line.style == styleCode {
			x := line.x - w.width(styleCode, continuedMark+" ")
			ok = w.write(dc, styleCode, colors.dim, x, line.y, continuedMark) && ok
		}
		ok = w.write(dc, line.style, colors.textColor(line.style), line.x, line.y, line.text) && ok
	}
	if page.countdown >= 0 {
		ok = w.write(dc, styleDim, colors.dim, w.px(cardPadding), page.countdown, w.drawn.text) && ok
		bar := area{0, page.height - w.px(barHeight), width, page.height}
		ok = fill(dc, bar, colors.track) && ok
		bar.right = w.drawn.bar
		ok = fill(dc, bar, colors.accent) && ok
	}
	if w.border {
		ok = frame(dc, area{0, 0, width, page.height}, colors.border) && ok
	}
	return ok
}

func (w *cardWindow) write(dc uintptr, style textStyle, c color, x, y int, text string) bool {
	if text == "" {
		return true
	}
	t, ok := shape(dc, w.fonts[style], style, text)
	if !ok {
		return false
	}
	defer t.free()
	procSetTextColor.Call(dc, uintptr(swapRedBlue(c)))
	return t.draw(x, y, w.lineHeight(style))
}

func fill(dc uintptr, a area, c color) bool  { return withBrush(procFillRect, dc, a, c) }
func frame(dc uintptr, a area, c color) bool { return withBrush(procFrameRect, dc, a, c) }

func withBrush(proc *windows.LazyProc, dc uintptr, a area, c color) bool {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(swapRedBlue(c)))
	if brush == 0 {
		return false
	}
	defer procDeleteObject.Call(brush)
	r := windows.Rect{Left: int32(a.left), Top: int32(a.top), Right: int32(a.right), Bottom: int32(a.bottom)}
	ok, _, _ := proc.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
	return ok != 0
}
