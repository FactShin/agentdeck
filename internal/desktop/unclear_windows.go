package desktop

import (
	"unicode"
	"unsafe"
)

// proof is a small picture off the screen. Single characters are drawn on it
// to find those that nobody could tell apart from another one, or from nothing.
// Which ones that are depends on the fonts of this computer, so a list of them
// would never be right.
type proof struct {
	bitmap uintptr
	pixels []byte // belongs to the bitmap
	ascii  [styleCount][]drawn
	known  map[proofKey]bool
}

type proofKey struct {
	style textStyle
	r     rune
}

// drawn is what a character looks like behind an "a".
type drawn struct {
	pixels []byte
	width  int
}

// makeProof prepares the picture and selects it into the measuring context.
func (s *screen) makeProof() {
	tallest := 0
	for _, h := range s.heights {
		tallest = max(tallest, h)
	}
	width, height := 5*tallest, 2*tallest
	head := bitmapHeader{width: int32(width), height: int32(-height), planes: 1, bits: 32}
	head.size = uint32(unsafe.Sizeof(head))
	var pixels unsafe.Pointer
	s.proof = proof{known: map[proofKey]bool{}}
	s.proof.bitmap, _, _ = procCreateDIBSection.Call(s.dc, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if s.proof.bitmap == 0 {
		return
	}
	s.proof.pixels = unsafe.Slice((*byte)(pixels), width*height*4)
	const transparent = 1
	procSelectObject.Call(s.dc, s.proof.bitmap)
	procSetBkMode.Call(s.dc, transparent)
	procSetTextColor.Call(s.dc, 0)
}

func (s *screen) sample(style textStyle, text string) (drawn, bool) {
	for i := range s.proof.pixels {
		s.proof.pixels[i] = 0xff
	}
	t, ok := shape(s.dc, s.fonts[style], style, text)
	if !ok {
		return drawn{}, false
	}
	defer t.free()
	if !t.draw(1, s.heights[style]/2, 2*s.heights[style]) {
		return drawn{}, false
	}
	return drawn{append([]byte(nil), s.proof.pixels...), t.width()}, true
}

// unclear reports whether r leaves no mark, or looks like a plain ASCII
// character. When in doubt it does.
func (s *screen) unclear(style textStyle, r rune) bool {
	if s.proof.pixels == nil {
		return true
	}
	key := proofKey{style, r}
	answer, known := s.proof.known[key]
	if !known {
		answer = s.compare(style, r)
		s.proof.known[key] = answer
	}
	return answer
}

func (s *screen) compare(style textStyle, r rune) bool {
	if s.proof.ascii[style] == nil {
		for c := ' '; c <= '~'; c++ {
			d, ok := s.sample(style, "a"+string(c))
			if !ok {
				return true
			}
			s.proof.ascii[style] = append(s.proof.ascii[style], d)
		}
	}
	got, ok := s.sample(style, "a"+string(r))
	if !ok {
		return true
	}
	empty := s.proof.ascii[style][0] // "a" and a space
	ink := difference(got.pixels, empty.pixels)
	if ink == 0 {
		return true
	}
	if unicode.In(r, unicode.Han, unicode.Hangul) {
		return false
	}
	allowed := int(float64(ink) * likeness(style, r))
	for _, other := range s.proof.ascii[style][1:] {
		apart := got.width - other.width
		if max(apart, -apart) <= s.px(1) && difference(got.pixels, other.pixels) <= allowed {
			return true
		}
	}
	return false
}

// likeness is how much of its ink a character may differ in and still count as
// a look-alike. A letter with an accent differs in little, but people see it.
func likeness(style textStyle, r rune) float64 {
	accented := r >= 0xc0 && r <= 0x17f || r >= 0x1cd && r <= 0x233 || r >= 0x1e00 && r <= 0x1eff
	switch {
	case accented:
		return 0
	case style == styleCode:
		return 0.3
	}
	return 0.15
}

func difference(a, b []byte) int {
	sum := 0
	for i := range a {
		d := int(a[i]) - int(b[i])
		sum += max(d, -d)
	}
	return sum
}
