package main

import "fmt"

// wire draws a wire with a gap around it, so that a wire which crosses another
// one is seen to pass over it.
func (c *canvas) wire(kind string, live bool, r float64, pts ...point) {
	p := route(r, pts...)
	c.draw(p, `fill="none" stroke=%q stroke-width="11"`, c.desk)
	c.draw(p, `fill="none" stroke=%q stroke-width="4" stroke-linecap="round" stroke-linejoin="round"`, c.wires[kind])
	if live {
		spark := map[string]string{"dark": "#ffffff", "light": "#10151b"}[c.name]
		if kind == "command" {
			spark = "#7d8894"
		}
		c.style(".sig{stroke-dasharray:5 65;opacity:0;animation:sig 2s linear infinite}@keyframes sig{from{stroke-dashoffset:70;opacity:1}to{stroke-dashoffset:0;opacity:1}}")
		c.draw(p, `class="sig" fill="none" stroke=%q stroke-width="5" stroke-linecap="round"`, spark)
	}
}

func (c *canvas) dot(p point, kind string) { c.draw(circle(p.x, p.y, 6.5), "fill=%q", c.wires[kind]) }

// tag is a small flag at the end of a wire that says where it goes.
func (c *canvas) tag(x, y float64, at anchor, kind, s string) float64 {
	const size = 15.0
	_, w := text(s, size, 1)
	w += 26
	x0 := x - w*float64(at)/2
	c.draw(box(x0, y-16, w, 32, 16), "fill=%q", c.wires[kind])
	c.bold(x0+13, y, size, left, c.desk, s)
	return w
}

// board draws the Pico 2 from above with its top pins at y. Pins 1 to 20 run
// down the left side and 40 to 21 down the right.
type board struct {
	*canvas
	x, y, w, pitch float64
	used           map[int]bool // the pins with a wire
}

func (b board) pin(n int) point {
	if n <= 20 {
		return point{b.x + 14, b.y + b.pitch*float64(n-1)}
	}
	return point{b.x + b.w - 14, b.y + b.pitch*float64(40-n)}
}

func (b board) draw() {
	h := b.pitch*19 + 52
	c := b.canvas
	c.lift(b.x, b.y-26, b.w, h, 16)
	c.draw(box(b.x, b.y-26, b.w, h, 16), `fill="#0f5a3c" stroke="#2c8a63" stroke-width="2"`)
	c.draw(box(b.x+b.w/2-30, b.y-58, 60, 40, 7), `fill="#c6ccd2" stroke="#8b949e" stroke-width="2"`)
	c.write(b.x+b.w/2, b.y-40, 12.5, middle, "#30363d", "USB")
	c.draw(box(b.x+b.w/2-24, b.y+b.pitch*7, 48, 48, 6), `fill="#11161c"`)
	c.write(b.x+b.w/2, b.y+b.pitch*7+24, 10, middle, "#8b95a1", "2350")
	c.group(fmt.Sprintf(`transform="translate(%s %s) rotate(-90)"`, number(b.x+b.w/2), number(b.y+b.pitch*14.6)), func() {
		c.bold(0, 0, 17, middle, "#a9dcc4", "Pico 2")
	})
	names := map[int]string{}
	for n, p := range physical {
		names[p] = fmt.Sprintf("GP%d", n)
	}
	for n, s := range power {
		names[n] = s
	}
	for n := 1; n <= 40; n++ {
		p := b.pin(n)
		fill, ink, label := "#0b4630", "#6fae93", "#6fae93"
		if b.used[n] {
			fill, ink, label = "#f4d78c", "#2b2310", "#ffffff"
		}
		c.draw(circle(p.x, p.y, 12.5), `fill=%q stroke="#d9b45c" stroke-width="1.5"`, fill)
		c.write(p.x, p.y, 10.5, middle, ink, fmt.Sprint(n))
		if n <= 20 {
			c.write(p.x+21, p.y, 13, left, label, names[n])
		} else {
			c.write(p.x-21, p.y, 13, right, label, names[n])
		}
	}
}

// lift draws the soft shadow under a flat part.
func (c *canvas) lift(x, y, w, h, r float64) {
	for i := range 4 {
		g := 3 * float64(i)
		c.draw(box(x-g, y-g+7, w+2*g, h+2*g, r+g), `fill=%q opacity=".1"`, c.shadow)
	}
}

// part is a labelled box for something that is wired to the board.
func (c *canvas) part(x, y, w, h float64, name string) {
	c.lift(x, y, w, h, 14)
	c.draw(box(x, y, w, h, 14), `fill=%q stroke=%q stroke-width="2"`, c.panel, c.edge)
	if name != "" {
		c.bold(x+w/2, y+h/2, 17, middle, c.ink, name)
	}
}

func wiring(t theme) *canvas {
	c := newCanvas(t, 800, 1390, "The whole pad", "")
	c.heading("The whole pad", "The Pico 2 from above. Its solder side is mirrored.")
	b := board{canvas: c, x: 284, y: 176, w: 220, pitch: 34, used: map[int]bool{}}
	use := func(part string) point {
		_, n := pin(part)
		b.used[n] = true
		return b.pin(n)
	}
	ground := func(n int) point { b.used[n] = true; return b.pin(n) }
	edge := func(p point, x float64) point { return point{x, p.y} }

	// The keys, each in line with its pin.
	const bus = 62.0
	keysGround := ground(13)
	var first, last point
	type key struct {
		name string
		at   point
	}
	var keys []key
	for i := 1; i <= 6; i++ {
		for _, side := range []string{"A", "C"} {
			name := fmt.Sprint(side, i)
			kind := map[string]string{"A": "agent", "C": "command"}[side]
			p := use(name)
			keys = append(keys, key{name, p})
			c.wire(kind, true, 0, edge(p, 214), p)
			if first.y == 0 || p.y < first.y {
				first = p
			}
			last.y = max(last.y, p.y)
		}
	}
	c.wire("gnd", false, 0, point{bus, first.y}, point{bus, last.y})
	c.wire("gnd", false, 0, point{bus, keysGround.y}, keysGround)
	c.dot(point{bus, keysGround.y}, "gnd")
	for _, k := range keys {
		c.wire("gnd", false, 0, point{bus, k.at.y}, point{124, k.at.y})
		c.dot(point{bus, k.at.y}, "gnd")
		if k.name[0] == 'A' {
			c.draw(box(118, k.at.y-14, 100, 28, 8), `fill="#2e6bff" stroke="#9cbcff" stroke-width="1.5"`)
			c.bold(168, k.at.y, 14.5, middle, "#ffffff", k.name)
		} else {
			c.draw(box(118, k.at.y-14, 100, 28, 8), `fill="#f1ede3" stroke="#a39d90" stroke-width="1.5"`)
			c.bold(168, k.at.y, 14.5, middle, "#1b2028", k.name)
		}
	}
	c.write(bus, first.y-30, 14, middle, c.dim, "GND")

	// Power for the lights runs down the right edge.
	vbus, gnd := b.pin(40), ground(38)
	b.used[40] = true
	const railGround, rail5 = 742.0, 772.0
	const top, bottom = 1158.0, 1300.0 // the rails of the lights
	c.wire("5v", false, 14, vbus, edge(vbus, rail5), point{rail5, bottom}, point{108, bottom})
	c.wire("gnd", false, 14, gnd, edge(gnd, railGround), point{railGround, top}, point{108, top})
	c.write(640, vbus.y-17, 14, middle, c.dim, "5 V to the lights")
	c.write(626, gnd.y-17, 14, middle, c.dim, "GND")

	// The stick.
	v33, agnd := b.pin(36), ground(33)
	b.used[36] = true
	x, y, click := use("stick X"), use("stick Y"), use("stick click")
	const sx = 590.0
	sw := y.y + 102
	c.wire("stick", true, 14, point{sx, sw}, point{566, sw}, point{566, click.y}, click)
	c.wire("3v3", false, 0, v33, edge(v33, sx))
	c.wire("gnd", false, 0, agnd, edge(agnd, sx))
	c.wire("stick", true, 0, y, edge(y, sx))
	c.wire("stick", true, 0, x, edge(x, sx))
	c.part(sx, v33.y-26, 122, sw-v33.y+52, "")
	for _, l := range []struct {
		y float64
		s string
	}{{v33.y, "+5V"}, {agnd.y, "GND"}, {y.y, "VRy"}, {x.y, "VRx"}, {sw, "SW"}} {
		c.draw(circle(sx, l.y, 6), "fill=%q", c.ink)
		c.write(sx+15, l.y, 14, left, c.ink, l.s)
	}
	c.group(fmt.Sprintf(`transform="translate(%s %s) rotate(90)"`, number(sx+98), number((v33.y+sw)/2)), func() {
		c.bold(0, 0, 17, middle, c.ink, "Stick")
	})
	c.write(sx+61, sw+48, 13.5, middle, c.wires["3v3"], "+5V gets 3V3!")

	// The light data goes through the level shifter.
	data := use("LED data")
	const chipX, chipY = 572.0, 926.0
	c.wire("led", true, 14, data, edge(data, 542), point{542, chipY + 30}, point{chipX, chipY + 30})
	c.wire("5v", false, 0, point{rail5, chipY + 30}, point{chipX + 136, chipY + 30})
	c.wire("gnd", false, 0, point{railGround, chipY + 92}, point{chipX + 136, chipY + 92})
	c.dot(point{rail5, chipY + 30}, "5v")
	c.dot(point{railGround, chipY + 92}, "gnd")
	c.wire("led", true, 14, point{chipX, chipY + 92}, point{346, chipY + 92}, point{346, 1120}, point{34, 1120}, point{34, (top + bottom) / 2}, point{70, (top + bottom) / 2})
	c.part(chipX, chipY, 136, 122, "")
	c.write(chipX+68, chipY+61, 14, middle, c.ink, "74AHCT125")
	c.write(chipX+12, chipY+30, 13, left, c.dim, "2")
	c.write(chipX+12, chipY+92, 13, left, c.dim, "3")
	c.write(chipX+125, chipY+30, 13, right, c.dim, "14")
	c.write(chipX+125, chipY+92, 13, right, c.dim, "7")
	c.resistor(point{452, chipY + 92}, 0, "#e07b1f", "#e07b1f", "#6b3f1d", "#c9a227")
	c.write(452, chipY+66, 14, middle, c.ink, "330 Ω")

	// The knob.
	common := ground(18)
	ka, kb, kc := use("knob A"), use("knob B"), use("knob click")
	const ky = 926.0
	c.wire("gnd", false, 14, common, point{118, common.y}, point{118, ky})
	c.wire("gnd", false, 10, point{118, ky - 34}, point{76, ky - 34}, point{76, ky})
	c.dot(point{118, ky - 34}, "gnd")
	c.wire("knob", true, 14, ka, point{160, ka.y}, point{160, ky})
	c.wire("knob", true, 14, kb, point{202, kb.y}, point{202, ky})
	c.wire("knob", true, 14, kc, point{518, kc.y}, point{518, ky - 44}, point{244, ky - 44}, point{244, ky})
	c.part(48, ky, 224, 150, "")
	for _, l := range []struct {
		x float64
		s string
	}{{76, "E"}, {118, "C"}, {160, "A"}, {202, "B"}, {244, "D"}} {
		c.draw(circle(l.x, ky, 6), "fill=%q", c.ink)
		c.write(l.x, ky+24, 14, middle, c.ink, l.s)
	}
	c.draw(circle(108, ky+92, 38), `fill="#aab1b9"`)
	c.draw(circle(108, ky+92, 30), `fill="#d9dde1"`)
	c.style(".spin{animation:spin 7s ease-in-out infinite}@keyframes spin{0%%,100%%{transform:rotate(-60deg)}50%%{transform:rotate(70deg)}}")
	c.group(fmt.Sprintf(`transform="translate(108 %s)"`, number(ky+92)), func() {
		c.add(`<path class="spin" d="M0 -12V-25" stroke="#10151b" stroke-width="7" stroke-linecap="round"/>`)
	})
	c.bold(165, ky+82, 17, left, c.ink, "Knob")
	c.write(165, ky+108, 13.5, left, c.dim, "D, E: click")

	// The lights.
	mid := (top + bottom) / 2
	for i := range 6 {
		x := 108 + 118*float64(i)
		if i > 0 {
			c.wire("led", true, 0, point{x - 80, mid}, point{x - 36, mid})
		}
		c.wire("gnd", false, 0, point{x, top}, point{x, mid - 34})
		c.wire("5v", false, 0, point{x, mid + 34}, point{x, bottom})
		c.dot(point{x, top}, "gnd")
		c.dot(point{x, bottom}, "5v")
		c.led(point{x, mid}, 72, []string{blue, amber, green, white, blue, red}[i], i)
		c.bold(x, bottom+30, 14.5, middle, c.ink, fmt.Sprintf("A%d", i+1))
	}
	c.write(400, 1364, 15, middle, c.dim, "The chip and the lights need a few more parts. See their close-up.")
	b.draw()

	c.desc = "Wiring of the whole pad. " + pinSentence() + " Every key also goes to GND. The stick's +5V goes to 3V3 on pin 36 and its GND to pin 33. The LED data goes through a 74AHCT125 and a 330 ohm resistor. The LEDs get 5 V from VBUS on pin 40 and GND from pin 38."
	return c
}

// pinSentence lists the pins in words, for people who cannot see the picture.
func pinSentence() string {
	s := ""
	for _, p := range []string{"A1", "A2", "A3", "A4", "A5", "A6", "C1", "C2", "C3", "C4", "C5", "C6",
		"knob A", "knob B", "knob click", "stick click", "stick X", "stick Y", "LED data"} {
		name, n := pin(p)
		if s != "" {
			s += ", "
		}
		s += fmt.Sprintf("%s: %s (pin %d)", p, name, n)
	}
	return s + "."
}

// resistor lies along a wire, turned by the angle in degrees.
func (c *canvas) resistor(p point, angle int, bands ...string) {
	c.group(fmt.Sprintf(`transform="translate(%s %s) rotate(%d)"`, number(p.x), number(p.y), angle), func() {
		c.draw(box(-34, -13, 68, 26, 11), `fill="#e3cfa4" stroke="#a88f5c" stroke-width="1.5"`)
		for i, b := range bands {
			x := -21 + 12*float64(i)
			if i == len(bands)-1 {
				x += 6
			}
			c.draw(box(x, -13, 6, 26, 0), "fill=%q", b)
		}
	})
}

// led is one WS2812B from above.
func (c *canvas) led(p point, size float64, color string, i int) {
	c.style(".on{animation:on 3.6s ease-in-out infinite;animation-delay:calc(var(--i)*.3s)}@keyframes on{0%%,55%%,100%%{opacity:.35}12%%,30%%{opacity:1}}")
	c.lift(p.x-size/2, p.y-size/2, size, size, 8)
	c.draw(box(p.x-size/2, p.y-size/2, size, size, 8), `fill="#f3f4f5" stroke="#aeb6bf" stroke-width="2"`)
	c.draw(circle(p.x, p.y, size*0.37), `fill="#cfd5da"`)
	c.draw(circle(p.x, p.y, size*0.37), `class="on" style="--i:%d" fill=%q stroke="#8b949e" stroke-opacity=".5"`, i, color)
}
