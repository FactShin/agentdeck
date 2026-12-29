package desktop

import (
	"math"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// shapedText is a line of text made ready by Uniscribe. Unlike plain GDI it
// always takes characters that the font lacks from another font.
type shapedText struct{ analysis uintptr }

// unmeasured is the width of text that could not be measured. It never fits,
// so the card says that it can't show the request instead of cutting it off.
const unmeasured = math.MaxInt32

// shape prepares text for dc. It returns false for empty text and on failure.
func shape(dc, font uintptr, style textStyle, text string) (shapedText, bool) {
	const (
		fallback, glyphs, link = 0x20, 0x80, 0x1000 // SSA flags
		unicodeText            = ^uintptr(0)        // -1 instead of a character set
		overrideDirection      = 1 << 5             // SCRIPT_STATE.fOverrideDirection
	)
	if text == "" {
		return shapedText{}, false
	}
	u := utf16.Encode([]rune(text))
	var control uint32
	var state uint16
	if style == styleCode || style == styleText {
		// Right-to-left letters would move the words around them. A command is
		// drawn in the order in which it runs, and a path in the order in
		// which it is read.
		state = overrideDirection
	}
	var t shapedText
	procSelectObject.Call(dc, font)
	r, _, _ := procScriptStringAnalyse.Call(dc,
		uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(len(u)*3/2+16), unicodeText,
		fallback|glyphs|link, 0,
		uintptr(unsafe.Pointer(&control)), uintptr(unsafe.Pointer(&state)),
		0, 0, 0, uintptr(unsafe.Pointer(&t.analysis)))
	return t, int32(r) >= 0 && t.analysis != 0
}

func (t shapedText) width() int {
	r, _, _ := procScriptStringSize.Call(t.analysis)
	if r == 0 {
		return unmeasured
	}
	// The size belongs to Uniscribe and lives until free.
	return int((*(**size)(unsafe.Pointer(&r))).cx)
}

// draw keeps to its own line of the given height, because stacked accents can
// reach far above and below it.
func (t shapedText) draw(x, y, height int) bool {
	const clipped = 4 // ETO_CLIPPED
	line := windows.Rect{Top: int32(y), Right: math.MaxInt16, Bottom: int32(y + height)}
	r, _, _ := procScriptStringOut.Call(t.analysis, uintptr(x), uintptr(y), clipped, uintptr(unsafe.Pointer(&line)), 0, 0, 0)
	return int32(r) >= 0
}

func (t shapedText) free() {
	procScriptStringFree.Call(uintptr(unsafe.Pointer(&t.analysis)))
}
