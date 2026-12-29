package desktop

// color is 0xRRGGBB.
type color uint32

type palette struct {
	back, text, dim       color
	codeBack, code        color
	warnBack, warn        color
	accent, border, track color
}

var (
	lightColors = palette{
		back: 0xffffff, text: 0x1a1a1a, dim: 0x545454,
		codeBack: 0xf1f1f1, code: 0x101010,
		warnBack: 0xfff1d6, warn: 0x6b3a00,
		accent: 0xb85f00, border: 0xb4b4b4, track: 0xdedede,
	}
	darkColors = palette{
		back: 0x202020, text: 0xf5f5f5, dim: 0xbdbdbd,
		codeBack: 0x111111, code: 0xffffff,
		warnBack: 0x43300f, warn: 0xffd796,
		accent: 0xff8c00, border: 0x5a5a5a, track: 0x3d3d3d,
	}
)

func (p palette) textColor(s textStyle) color {
	switch s {
	case styleCode:
		return p.code
	case styleWarning:
		return p.warn
	case styleDim:
		return p.dim
	}
	return p.text
}

func (p palette) boxColor(s textStyle) color {
	if s == styleWarning {
		return p.warnBack
	}
	return p.codeBack
}
