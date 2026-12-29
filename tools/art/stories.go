package main

import (
	"fmt"
	"strings"
)

// tile is one key on its own small base.
func (s space) tile(w float64, color string, draw func()) {
	body := box(-0.68, -0.68, w+0.36, 1.36, 0.3)
	for i := range 4 {
		g := 0.05 * float64(i)
		s.draw(s.lay(box(-0.68-g, -0.68-g+0.1, w+0.36+2*g, 1.36+2*g, 0.3+g), 0), `fill=%q opacity=".12"`, s.shadow)
	}
	s.solid(body, body, 0, 0.26, s.shade(1.36/(w+0.36+1.36), "#0f141b", "#252d38"), "#1a212b", "#4a5665")
	if color != "" {
		s.group(fmt.Sprintf(`class="lit" color="%s"`, color), func() { s.glow(0, 0, 1, 0.26) })
	}
	draw()
}

func (c *canvas) rise(unit float64) {
	c.style(".rings path{animation:rise 2.8s linear infinite;animation-delay:calc(var(--i)*-.7s)}@keyframes rise{0%%{transform:none;opacity:0}12%%{opacity:.95}100%%{transform:translateY(-%spx);opacity:0}}", number(unit*0.4))
}

func states(t theme) *canvas {
	c := newCanvas(t, 800, 1020, "What each light means",
		"Nine lit keys. Off: no session. White: idle. Blue: working. Amber: needs you, press Approve or Decline. Green: finished and not looked at yet. Red: error. The selected key pulses in its own color. A Codex key gives a short dark tick every four seconds. Slowly blinking amber means the answer has to be given at the computer.")
	c.deskGrid(point{400, 240}, 92)
	c.heading("What each light means", "")
	c.rise(46) // so the rings stay clear of the text above
	c.style(".still path{opacity:.8}")
	c.style(".pulse{animation:pulse 2.4s ease-in-out infinite}@keyframes pulse{0%%,100%%{opacity:0}50%%{opacity:.62}}")
	c.style(".tick{animation:tick 4s step-end infinite}@keyframes tick{0%%{opacity:.85}3%%{opacity:0}}")
	c.style(".blink{animation:blink 1.6s step-end infinite}@keyframes blink{0%%{opacity:0}50%%{opacity:.85}}")
	c.style(".blinkrings{animation:br 1.6s step-end infinite}@keyframes br{0%%{opacity:1}50%%{opacity:0}}")
	for i, k := range []struct {
		name, line1, line2 string
		color, rings, veil string
		count              int
	}{
		{"Off", "No session", "", unlit, "", "", 0},
		{"White: idle", "Ready for", "a new prompt", white, "still", "", 1},
		{"Blue: working", "Leave it", "to it", blue, "rings", "", 3},
		{"Amber: needs you", "Press Approve", "or Decline", amber, "rings", "", 3},
		{"Green: finished", "You haven't", "looked yet", green, "still", "", 1},
		{"Red: error", "The turn", "failed", red, "still", "", 2},
		{"Pulsing", "This key", "is selected", blue, "still", "pulse", 1},
		{"Short dark tick", "This one is Codex,", "not Claude Code", blue, "still", "tick", 1},
		{"Slow blink", "Answer it at", "the computer", amber, "still blinkrings", "blink", 1},
	} {
		x, y := 142+258*float64(i%3), 236+308*float64(i/3)
		s := space{c, point{x, y}, 92}
		color := k.color
		if color == unlit {
			color = ""
		}
		s.tile(1, color, func() {
			c.group(fmt.Sprintf(`color="%s"`, k.color), func() {
				s.agentKey(0, 0, 0.26, fmt.Sprint(i%6+1))
				if k.veil != "" {
					foot, top := square(0, 0, capFoot, capFoot, 0.13), square(0, 0, capTop, capTop, 0.12)
					c.draw(hull(s.lay(foot, 0.26), s.lay(top, 0.26+capHigh)), `class="%s" fill="#0b0f15" opacity="0"`, k.veil)
				}
				if k.count > 0 {
					s.rings(0, 0, 1, 0.26+capHigh, k.count, k.rings)
				}
			})
		})
		c.bold(x, y+82, 18.5, middle, c.ink, k.name)
		c.write(x, y+114, 16, middle, c.dim, k.line1)
		if k.line2 != "" {
			c.write(x, y+140, 16, middle, c.dim, k.line2)
		}
	}
	return c
}

// card draws the pop-up card as an upright window.
func (s space) card(x, y, z, w, h float64, title string, body func()) {
	s.draw(s.lay(box(x-0.05, y-0.02, w+0.1, 0.3, 0.1), 0), `fill=%q opacity=".28"`, s.shadow)
	face := map[string]string{"dark": "#18202b", "light": "#fbfcfd"}[s.name]
	side := map[string]string{"dark": "#080b0f", "light": "#a9b4be"}[s.name]
	outline := box(0, -h*100, w*100, h*100, 14)
	for i := range 5 {
		s.group(s.wall(x, y-0.1+0.02*float64(i), z, 0.01), func() { s.draw(outline, "fill=%q", side) })
	}
	s.group(s.wall(x, y, z, 0.01), func() {
		s.draw(outline, `fill=%q stroke=%q stroke-width="1.5"`, face, s.edge)
		s.write(20, -h*100+27, 17, left, s.dim, title)
		s.draw(path{{'M', []point{{0, -h*100 + 50}}}, {'L', []point{{w * 100, -h*100 + 50}}}}, `stroke=%q stroke-width="1.5"`, s.edge)
		body()
	})
}

func approval(t theme) *canvas {
	const loop = 9
	c := newCanvas(t, 800, 1100, "From amber to settled",
		"Three steps. One: agent key 2 turns amber and a card shows the request, the command npm test in the folder web-shop. Two: you press Approve, which counts only for the request you can see. Three: key 2 turns blue and that session goes on. No other session changes.")
	c.deskGrid(point{210, 250}, 84)
	c.heading("From amber to settled", "")
	c.rise(84)
	c.style(".down{animation:down %ds linear infinite}@keyframes down{0%%,42%%,54%%,100%%{transform:none}45%%,51%%{transform:translateY(17px)}}", loop)
	c.style(".hit{animation:hit %ds ease-out infinite}@keyframes hit{0%%,45%%{opacity:0;transform:scale(.7)}48%%{opacity:.9}58%%,100%%{opacity:0;transform:scale(1.5)}}", loop)
	c.colors("after", loop, []beat{{0, amber}, {49, blue}, {82, green}, {97, amber}})
	c.style(".spot{animation:spot %ds linear infinite}@keyframes spot{0%%,30%%{opacity:1}34%%,96%%{opacity:.22}100%%{opacity:1}}", loop)

	// The line that joins the steps.
	line := path{{'M', []point{{470, 225}}}, {'L', []point{{470, 950}}}}
	c.draw(line, `stroke=%q stroke-width="4" stroke-linecap="round"`, c.edge)
	c.style(".flow{stroke-dasharray:90 1200;animation:flow %ds linear infinite}@keyframes flow{0%%,8%%{stroke-dashoffset:90}92%%,100%%{stroke-dashoffset:-740}}", loop)
	c.draw(line, `class="flow" stroke=%q stroke-width="4" stroke-linecap="round" stroke-dashoffset="90"`, amber)

	step := func(i int, y float64, color, title string, lines ...string) {
		c.draw(circle(470, y, 27), "fill=%q stroke=%q stroke-width=\"4\"", c.desk, color)
		c.bold(470, y, 21, middle, c.ink, fmt.Sprint(i))
		c.bold(515, y, 23, left, c.ink, title)
		for j, l := range lines {
			c.write(515, y+42+29*float64(j), 17.5, left, c.dim, l)
		}
	}
	step(1, 225, amber, "It asks", "The key turns amber.", "The card shows what", "it wants to do.")
	step(2, 545, c.ink, "You press", "Approve counts only", "for the request you", "can see.")
	step(3, 860, blue, "It's settled", "That session goes on.", "No other one moves.")

	one := space{c, point{122, 385}, 78}
	one.card(0.6, -0.62, 0.25, 3.25, 1.5, "Claude Code · web-shop", func() {
		c.write(20, -78, 26, left, c.ink, "npm test")
		c.write(20, -30, 13.5, left, amber, "Press Approve on the pad")
	})
	one.tile(1, amber, func() {
		c.group(fmt.Sprintf(`color="%s"`, amber), func() {
			one.agentKey(0, 0, 0.26, "2")
			one.rings(0, 0, 1, 0.26+capHigh, 4, "rings")
		})
	})

	two := space{c, point{205, 668}, 104}
	two.tile(1, "", func() {
		c.group(fmt.Sprintf(`transform="translate(%s %s)"`, number(205), number(668-104*0.7)), func() {
			c.draw(circle(0, 0, 96).mapped(func(p point) point { return point{p.x, p.y / 1.73} }), `class="hit" fill="none" stroke=%q stroke-width="5" opacity="0"`, c.ink)
		})
		c.group(`class="down"`, func() { two.commandKey(0, 0, 0.26, 1, "approve") })
	})
	arrow := parse("M205 480 V542 M182 520 L205 543 L228 520")
	c.style(".hand{animation:hand %ds ease-in-out infinite}@keyframes hand{0%%,30%%{transform:none}45%%,51%%{transform:translateY(22px)}60%%,100%%{transform:none}}", loop)
	c.draw(arrow, `class="t hand" stroke=%q stroke-width="9"`, c.ink)

	three := space{c, point{122, 1010}, 78}
	three.card(0.6, -0.62, 0.25, 3.25, 1.5, "Claude Code · web-shop", func() {
		c.write(20, -78, 26, left, c.ink, "npm test")
		c.group(fmt.Sprintf(`class="after" color="%s"`, blue), func() {
			c.draw(box(20, -44, 255, 13, 6.5), `fill="currentColor" opacity=".25"`)
			c.style(".bar{animation:bar %ds linear infinite}@keyframes bar{0%%,50%%{transform:scaleX(.02)}82%%,96%%{transform:scaleX(1)}97%%,100%%{transform:scaleX(.02)}}", loop)
			c.add(`<g transform="translate(20 0)">`)
			c.draw(box(0, -44, 255, 13, 6.5), `class="bar" fill="currentColor" transform="scale(.6 1)"`)
			c.add(`</g>`)
		})
	})
	three.tile(1, "", func() {
		c.group(fmt.Sprintf(`class="after" color="%s"`, blue), func() {
			three.glow(0, 0, 1, 0.26)
			three.agentKey(0, 0, 0.26, "2")
			three.rings(0, 0, 1, 0.26+capHigh, 4, "rings")
		})
	})
	return c
}

func journey(t theme) *canvas {
	const loop = 8
	c := newCanvas(t, 800, 910, "How a question reaches your finger",
		"A message travels from the agent through agentdeck-hook and the agentdeck companion to the pad over USB. Your answer goes back the same way to the same request.")
	s := space{c, point{232, 262}, 66}
	c.deskGrid(s.at, s.unit)
	c.heading("How a question reaches you", "And how your answer gets back")

	// The four stops zigzag down the page, so each has room for its text.
	const leg = 5.05
	at := func(i int) (x, y float64) { return -leg * float64(i/2), leg * float64((i+1)/2) }
	stop := func(i int) point { x, y := at(i); return s.p(x, y, 0.05) }
	line := route(26, stop(0), stop(1), stop(2), stop(3))
	c.draw(line, `fill="none" stroke="#39434f" stroke-width="15" stroke-linecap="round" stroke-linejoin="round"`)
	long := number(line.length())
	c.style(".there,.back{stroke-dasharray:46 1600}.there{animation:there %ds linear infinite}@keyframes there{0%%{stroke-dashoffset:46}38%%,100%%{stroke-dashoffset:-%s}}", loop, long)
	c.style(".back{animation:back %ds linear infinite}@keyframes back{0%%,56%%{stroke-dashoffset:-%s}94%%,100%%{stroke-dashoffset:46}}", loop, long)
	c.draw(line, `class="there" fill="none" stroke=%q stroke-width="7" stroke-linecap="round" stroke-dashoffset="-140"`, amber)
	c.draw(line, `class="back" fill="none" stroke=%q stroke-width="7" stroke-linecap="round" stroke-dashoffset="-740"`, green)
	c.style(".b0,.b1,.b2{animation:bump %ds ease-out infinite}@keyframes bump{0%%{transform:none}2.5%%{transform:translateY(-9px)}7%%,100%%{transform:none}}.b1{animation-delay:1s}.b2{animation-delay:2s}", loop)

	label := func(i int, name string, lines ...string) {
		x, y := at(i)
		p := s.p(x, y, 0).add(point{150, -52})
		if i == 2 {
			p.y -= 26 // clear of the light over the key below
		}
		if i%2 == 1 {
			p = point{48, s.p(x, y, 0).y - 12}
		}
		c.bold(p.x, p.y, 21, left, c.ink, name)
		for j, l := range lines {
			c.write(p.x, p.y+34+27*float64(j), 16.5, left, c.dim, l)
		}
	}
	block := func(i int, high float64, legend string) {
		x, y := at(i)
		b := square(x, y, 1.15, 1.15, 0.2)
		s.draw(s.lay(square(x, y+0.1, 1.3, 1.3, 0.25), 0), `fill=%q opacity=".25"`, s.shadow)
		s.group(fmt.Sprintf(`class="b%d"`, i), func() {
			s.solid(b, b, 0, high, s.shade(0.5, "#a39d90", "#cbc5b7"), "#f1ede3", "#fff")
			s.legend(x, y, high, 0.46, legend, "#1b2028", 1)
		})
	}
	x, y := at(0)
	s.group(`class="b0"`, func() {
		s.window(x-1.25, y+0.1, 0, 2.6, 1.6, "ask", amber, "Agent", []float64{1.9, 1.3, 1.6})
	})
	label(0, "Your agent", "Claude Code or Codex", "wants to run a command")
	block(1, 0.45, ">_")
	label(1, "agentdeck-hook", "Passes it on and waits", "for the answer")
	block(2, 0.8, "{}")
	label(2, "agentdeck", "The companion. Lights the", "key and shows the card")
	x, y = at(3)
	k := space{c, s.p(x, y, 0), 92}
	c.colors("key", loop, []beat{{0, unlit}, {37, amber}, {56, blue}, {97, unlit}})
	k.tile(1, "", func() {
		c.group(fmt.Sprintf(`class="key" color="%s"`, amber), func() {
			k.glow(0, 0, 1, 0.26)
			k.agentKey(0, 0, 0.26, "2")
			k.rings(0, 0, 1, 0.26+capHigh, 3, "rings")
		})
	})
	c.rise(46)
	label(3, "The pad", "Over USB. You press,", "and the answer goes back")
	return c
}

// layout is the pad from above, with a name on every control.
func layout(t theme) *canvas {
	c := newCanvas(t, 800, 840, "The controls",
		"The pad from above. Row 1: knob, agent keys 1 and 2, stick. Row 2: agent keys 3 to 6. Row 3: command 1 effort, command 2 approve, command 3 decline, command 4 new session. Row 4: an empty place, command 5 push to talk at double width, command 6 enter.")
	const pitch, x0, y0 = 172.0, 142.0, 188.0
	c.heading("The controls", "")
	c.draw(box(44, 90, 712, 712, 46), `fill="#1a212b" stroke="#4a5665" stroke-width="2"`)
	c.draw(box(56, 102, 688, 688, 36), `fill="#141a22" stroke="#2b3542" stroke-width="1.5"`)
	lit := map[string]string{"a1": blue, "a2": amber, "a3": green, "a4": white, "a5": blue, "a6": unlit}
	c.style(".ping{animation:ping 2.4s ease-out infinite}@keyframes ping{0%%{opacity:.9;transform:scale(1)}100%%{opacity:0;transform:scale(1.18)}}")
	for _, p := range pad {
		x, y := x0+p.col*pitch, y0+p.row*pitch
		w := 146 + (p.wide-1)*pitch
		c.group(fmt.Sprintf(`transform="translate(%s %s)"`, number(x), number(y)), func() {
			switch {
			case p.id == "knob":
				c.draw(circle(0, -8, 62), `fill="#0b0e13"`)
				c.draw(circle(0, -8, 56), `fill="#aab1b9"`)
				c.draw(circle(0, -8, 45), `fill="#d9dde1"`)
				c.style(".spin{animation:spin 7s ease-in-out infinite}@keyframes spin{0%%,100%%{transform:rotate(-60deg)}50%%{transform:rotate(70deg)}}")
				c.group(`transform="translate(0 -8)"`, func() {
					c.add(`<path class="spin" d="M0 -22V-39" stroke="#10151b" stroke-width="8" stroke-linecap="round"/>`)
				})
				c.bold(0, 72, 15, middle, "#eceff3", "Knob")
			case p.id == "stick":
				c.draw(circle(0, -8, 62), `fill="#0b0e13" stroke="#3a4552" stroke-width="2"`)
				c.style(".sway{animation:sway 6s ease-in-out infinite}@keyframes sway{0%%,50%%,100%%{transform:none}12%%{transform:translate(9px,0)}25%%{transform:translate(0,9px)}37%%{transform:translate(-9px,0)}}")
				c.group(`class="sway"`, func() {
					c.draw(circle(0, -8, 41), `fill="#2d3641" stroke="#5a6675" stroke-width="2"`)
					c.draw(circle(0, -8, 27), `fill="#232b35"`)
				})
				c.bold(0, 72, 15, middle, "#eceff3", "Stick")
			case p.id[0] == 'a':
				col := lit[p.id]
				if col != unlit {
					c.draw(box(-73, -73, 146, 146, 24), `class="ping" fill="none" stroke=%q stroke-width="3" opacity="0"`, col)
				}
				c.draw(box(-73, -73, 146, 146, 24), `fill=%q`, col)
				c.draw(box(-73, -73, 146, 146, 24), `fill="#05070a" fill-opacity=".3"`)
				c.draw(box(-58, -64, 116, 118, 17), `fill=%q stroke="#fff" stroke-opacity=".5" stroke-width="2"`, col)
				ink := "#05070a"
				if col == unlit {
					ink = "#aeb8c4"
				}
				c.bold(0, -20, 36, middle, ink, "A"+p.legend)
				c.write(0, 30, 14.5, middle, ink, "Agent "+p.legend)
			default:
				c.draw(box(-w/2, -73, w, 146, 24), `fill="#bdb6a8"`)
				c.draw(box(-w/2+15, -64, w-30, 118, 17), `fill="#f1ede3" stroke="#fff" stroke-width="2"`)
				i, iw := icon(p.legend)
				c.draw(i.scaled(1.7).moved(-iw*0.85, -53), `class="t" stroke="#1b2028" stroke-width="5.5"`)
				names := map[string]string{"effort": "Effort", "approve": "Approve", "decline": "Decline", "new": "New", "talk": "Hold to talk", "enter": "Enter"}
				c.write(0, 6, 15, middle, "#1b2028", names[p.legend])
				c.bold(0, 35, 14.5, middle, "#6b665b", strings.ToUpper(p.id))
			}
		})
	}
	c.write(x0, y0+3*pitch-10, 15, middle, "#77828f", "agentdeck")
	return c
}
