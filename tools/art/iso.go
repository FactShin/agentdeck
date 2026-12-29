package main

import (
	"fmt"
	"math"
	"strings"
)

const cos30 = 0.8660254

// space is a drawing in three dimensions, seen from above at an angle. One
// unit is the distance between two keys. X runs away to the upper right, y
// comes closer to the lower right, z is up.
type space struct {
	*canvas
	at   point   // where 0, 0, 0 is on the page
	unit float64 // size of one unit
}

func (s space) p(x, y, z float64) point {
	return point{s.at.x + (x+y)*cos30*s.unit, s.at.y + (y-x)/2*s.unit - z*s.unit}
}

// flat lays a drawing made in units on the level z.
func (s space) lay(p path, z float64) path {
	return p.mapped(func(q point) point { return s.p(q.x, q.y, z) })
}

// upright returns the transform of a wall that runs along x at depth y, for
// things such as a window. One page unit there is one unit here.
func (s space) wall(x, y, z, scale float64) string {
	o := s.p(x, y, z)
	k := s.unit * scale
	return fmt.Sprintf(`transform="matrix(%s %s 0 %s %s %s)"`,
		ratio(cos30*k), ratio(-k/2), ratio(k), number(o.x), number(o.y))
}

func (s space) floor(x, y, z, scale float64) string {
	o := s.p(x, y, z)
	k := s.unit * scale
	return fmt.Sprintf(`transform="matrix(%s %s %s %s %s %s)"`,
		ratio(cos30*k), ratio(-k/2), ratio(cos30*k), ratio(k/2), number(o.x), number(o.y))
}

func ratio(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", v), "0"), ".")
}

// shade returns a fill for the sides of a solid: the left side, then the
// front, with the corner between them at the given part of the width.
func (c *canvas) shade(corner float64, sideLeft, sideFront string) string {
	id := fmt.Sprintf("s%d%s%s", int(corner*100), strings.Trim(sideLeft, "#"), strings.Trim(sideFront, "#"))
	c.once(&c.defs, id, fmt.Sprintf(`<linearGradient id="%s"><stop offset="%s" stop-color="%s"/><stop offset="%s" stop-color="%s"/></linearGradient>`,
		id, ratio(max(0, corner-0.09)), sideLeft, ratio(min(1, corner+0.09)), sideFront))
	return "url(#" + id + ")"
}

// tube is the fill of a round metal side.
func (c *canvas) tube(name string, stops ...string) string {
	var b strings.Builder
	for i, s := range stops {
		fmt.Fprintf(&b, `<stop offset="%s" stop-color="%s"/>`, ratio(float64(i)/float64(len(stops)-1)), s)
	}
	c.once(&c.defs, name, fmt.Sprintf(`<linearGradient id="%s">%s</linearGradient>`, name, b.String()))
	return "url(#" + name + ")"
}

// solid draws a shape pulled up from z0 to z1. The top may be a smaller shape.
func (s space) solid(foot, top path, z0, z1 float64, sides, cover, edge string) {
	f, t := s.lay(foot, z0), s.lay(top, z1)
	s.draw(hull(f, t), "fill=%q", sides)
	s.draw(t, "fill=%q stroke=%q stroke-width=\"1.2\"", cover, edge)
}

func square(x, y, w, d, r float64) path { return box(x-w/2, y-d/2, w, d, r) }

// ------------------------------------------------------------- the parts ---

const (
	capFoot = 0.92
	capTop  = 0.66
	capHigh = 0.44
	bodyTop = 0.5 // the height of the body
)

// rings are the light that rises from a lit key. They take the color of the
// group they are in.
func (s space) rings(x, y, w, z float64, count int, class string) {
	s.group(fmt.Sprintf(`class="%s" fill="none" stroke="currentColor" stroke-width="%s"`, class, number(s.unit*0.028)), func() {
		for i := range count {
			lift := 0.16 + 0.17*float64(i)
			fade := math.Pow(1-float64(i)/float64(count), 1.4)
			grow := 0.02 * float64(i)
			s.draw(s.lay(square(x, y, w-0.12+grow, 0.88+grow, 0.2), z+lift), `opacity="%s" style="--i:%d"`, ratio(fade*0.9), i)
		}
	})
}

// glow is light on the surface around a key.
func (s space) glow(x, y, w, z float64) {
	s.group(`fill="currentColor"`, func() {
		for i := range 5 {
			g := 0.16 + 0.17*float64(i)
			s.draw(s.lay(square(x, y, w+g, 1+g, 0.2+g/2), z), `opacity=".075"`)
		}
	})
}

// agentKey is a clear cap with a light under it. The color of the group it is
// in is the color of the light.
func (s space) agentKey(x, y, z float64, legend string) {
	foot, top := square(x, y, capFoot, capFoot, 0.13), square(x, y, capTop, capTop, 0.12)
	f, t := s.lay(foot, z), s.lay(top, z+capHigh)
	h := hull(f, t)
	s.draw(h, `fill="currentColor"`)
	s.once(&s.defs, "smoke", `<linearGradient id="smoke"><stop offset=".41" stop-color="#05070a" stop-opacity=".62"/><stop offset=".59" stop-color="#05070a" stop-opacity=".34"/></linearGradient>`)
	s.draw(h, `fill="url(#smoke)"`)
	s.draw(t, `fill="currentColor"`)
	s.draw(t, `fill="#fff" fill-opacity=".16" stroke="#fff" stroke-opacity=".6" stroke-width="%s"`, number(s.unit*0.018))
	s.legend(x, y, z+capHigh, 0.34, legend, "#05070a", 0.72)
}

func (s space) legend(x, y, z, size float64, legend, color string, opacity float64) {
	p, w := icon(legend)
	if p == nil {
		p, w = text(legend, capHeight, 0)
	}
	f := size / capHeight
	p = p.scaled(f).moved(x-w*f/2, y-size/2)
	s.draw(s.lay(p, z), `class="t" stroke=%q stroke-opacity="%s" stroke-width="%s"`, color, ratio(opacity), number(s.unit*size*0.15))
}

// icon returns the drawing on a command key, on the same scale as letters.
func icon(name string) (path, float64) {
	d := map[string]string{
		"effort":  "M1 20 V14 M8 20 V8 M15 20 V1",
		"approve": "M0 11 L6.5 18 L18 3",
		"decline": "M1 2 L17 18 M17 2 L1 18",
		"new":     "M9 1 V19 M0 10 H18",
		"talk":    "M5 5 A4 4 0 0 1 13 5 V9 A4 4 0 0 1 5 9 Z M0 9 A9 9 0 0 0 18 9 M9 18 V22 M5 22 H13",
		"enter":   "M18 2 V8 A4 4 0 0 1 14 12 H1 M6.5 6 L0.5 12 L6.5 18",
	}[name]
	if d == "" {
		return nil, 0
	}
	return parse(d), map[string]float64{"effort": 16}[name] + map[bool]float64{true: 0, false: 18}[name == "effort"]
}

// commandKey is a solid ivory cap, w units wide.
func (s space) commandKey(x, y, z, w float64, legend string) {
	foot := square(x, y, capFoot+w-1, capFoot, 0.13)
	top := square(x, y, capTop+w-1, capTop, 0.12)
	s.solid(foot, top, z, z+capHigh, s.shade(1/(w+1), "#a39d90", "#cbc5b7"), "#f1ede3", "#ffffff")
	s.legend(x, y, z+capHigh, 0.32, legend, "#1b2028", 1)
}

// knob is an aluminium knob. The mark on it turns with class "turn".
func (s space) knob(x, y, z float64) {
	round := func(r, z float64) path { return s.lay(circle(x, y, r), z) }
	s.draw(round(0.49, z), `fill="#0b0e13"`)
	side := s.tube("metal", "#565d66", "#aab1b9", "#e8ebee", "#8b929b", "#c3c8ce", "#5d646d")
	s.draw(hull(round(0.43, z+0.03), round(0.4, z+0.62)), "fill=%q", side)
	for i := range 15 { // the grip
		a := math.Pi*float64(i)/15 + math.Pi/4 + 0.1
		px, py := x-math.Sin(a-math.Pi/2)*0.42, y+math.Cos(a-math.Pi/2)*0.42
		p, q := s.p(px, py, z+0.1), s.p(x+(px-x)*0.95, y+(py-y)*0.95, z+0.56)
		s.draw(path{{'M', []point{p}}, {'L', []point{q}}}, `stroke="#1b2028" stroke-opacity=".45" stroke-width="%s"`, number(s.unit*0.022))
	}
	s.draw(round(0.4, z+0.62), `fill="#d9dde1" stroke="#fff" stroke-width="1.2"`)
	s.draw(round(0.31, z+0.62), `fill="#c4c9cf"`)
	s.group(s.floor(x, y, z+0.62, 0.01), func() {
		s.add(`<path class="turn" d="M0 -12V-28" stroke="#10151b" stroke-width="7" stroke-linecap="round"/>`)
	})
}

// stick is a small thumb stick. Its cap moves with class "lean".
func (s space) stick(x, y, z float64) {
	round := func(r, z float64) path { return s.lay(circle(x, y, r), z) }
	s.draw(round(0.47, z), `fill="#0b0e13" stroke="#3a4552" stroke-width="1.2"`)
	s.draw(round(0.33, z+0.02), `fill="#1a2029"`)
	s.group(`class="lean"`, func() {
		s.draw(hull(round(0.13, z+0.02), round(0.11, z+0.4)), `fill="#2b333e"`)
		side := s.tube("rubber", "#14191f", "#39424e", "#4a5461", "#252d37", "#171c23")
		s.draw(hull(round(0.31, z+0.38), round(0.33, z+0.47)), "fill=%q", side)
		s.draw(round(0.33, z+0.47), `fill="#2d3641" stroke="#5a6675" stroke-width="1.2"`)
		s.draw(round(0.21, z+0.47), `fill="#232b35"`)
	})
}

// place is one control of the pad, where column and row start at 0.
type place struct {
	id       string
	col, row float64
	wide     float64
	legend   string
}

// pad is the whole layout. It is in the order things have to be drawn in, the
// ones furthest away first.
var pad = []place{
	{"stick", 3, 0, 1, ""},
	{"a2", 2, 0, 1, "2"},
	{"a6", 3, 1, 1, "6"},
	{"a1", 1, 0, 1, "1"},
	{"a5", 2, 1, 1, "5"},
	{"c4", 3, 2, 1, "new"},
	{"knob", 0, 0, 1, ""},
	{"a4", 1, 1, 1, "4"},
	{"c3", 2, 2, 1, "decline"},
	{"c6", 3, 3, 1, "enter"},
	{"a3", 0, 1, 1, "3"},
	{"c2", 1, 2, 1, "approve"},
	{"c5", 1.5, 3, 2, "talk"},
	{"c1", 0, 2, 1, "effort"},
}

// deck draws the pad with its left corner at 0, 0. Every control is in a group
// with its id as class, and agent keys get rings.
func (s space) deck(ringCount int, color map[string]string) {
	const size, edge = 4.5, 0.75
	body := box(0, 0, size, size, 0.42)
	for i := range 5 { // the shadow
		g := 0.06 * float64(i)
		s.draw(s.lay(box(-g, -g+0.12, size+2*g, size+2*g, 0.5+g), 0), `fill=%q opacity=".12"`, s.shadow)
	}
	s.solid(body, body, 0, bodyTop, s.shade(0.5, "#0f141b", "#252d38"), "#1a212b", "#4a5665")
	s.draw(s.lay(box(0.13, 0.13, size-0.26, size-0.26, 0.32), bodyTop), `fill="#141a22" stroke="#2b3542" stroke-width="1"`)
	// The empty place carries the name.
	name, w := text("agentdeck", 0.115, 0)
	s.draw(s.lay(name.moved(edge-w/2, edge+3-0.06), bodyTop), `class="t" stroke="#77828f" stroke-width="%s"`, number(s.unit*0.017))
	s.group(`class="glows"`, func() {
		for _, p := range pad {
			if p.id[0] == 'a' {
				s.group(fmt.Sprintf(`class="%s" color="%s"`, p.id, color[p.id]), func() { s.glow(edge+p.col, edge+p.row, 1, bodyTop) })
			}
		}
	})
	for _, p := range pad {
		x, y := edge+p.col, edge+p.row
		switch {
		case p.id == "knob":
			s.knob(x, y, bodyTop)
		case p.id == "stick":
			s.stick(x, y, bodyTop)
		case p.id[0] == 'a':
			s.group(fmt.Sprintf(`class="%s" color="%s"`, p.id, color[p.id]), func() {
				s.group(fmt.Sprintf(`class="press-%s"`, p.id), func() { s.agentKey(x, y, bodyTop, p.legend) })
				if ringCount > 0 {
					s.rings(x, y, 1, bodyTop+capHigh, ringCount, "rings")
				}
			})
		default:
			s.group(fmt.Sprintf(`class="press-%s"`, p.id), func() { s.commandKey(x, y, bodyTop, p.wide, p.legend) })
		}
	}
}

// cable draws a cable on the desk with light running through it.
func (s space) cable(p path, width float64, running bool) {
	s.draw(p.moved(0, width*0.45), `fill="none" stroke=%q stroke-opacity=".3" stroke-width="%s" stroke-linecap="round"`, s.shadow, number(width*1.25))
	s.draw(p, `fill="none" stroke="#39434f" stroke-width="%s" stroke-linecap="round"`, number(width))
	s.draw(p, `fill="none" stroke="#5f6c7b" stroke-width="%s" stroke-linecap="round" transform="translate(0 %s)"`, number(width*0.35), number(-width*0.2))
	if running {
		s.style(`.run{stroke-dasharray:26 174;animation:run 2.4s linear infinite}@keyframes run{from{stroke-dashoffset:200}to{stroke-dashoffset:0}}`)
		s.draw(p, `class="run" fill="none" stroke="#fff" stroke-width="%s" stroke-linecap="round"`, number(width*0.42))
	}
}

// window draws an upright window with a light in the color of a key's class.
func (s space) window(x, y, z, w, h float64, class, color, title string, lines []float64) {
	s.draw(s.lay(box(x-0.05, y-0.02, w+0.1, 0.3, 0.1), 0), `fill=%q opacity=".28"`, s.shadow)
	face := map[string]string{"dark": "#18202b", "light": "#fbfcfd"}[s.name]
	side := map[string]string{"dark": "#080b0f", "light": "#a9b4be"}[s.name]
	text1 := map[string]string{"dark": "#3a4655", "light": "#ccd4db"}[s.name]
	outline := box(0, -h*100, w*100, h*100, 14)
	for i := range 5 {
		s.group(s.wall(x, y-0.1+0.02*float64(i), z, 0.01), func() { s.draw(outline, "fill=%q", side) })
	}
	s.group(s.wall(x, y, z, 0.01), func() {
		s.draw(outline, `fill=%q stroke=%q stroke-width="1.5"`, face, s.edge)
		s.write(48, -h*100+28, 19, left, s.ink, title)
		s.draw(path{{'M', []point{{0, -h*100 + 52}}}, {'L', []point{{w * 100, -h*100 + 52}}}}, `stroke=%q stroke-width="1.5"`, s.edge)
		s.group(fmt.Sprintf(`class="%s" color="%s"`, class, color), func() {
			s.draw(circle(26, -h*100+28, 8), `fill="currentColor"`)
			s.draw(circle(26, -h*100+28, 13), `fill="currentColor" opacity=".28"`)
			for i, l := range lines {
				yy := -h*100 + 72 + 24*float64(i)
				if i == len(lines)-1 {
					s.draw(box(20, yy, l*100, 12, 6), `fill="currentColor"`)
				} else {
					s.draw(box(20, yy, l*100, 12, 6), "fill=%q", text1)
				}
			}
		})
	})
}
