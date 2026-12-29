package main

import (
	"fmt"
)

// end draws the label a wire of a close-up leads to: what is printed at the
// pin and the number of the pin.
func (c *canvas) end(x, y, w float64, kind, name, sub string) {
	c.draw(box(x, y-27, w, 54, 12), `fill=%q stroke=%q stroke-width="2.5"`, c.panel, c.wires[kind])
	c.bold(x+18, y, 19, left, c.wires[kind], name)
	c.write(x+w-16, y, 15, right, c.dim, sub)
}

func (c *canvas) pinEnd(x, y, w float64, kind, part string) {
	name, n := pin(part)
	c.end(x, y, w, kind, name, fmt.Sprintf("pin %d", n))
}

func switchClose(t theme) *canvas {
	c := newCanvas(t, 800, 800, "One key",
		"The underside of a switch. One of its two metal pins goes to the key's GP pin, here "+pinText("A1")+" for key A1. The other goes to any GND pin. It does not matter which is which. Up, the pin reads high. Pressed, it reads low.")
	c.heading("One key, from below", "All twelve are wired like this. Either pin can go to GND.")
	const x, y, k = 220.0, 290.0, 17.5 // k is one millimetre
	mm := func(dx, dy float64) point { return point{x + dx*k, y + dy*k} }
	half := 7.0 * k
	c.lift(x-half, y-half, 2*half, 2*half, 14)
	c.draw(box(x-half-9, y-half-9, 2*half+18, 2*half+18, 16), `fill="#2b333e"`)
	c.draw(box(x-half, y-half, 2*half, 2*half, 12), `fill="#1a2029" stroke="#4a5665" stroke-width="2"`)
	c.draw(circle(x, y, 2*k), `fill="#3a4552" stroke="#5f6c7b" stroke-width="2"`)
	for _, dx := range []float64{-5.08, 5.08} {
		p := mm(dx, 0)
		c.draw(circle(p.x, p.y, 0.85*k), `fill="#3a4552" stroke="#5f6c7b" stroke-width="2"`)
	}
	c.draw(box(x-2.6*k, y+3.9*k, 5.2*k, 2.3*k, 6), `fill="#0b0e13" stroke="#3a4552" stroke-width="1.5"`)
	c.write(x, y+5.05*k, 12, middle, "#95a0ae", "light")
	a, g := mm(3.81, -2.54), mm(-2.54, -5.08) // seen from below
	c.draw(route(0, a, point{490, a.y}), `fill="none" stroke=%q stroke-width="4"`, c.wires["agent"])
	c.draw(box(431, a.y-6, 18, 12, 0), "fill=%q", c.desk)
	c.draw(route(16, g, point{g.x, 130}, point{440, 130}, point{440, 340}, point{490, 340}), `fill="none" stroke=%q stroke-width="4"`, c.wires["gnd"])
	for _, p := range []point{a, g} {
		c.draw(circle(p.x, p.y, 13), `fill="#c98b3c"`)
		c.draw(circle(p.x, p.y, 8), `fill="#f0c27a"`)
	}
	c.pinEnd(490, a.y, 260, "agent", "A1")
	c.end(490, 340, 260, "gnd", "GND", "any GND pin")
	c.write(490, a.y-50, 16, left, c.dim, "For key A1:")

	// What the pin sees.
	c.draw(path{{'M', []point{{40, 470}}}, {'L', []point{{760, 470}}}}, `stroke=%q stroke-width="2"`, c.edge)
	c.bold(40, 510, 19, left, c.ink, "What the board sees")
	c.style(".contact{animation:contact 3s ease-in-out infinite}@keyframes contact{0%%,38%%,92%%,100%%{transform:none}48%%,82%%{transform:translateY(26px)}}")
	c.style(".high{animation:high 3s step-end infinite}@keyframes high{0%%{opacity:1}44%%{opacity:.18}86%%{opacity:1}}")
	c.style(".low{animation:low 3s step-end infinite}@keyframes low{0%%{opacity:.18}44%%{opacity:1}86%%{opacity:.18}}")
	const cy = 650.0
	c.wire("agent", false, 0, point{60, cy}, point{170, cy})
	c.wire("gnd", false, 0, point{270, cy}, point{380, cy})
	c.draw(circle(170, cy, 9), "fill=%q", c.ink)
	c.draw(circle(270, cy, 9), "fill=%q", c.ink)
	c.group(`class="contact"`, func() {
		c.draw(parse("M150 610 H290 M220 610 V576"), `class="t" stroke=%q stroke-width="7"`, c.ink)
		c.draw(box(186, 556, 68, 22, 8), `fill="#f1ede3" stroke="#a39d90" stroke-width="1.5"`)
	})
	c.write(60, cy+36, 16, left, c.wires["agent"], "GP pin")
	c.write(380, cy+36, 16, right, c.wires["gnd"], "GND")
	c.group(`class="high"`, func() {
		c.draw(circle(466, 600, 11), "fill=%q", c.wires["agent"])
		c.write(494, 600, 18, left, c.ink, "Up: the pin is high")
	})
	c.group(`class="low" opacity=".999"`, func() {
		c.draw(circle(466, 660, 11), "fill=%q", c.wires["gnd"])
		c.write(494, 660, 18, left, c.ink, "Down: the pin is low")
	})
	c.write(40, 752, 15.5, left, c.dim, "The Pico's own pull-up holds the pin high. No resistor is needed.")
	return c
}

func knobClose(t theme) *canvas {
	c := newCanvas(t, 800, 860, "The knob",
		"The EC11 seen from the front, shaft towards you. The side with three pins: A to "+pinText("knob A")+", the middle pin C to GND, B to "+pinText("knob B")+". The side with two pins is the click: one to "+pinText("knob click")+", the other to GND.")
	c.heading("The knob", "EC11 from the front, with the shaft towards you")
	const x, y = 400.0, 400.0
	// Wires first, so they start under the pins.
	c.wire("knob", true, 16, point{x - 60, y - 118}, point{x - 60, 210}, point{300, 210})
	c.wire("gnd", false, 16, point{x + 60, y - 118}, point{x + 60, 210}, point{500, 210})
	c.wire("knob", true, 16, point{x - 74, y + 118}, point{x - 74, 590}, point{300, 590})
	c.wire("gnd", false, 0, point{x, y + 118}, point{x, 646})
	c.wire("knob", true, 16, point{x + 74, y + 118}, point{x + 74, 590}, point{500, 590})
	c.lift(x-105, y-105, 210, 210, 18)
	c.draw(box(x-105, y-105, 210, 210, 18), `fill="#aeb6bf" stroke="#dfe4e8" stroke-width="2"`)
	c.draw(box(x-122, y-22, 18, 44, 4), `fill="#8b949e"`)
	c.draw(box(x+104, y-22, 18, 44, 4), `fill="#8b949e"`)
	c.draw(circle(x, y, 78), `fill="#8b949e"`)
	c.draw(circle(x, y, 66), `fill="#d9dde1" stroke="#fff" stroke-width="2"`)
	c.style(".spin{animation:spin 7s ease-in-out infinite}@keyframes spin{0%%,100%%{transform:rotate(-60deg)}50%%{transform:rotate(70deg)}}")
	c.group(`transform="translate(400 400)"`, func() {
		c.add(`<path class="spin" d="M0 -30V-52" stroke="#10151b" stroke-width="10" stroke-linecap="round"/>`)
	})
	for _, l := range []struct {
		dx, dy float64
		s      string
	}{{-60, -118, "D"}, {60, -118, "E"}, {-74, 118, "A"}, {0, 118, "C"}, {74, 118, "B"}} {
		c.draw(box(x+l.dx-9, y+l.dy-16, 18, 32, 4), `fill="#f0c27a" stroke="#a8742f" stroke-width="1.5"`)
		c.bold(x+l.dx, y+l.dy*0.71, 15, middle, "#10151b", l.s)
	}
	c.pinEnd(60, 210, 240, "knob", "knob click")
	c.end(500, 210, 240, "gnd", "GND", "any GND pin")
	c.pinEnd(60, 590, 240, "knob", "knob A")
	c.pinEnd(500, 590, 240, "knob", "knob B")
	c.end(280, 673, 240, "gnd", "GND", "any GND pin")
	c.write(60, 262, 15.5, left, c.dim, "Click. D and E can")
	c.write(60, 287, 15.5, left, c.dim, "be swapped.")
	c.write(40, 765, 16, left, c.dim, "Not sure which pin is which? With a multimeter, D and E connect")
	c.write(40, 792, 16, left, c.dim, "only while you press. On the three-pin side, C is in the middle.")
	c.write(40, 819, 16, left, c.dim, "If the knob turns the wrong way, set KNOB_REVERSED = True.")
	return c
}

func stickClose(t theme) *canvas {
	c := newCanvas(t, 800, 790, "The stick",
		"The joystick module. GND to GND, pin 33. The pin marked +5V to 3V3, pin 36, never to 5 V. VRx to "+pinText("stick X")+". VRy to "+pinText("stick Y")+". SW to "+pinText("stick click")+".")
	c.heading("The stick", "Follow the printed names. Their order can differ.")
	const x, y = 40.0, 190.0
	rows := []struct{ kind, name, part string }{
		{"gnd", "GND", ""}, {"3v3", "+5V", ""}, {"stick", "VRx", "stick X"}, {"stick", "VRy", "stick Y"}, {"stick", "SW", "stick click"},
	}
	at := func(i int) float64 { return 215 + 82*float64(i) }
	for i, r := range rows {
		c.wire(r.kind, r.kind == "stick", 0, point{372, at(i)}, point{500, at(i)})
	}
	c.lift(x, y-24, 340, 426, 14)
	c.draw(box(x, y-24, 340, 426, 14), `fill="#1c2530" stroke="#4a5665" stroke-width="2"`)
	for _, p := range []point{{66, 192}, {66, 566}, {262, 192}, {262, 566}} {
		c.draw(circle(p.x, p.y, 9), "fill=%q stroke=\"#d9b45c\" stroke-width=\"3\"", c.desk)
	}
	c.draw(circle(164, 379, 104), `fill="#0b0e13" stroke="#3a4552" stroke-width="3"`)
	c.style(".sway{animation:sway 6s ease-in-out infinite}@keyframes sway{0%%,50%%,100%%{transform:none}12%%{transform:translate(20px,0)}25%%{transform:translate(0,20px)}37%%{transform:translate(-20px,0)}}")
	c.group(`class="sway"`, func() {
		c.draw(circle(164, 379, 74), `fill="#2d3641" stroke="#5a6675" stroke-width="3"`)
		c.draw(circle(164, 379, 50), `fill="#232b35"`)
	})
	for i, r := range rows {
		c.draw(box(352, at(i)-9, 34, 18, 4), `fill="#f0c27a" stroke="#a8742f" stroke-width="1.5"`)
		c.bold(342, at(i), 16, right, "#eceff3", r.name)
		switch {
		case r.part != "":
			c.pinEnd(500, at(i), 260, r.kind, r.part)
		case r.kind == "gnd":
			c.end(500, at(i), 260, "gnd", "GND", "pin 33")
		default:
			c.end(500, at(i), 260, "3v3", "3V3", "pin 36")
		}
	}
	c.draw(box(40, 640, 720, 108, 16), `fill=%q stroke=%q stroke-width="3"`, c.panel, c.wires["3v3"])
	c.bold(64, 674, 18.5, left, c.wires["3v3"], "The pin marked +5V goes to 3V3")
	c.write(64, 714, 16, left, c.ink, "With 5 V there, the stick can kill the Pico.")
	return c
}

// capacitor draws the two plates across a gap in a wire that runs down.
func (c *canvas) capacitor(p point) {
	c.draw(box(p.x-20, p.y-9, 40, 18, 0), "fill=%q", c.desk)
	c.draw(parse(fmt.Sprintf("M%f %f H%f M%f %f H%f", p.x-18, p.y-7, p.x+18, p.x-18, p.y+7, p.x+18)), `class="t" stroke=%q stroke-width="5"`, c.ink)
}

func lightsClose(t theme) *canvas {
	data, dataPin := pin("LED data")
	c := newCanvas(t, 800, 1330, "The lights",
		fmt.Sprintf("The light chain. %s, pin %d, goes to pin 2 of a 74AHCT125, with 4.7 kilohm from pin 2 to GND. Pin 3 goes through 330 ohm to DIN of the first WS2812B. DOUT of each light goes to DIN of the next. Pins 14, 13, 10 and 4 of the chip go to 5 V. Pins 1, 5, 7, 9 and 12 go to GND. Pins 6, 8 and 11 stay open. 100 nanofarad sits at the chip and at every light, and 4.7 microfarad where 5 V reaches the lights.", data, dataPin))
	c.heading("The lights", "The level shifter turns the Pico's 3.3 V signal into 5 V.")

	// The chip, notch at the top.
	const x0, x1, y0, step = 400.0, 540.0, 220.0, 56.0
	py := func(n int) float64 {
		if n > 7 {
			n = 15 - n
		}
		return y0 + step*float64(n-1)
	}
	names := []string{"1OE", "1A", "1Y", "2OE", "2A", "2Y", "GND", "3Y", "3A", "3OE", "4Y", "4A", "4OE", "VCC"}
	to := map[int]string{1: "gnd", 4: "5v", 5: "gnd", 7: "gnd", 9: "gnd", 10: "5v", 12: "gnd", 13: "5v", 14: "5v"}
	label := map[string]string{"gnd": "GND", "5v": "5 V"}
	for n := 1; n <= 14; n++ {
		kind := to[n]
		if kind == "" {
			continue
		}
		if n <= 7 {
			c.wire(kind, false, 0, point{x0, py(n)}, point{x0 - 62, py(n)})
			c.tag(x0-58, py(n), right, kind, label[kind])
		} else {
			c.wire(kind, false, 0, point{x1, py(n)}, point{x1 + 62, py(n)})
			c.tag(x1+58, py(n), left, kind, label[kind])
		}
	}
	// In and out.
	in := point{x0, py(2)}
	c.wire("led", true, 0, point{190, in.y}, in)
	c.pinEnd(28, in.y, 172, "led", "LED data")
	out := point{x0, py(3)}
	c.wire("gnd", false, 0, point{240, in.y - 8}, point{240, 160})
	c.wire("led", true, 16, out, point{180, out.y}, point{180, 640}, point{40, 640}, point{40, 900}, point{86, 900})
	c.dot(point{240, in.y}, "led")
	c.lift(x0, y0-40, x1-x0, step*6+80, 12)
	c.draw(box(x0, y0-40, x1-x0, step*6+80, 12), `fill="#1a2029" stroke="#4a5665" stroke-width="2"`)
	c.draw(parse(fmt.Sprintf("M%f %f A20 20 0 0 1 %f %f Z", 490.0, y0-40, 450.0, y0-40)), "fill=%q", c.desk)
	c.group(`transform="translate(470 388) rotate(-90)"`, func() { c.bold(0, 0, 19, middle, "#95a0ae", "74AHCT125") })
	for n := 1; n <= 14; n++ {
		open := n == 6 || n == 8 || n == 11
		fill := "#f0c27a"
		if open {
			fill = "#6b7683"
		}
		if n <= 7 {
			c.draw(box(x0-22, py(n)-10, 26, 20, 4), "fill=%q", fill)
			c.bold(x0+12, py(n)-9, 13, left, "#eceff3", fmt.Sprint(n))
			c.write(x0+12, py(n)+11, 11.5, left, "#95a0ae", names[n-1])
			if open {
				c.write(x0-34, py(n), 14.5, right, c.dim, "open")
			}
		} else {
			c.draw(box(x1-4, py(n)-10, 26, 20, 4), "fill=%q", fill)
			c.bold(x1-12, py(n)-9, 13, right, "#eceff3", fmt.Sprint(n))
			c.write(x1-12, py(n)+11, 11.5, right, "#95a0ae", names[n-1])
			if open {
				c.write(x1+34, py(n), 14.5, left, c.dim, "open")
			}
		}
	}
	c.resistor(point{240, 218}, 90, "#e8c21f", "#7a3fa0", "#c8372d", "#c9a227")
	c.tag(240, 156, middle, "gnd", "GND")
	c.write(218, 218, 15.5, right, c.ink, "4.7 kΩ")
	c.resistor(point{180, 470}, 90, "#e07b1f", "#e07b1f", "#6b3f1d", "#c9a227")
	c.write(158, 470, 15.5, right, c.ink, "330 Ω")
	// The capacitor of the chip.
	c.wire("5v", false, 0, point{722, 200}, point{722, 262})
	c.wire("gnd", false, 0, point{722, 262}, point{722, 324})
	c.tag(722, 196, middle, "5v", "5 V")
	c.tag(722, 328, middle, "gnd", "GND")
	c.capacitor(point{722, 262})
	c.write(722, 370, 15.5, middle, c.ink, "100 nF")
	c.write(722, 396, 14.5, middle, c.dim, "right at")
	c.write(722, 420, 14.5, middle, c.dim, "the chip")

	// The chain.
	const top, bottom, mid = 760.0, 1040.0, 900.0
	c.end(556, 676, 216, "5v", "VBUS", "pin 40")
	c.end(556, 1124, 216, "gnd", "GND", "pin 38")
	c.wire("5v", false, 16, point{748, 703}, point{748, top}, point{130, top})
	c.wire("gnd", false, 16, point{748, 1097}, point{748, bottom}, point{130, bottom})
	c.wire("5v", false, 0, point{700, top}, point{700, mid})
	c.wire("gnd", false, 0, point{700, mid}, point{700, bottom})
	c.dot(point{700, top}, "5v")
	c.dot(point{700, bottom}, "gnd")
	c.capacitor(point{700, mid})
	c.write(690, mid+38, 15, right, c.ink, "4.7 µF")
	for i := range 3 {
		x := 130 + 185*float64(i)
		c.wire("5v", false, 0, point{x, top}, point{x, mid - 40})
		c.wire("gnd", false, 0, point{x, mid + 40}, point{x, bottom})
		c.dot(point{x, top}, "5v")
		c.dot(point{x, bottom}, "gnd")
		{ // its capacitor
			c.wire("5v", false, 0, point{x + 92, top}, point{x + 92, 820})
			c.wire("gnd", false, 0, point{x + 92, 820}, point{x + 92, bottom})
			if i < 2 { // the data wire passes over it
				c.wire("led", true, 0, point{x + 44, mid}, point{x + 144, mid})
			}
			c.dot(point{x + 92, top}, "5v")
			c.dot(point{x + 92, bottom}, "gnd")
			c.capacitor(point{x + 92, 820})
			c.write(x+74, 796, 13.5, right, c.ink, "100 nF")
		}
		c.led(point{x, mid}, 88, []string{blue, amber, green}[i], i*2)
		c.write(x-52, mid-20, 12.5, right, c.dim, "DIN")
		c.write(x+50, mid+20, 11.5, left, c.dim, "DOUT")
		c.write(x+10, mid-56, 12.5, left, c.dim, "VDD")
		c.write(x+10, mid+58, 12.5, left, c.dim, "VSS")
		c.bold(x, bottom+34, 17, middle, c.ink, []string{"Under A1", "Under A2", "Under A6"}[i])
	}
	c.draw(box(431, mid-14, 24, 28, 0), "fill=%q", c.desk)
	for i := range 3 { // lights 3, 4 and 5 are left out here
		c.draw(circle(436+7.5*float64(i), mid, 2.6), "fill=%q", c.wires["led"])
	}
	for i, l := range []string{
		"All tags with the same name join together.",
		"Lights 3, 4 and 5 are wired like light 2.",
		"The chain ends at A6. Its DOUT stays open.",
	} {
		c.write(40, 1200+30*float64(i), 16.5, left, c.dim, l)
	}
	c.write(40, 1290, 16.5, left, c.dim, "Buy the AHCT type. A 74AHC125, without the T, will not do.")
	return c
}

func screenClose(t theme) *canvas {
	c := newCanvas(t, 800, 860, "The optional screen",
		"A 2 inch 240 by 320 ST7789 screen. VCC to 3V3, pin 36. GND to GND. DIN to "+pinText("screen DIN")+". CLK to "+pinText("screen CLK")+". CS to "+pinText("screen CS")+". DC to "+pinText("screen DC")+". RST to "+pinText("screen RST")+". BL to "+pinText("screen BL")+".")
	c.heading("The optional screen", "2 inch, 240 x 320, ST7789. The pad works without it.")
	rows := []struct{ name, part string }{
		{"VCC", ""}, {"GND", ""}, {"DIN", "screen DIN"}, {"CLK", "screen CLK"},
		{"CS", "screen CS"}, {"DC", "screen DC"}, {"RST", "screen RST"}, {"BL", "screen BL"},
	}
	at := func(i int) float64 { return 180 + 74*float64(i) }
	for i, r := range rows {
		kind := map[string]string{"VCC": "3v3", "GND": "gnd"}[r.name]
		if kind == "" {
			kind = "screen"
		}
		c.wire(kind, kind == "screen", 0, point{400, at(i)}, point{510, at(i)})
	}
	c.lift(40, 144, 372, 590, 16)
	c.draw(box(40, 144, 372, 590, 16), `fill="#1c2530" stroke="#4a5665" stroke-width="2"`)
	c.draw(box(62, 176, 260, 526, 10), `fill="#05070a" stroke="#3a4552" stroke-width="2"`)
	c.draw(box(62, 176, 260, 44, 10), "fill=%q", amber)
	for i, l := range []string{"Claude on this PC", "web-shop", "42 s left", "Asks for Bash:", "npm test"} {
		ink := "#eceff3"
		if i == 0 {
			ink = "#10151b"
		}
		c.write(78, 198+42*float64(i), 14, left, ink, l)
	}
	c.style(".caret{animation:caret 1.2s step-end infinite}@keyframes caret{0%%{opacity:1}50%%{opacity:0}}")
	c.draw(box(162, 355, 12, 20, 2), `class="caret" fill="#ff9a1a" opacity="0"`)
	for i, r := range rows {
		c.draw(box(386, at(i)-9, 34, 18, 4), `fill="#f0c27a" stroke="#a8742f" stroke-width="1.5"`)
		c.bold(380, at(i), 14, right, "#eceff3", r.name)
		switch r.name {
		case "VCC":
			c.end(510, at(i), 250, "3v3", "3V3", "pin 36")
		case "GND":
			c.end(510, at(i), 250, "gnd", "GND", "any GND pin")
		default:
			c.pinEnd(510, at(i), 250, "screen", r.part)
		}
	}
	c.write(40, 790, 16, left, c.dim, "After wiring it, set SCREEN = True in config.py.")
	return c
}

// stack is one lit key taken apart.
func stack(t theme) *canvas {
	c := newCanvas(t, 800, 920, "Inside a lit key",
		"One agent key taken apart, from top to bottom: a clear keycap, a switch with a clear housing, the plate that holds the switch, and a WS2812B light under the switch, facing up.")
	c.deskGrid(point{215, 480}, 118)
	c.heading("Inside a lit key", "")
	s := space{c, point{215, 795}, 150}
	c.style(".f1,.f2,.f3{animation:float 5s ease-in-out infinite}.f2{animation-delay:-.5s}.f3{animation-delay:-1s}@keyframes float{0%%,100%%{transform:none}50%%{transform:translateY(-12px)}}")
	sq := func(w float64, r float64) path { return square(0, 0, w, w, r) }

	// The light.
	s.draw(s.lay(sq(0.75, 0.1), 0), `fill=%q opacity=".35"`, s.shadow)
	s.group(fmt.Sprintf(`color="%s"`, amber), func() {
		s.solid(sq(0.62, 0.06), sq(0.62, 0.06), 0.02, 0.16, s.shade(0.5, "#b6bcc3", "#d9dde1"), "#f3f4f5", "#ffffff")
		s.draw(s.lay(circle(0, 0, 0.23), 0.16), `fill="currentColor" stroke="#8b949e" stroke-width="1.5"`)
		s.style(".beam{animation:beam 2.8s linear infinite;animation-delay:calc(var(--i)*-.56s)}@keyframes beam{0%%{transform:none;opacity:0}10%%{opacity:.9}85%%{opacity:.5}100%%{transform:translateY(-380px);opacity:0}}")
		for i := range 5 {
			s.draw(s.lay(circle(0, 0, 0.2), 0.3+0.5*float64(i)), `class="beam" style="--i:%d" fill="none" stroke="currentColor" stroke-width="4" opacity=".6"`, i)
		}
	})
	// The plate.
	s.group(`class="f3"`, func() {
		ring := func(z float64) string {
			return s.lay(square(0, 0, 1.45, 1.45, 0.12), z).String() + s.lay(sq(0.735, 0.02), z).String()
		}
		s.draw(hull(s.lay(square(0, 0, 1.45, 1.45, 0.12), 0.98), s.lay(square(0, 0, 1.45, 1.45, 0.12), 1.06)), "fill=%q fill-opacity=\".001\"", c.desk)
		s.add(`<path fill-rule="evenodd" d="%s" fill="#0f141b"/>`, ring(0.98))
		s.add(`<path fill-rule="evenodd" d="%s" fill="#39434f" stroke="#6b7786" stroke-width="1.5"/>`, ring(1.06))
	})
	// The switch.
	s.group(`class="f2"`, func() {
		s.draw(path{{'M', []point{s.p(-0.13, -0.27, 1.55)}}, {'L', []point{s.p(-0.13, -0.27, 1.75)}}}, `stroke="#f0c27a" stroke-width="7"`)
		s.draw(path{{'M', []point{s.p(0.2, -0.13, 1.5)}}, {'L', []point{s.p(0.2, -0.13, 1.75)}}}, `stroke="#f0c27a" stroke-width="7"`)
		s.solid(sq(0.66, 0.05), sq(0.73, 0.05), 1.7, 1.98, s.shade(0.5, "#232b35", "#39434f"), "#4a5665", "#6b7786")
		s.solid(sq(0.8, 0.06), sq(0.8, 0.06), 1.98, 2.04, s.shade(0.5, "#8d98a5", "#b9c2cb"), "#dfe5ea", "#ffffff")
		s.solid(sq(0.74, 0.06), sq(0.56, 0.08), 2.04, 2.32, s.shade(0.5, "#a7b1bc", "#d3dae0"), "#eef2f5", "#ffffff")
		s.solid(sq(0.2, 0.02), sq(0.2, 0.02), 2.32, 2.5, s.shade(0.5, "#8a2f28", "#c04a40"), "#e06a5e", "#ffb3aa")
	})
	// The cap.
	s.group(fmt.Sprintf(`class="f1" color="%s"`, amber), func() {
		s.agentKey(0, 0, 2.95, "2")
		s.rings(0, 0, 1, 2.95+capHigh, 3, "")
	})
	for _, l := range []struct {
		z          float64
		name, a, b string
	}{
		{3.15, "Clear keycap", "So the light gets out", ""},
		{2.14, "Switch, clear housing", "Any MX style switch", "with two metal pins"},
		{1.02, "Plate, 1.5 mm", "Holds the switch in a", "14 mm square hole"},
		{0.1, "WS2812B light", "Under the switch,", "facing up"},
	} {
		p := s.p(0, 0, l.z)
		c.draw(path{{'M', []point{{p.x + 150, p.y}}}, {'L', []point{{430, p.y}}}}, `stroke=%q stroke-width="2.5" stroke-dasharray="2 8" stroke-linecap="round"`, c.dim)
		c.bold(446, p.y, 20, left, c.ink, l.name)
		c.write(446, p.y+34, 16.5, left, c.dim, l.a)
		if l.b != "" {
			c.write(446, p.y+61, 16.5, left, c.dim, l.b)
		}
	}
	return c
}

// plate is the drawing to cut the top plate from.
func plate(t theme) *canvas {
	c := newCanvas(t, 800, 880, "The plate",
		"The plate from above. Switch holes are 14.0 mm squares. The distance between the middles of two keys is 19.05 mm. The knob has a round 7 mm hole. The stick hole depends on the module. The switch of the double key C5 sits halfway between columns 2 and 3.")
	c.heading("The plate", "From above, in millimetres")
	const k = 7.7 // one millimetre
	const pitch = 19.05 * k
	x0, y0 := 400-1.5*pitch, 236.0
	c.lift(x0-pitch*0.62, y0-pitch*0.62, pitch*4.24, pitch*4.24, 20)
	c.draw(box(x0-pitch*0.62, y0-pitch*0.62, pitch*4.24, pitch*4.24, 20), `fill=%q stroke=%q stroke-width="3"`, c.panel, c.ink)
	hole := `fill=%q stroke=%q stroke-width="3"`
	for _, p := range pad {
		x, y := x0+p.col*pitch, y0+p.row*pitch
		switch p.id {
		case "knob":
			c.draw(circle(x, y, 3.5*k), hole, c.desk, c.ink)
			c.write(x, y+46, 14.5, middle, c.dim, "7 mm")
		case "stick":
			c.draw(circle(x, y, 7*k), `fill=%q stroke=%q stroke-width="3" stroke-dasharray="10 9"`, c.desk, c.ink)
			c.write(x, y-9, 13.5, middle, c.dim, "measure")
			c.write(x, y+13, 13.5, middle, c.dim, "yours")
		default:
			c.draw(box(x-7*k, y-7*k, 14*k, 14*k, 4), hole, c.desk, c.ink)
			c.bold(x, y, 17, middle, c.ink, string(p.id[0]-32)+p.id[1:])
		}
	}
	// The dimensions.
	line := func(a, b point) {
		d := b.sub(a)
		u := d.mul(9 / d.len())
		n := point{-u.y, u.x}
		p := path{{'M', []point{a}}, {'L', []point{b}},
			{'M', []point{a.add(u).add(n)}}, {'L', []point{a}}, {'L', []point{a.add(u).sub(n)}},
			{'M', []point{b.sub(u).add(n)}}, {'L', []point{b}}, {'L', []point{b.sub(u).sub(n)}}}
		c.draw(p, `class="t" stroke=%q stroke-width="3"`, c.wires["led"])
	}
	y := y0 + 1.5*pitch
	line(point{x0 + pitch, y}, point{x0 + 2*pitch, y})

	w := 92.0
	c.draw(box(x0+1.5*pitch-w/2, y-13, w, 26, 6), "fill=%q", c.panel)
	c.bold(x0+1.5*pitch, y, 14.5, middle, c.wires["led"], "19.05")
	yy := y0 + 3*pitch + 7*k + 15
	line(point{x0 + 3*pitch - 7*k + 3, yy}, point{x0 + 3*pitch + 7*k - 3, yy})
	c.draw(box(x0+3*pitch-34, yy-13, 68, 26, 6), "fill=%q", c.panel)
	c.bold(x0+3*pitch, yy, 14.5, middle, c.wires["led"], "14.0")
	c.write(400, 850, 15.5, middle, c.dim, "19.05 is from the middle of one key to the middle of the next.")
	return c
}
