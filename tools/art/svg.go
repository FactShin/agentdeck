package main

import (
	"fmt"
	"math"
	"strings"
)

// theme holds the colors that differ between GitHub's light and dark pages.
// The pad itself looks the same on both.
type theme struct {
	name                    string
	desk, grid, panel, edge string
	ink, dim, shadow        string
	wires                   map[string]string
}

var themes = []theme{
	{
		name: "dark", desk: "#0a0d12", grid: "#161c25", panel: "#121821", edge: "#2a3340",
		ink: "#eceff3", dim: "#95a0ae", shadow: "#000000",
		wires: map[string]string{
			"5v": "#ff6257", "3v3": "#ffb547", "gnd": "#8a95a3", "agent": "#74a9ff",
			"command": "#eceff3", "knob": "#5fe3a1", "stick": "#e795ff", "led": "#43dfe6", "screen": "#ffd9a0",
		},
	},
	{
		name: "light", desk: "#e6eaed", grid: "#d6dce1", panel: "#f6f8f9", edge: "#b4bec8",
		ink: "#10151b", dim: "#4e5966", shadow: "#5a6672",
		wires: map[string]string{
			"5v": "#cc2318", "3v3": "#a85800", "gnd": "#5b6672", "agent": "#1f5be0",
			"command": "#10151b", "knob": "#0a7a45", "stick": "#9326b8", "led": "#007a84", "screen": "#8a5a12",
		},
	},
}

// The state colors, a little lighter than the ones the lights are sent, the
// way a lit cap looks.
const (
	unlit = "#2c343f"
	white = "#ffffff"
	blue  = "#2e6bff"
	amber = "#ff9a1a"
	green = "#1fd460"
	red   = "#ff3a30"
)

type canvas struct {
	theme
	w, h        float64
	title, desc string
	defs, css   strings.Builder
	body        strings.Builder
	known       map[string]bool
}

func newCanvas(t theme, w, h float64, title, desc string) *canvas {
	c := &canvas{theme: t, w: w, h: h, title: title, desc: desc, known: map[string]bool{}}
	c.draw(box(0, 0, w, h, 22), "fill=%q", c.desk)
	return c
}

func (c *canvas) add(format string, a ...any) { fmt.Fprintf(&c.body, format, a...) }

// once adds a definition or a style rule the first time it is needed.
func (c *canvas) once(to *strings.Builder, name, text string) {
	if !c.known[name] {
		c.known[name] = true
		to.WriteString(text)
	}
}

func (c *canvas) style(format string, a ...any) {
	s := fmt.Sprintf(format, a...)
	c.once(&c.css, "css "+s, s+"\n")
}

func (c *canvas) draw(p path, format string, a ...any) {
	c.add(`<path d="%s" %s/>`, p, fmt.Sprintf(format, a...))
}

func (c *canvas) group(attrs string, draw func()) {
	c.add("<g %s>", attrs)
	draw()
	c.add("</g>")
}

type anchor int

const (
	left anchor = iota
	middle
	right
)

// write puts one line of lettering at x, with the middle of its capitals at y.
// It returns the width.
func (c *canvas) write(x, y, size float64, at anchor, color, s string) float64 {
	p, w := text(s, size, 0)
	x -= w * float64(at) / 2
	c.draw(p.moved(x, y-size/2), `class="t" stroke=%q stroke-width="%s"`, color, number(size*0.118))
	return w
}

func (c *canvas) bold(x, y, size float64, at anchor, color, s string) float64 {
	p, w := text(s, size, 1)
	x -= w * float64(at) / 2
	c.draw(p.moved(x, y-size/2), `class="t" stroke=%q stroke-width="%s"`, color, number(size*0.17))
	return w
}

// heading is the line at the top of every figure.
func (c *canvas) heading(name, about string) {
	c.bold(40, 52, 26, left, c.ink, name)
	if about != "" {
		c.write(40, 92, 17, left, c.dim, about)
	}
}

// deskGrid draws the lines on the desk that everything stands on.
func (c *canvas) deskGrid(origin point, step float64) {
	var b strings.Builder
	dx, dy := step*cos30, step/2
	n := math.Ceil(c.h/dy) + 1
	for x := origin.x - math.Ceil((origin.x+c.h*2)/dx)*dx; x < c.w+c.h*2; x += dx {
		// One line rising and one falling through every point on the top edge.
		fmt.Fprintf(&b, "M%s 0L%s %s", number(x), number(x+n*dx), number(n*dy))
		fmt.Fprintf(&b, "M%s 0L%s %s", number(x), number(x-n*dx), number(n*dy))
	}
	c.once(&c.defs, "clip", fmt.Sprintf(`<clipPath id="page"><path d="%s"/></clipPath>`, box(0, 0, c.w, c.h, 22)))
	shift := math.Mod(origin.y, dy)
	c.add(`<g clip-path="url(#page)"><path d="%s" transform="translate(0 %s)" stroke=%q fill="none"/></g>`,
		b.String(), number(shift-dy), c.grid)
}

func (c *canvas) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s" width="%s" height="%s" role="img" aria-labelledby="title desc">`,
		number(c.w), number(c.h), number(c.w), number(c.h))
	fmt.Fprintf(&b, "\n<title id=\"title\">%s</title>\n<desc id=\"desc\">%s</desc>\n", escape(c.title), escape(c.desc))
	b.WriteString("<style>\n.t{fill:none;stroke-linecap:round;stroke-linejoin:round}\n")
	b.WriteString(c.css.String())
	b.WriteString("@media (prefers-reduced-motion:reduce){*{animation:none!important}}\n</style>\n")
	if c.defs.Len() > 0 {
		fmt.Fprintf(&b, "<defs>%s</defs>\n", c.defs.String())
	}
	b.WriteString(c.body.String())
	b.WriteString("\n</svg>\n")
	return b.String()
}

func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
