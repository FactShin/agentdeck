package main

import "fmt"

// story is one key's colors over the loop, in percent.
type beat struct {
	at    float64
	color string
}

// colors writes the animation of a key's color. The changes are quick but not
// instant, like a light behind a frosted cap.
func (c *canvas) colors(class string, seconds float64, beats []beat) {
	last := beats[len(beats)-1].color
	s := fmt.Sprintf("0%%{color:%s}", last)
	for _, b := range beats {
		if b.at > 0 {
			s += fmt.Sprintf("%s%%{color:%s}", ratio(b.at), last)
		}
		s += fmt.Sprintf("%s%%{color:%s}", ratio(b.at+1.2), b.color)
		last = b.color
	}
	s += fmt.Sprintf("100%%{color:%s}", last)
	c.style(".%s{animation:%s-c %ss linear infinite}@keyframes %s-c{%s}", class, class, ratio(seconds), class, s)
}

func hero(t theme) *canvas {
	c := newCanvas(t, 1000, 680, "agentdeck",
		"A desk pad with a knob, a thumb stick, six glowing agent keys and six ivory command keys. Rings of light rise from the agent keys in white, blue, amber, green and red as the sessions change state. Two windows behind it, Claude Code and Codex, show the same colors as their keys.")
	s := space{c, point{52, 408}, 74}
	c.deskGrid(s.at, s.unit)

	// The cable leaves at the back and runs off to the upper left.
	in := func(x, y float64) point { return s.p(x, y, 0.12) }
	cable := path{{'M', []point{in(0.2, -4.6)}}, {'C', []point{in(2.6, -4.2), in(2.25, -2.6), in(2.25, -1.2)}}, {'L', []point{in(2.25, 0.02)}}}
	s.cable(cable, 13, true)

	const loop = 16
	still := map[string]string{"a1": blue, "a2": amber, "a3": white, "a4": green, "a5": blue, "a6": red}
	c.colors("a1", loop, []beat{{0, blue}, {52, green}, {80, white}, {90, blue}})
	c.colors("a2", loop, []beat{{12, amber}, {30, blue}, {68, green}, {92, blue}})
	c.colors("a3", loop, []beat{{8, white}, {22, blue}, {60, amber}, {76, blue}, {97, green}})
	c.colors("a4", loop, []beat{{0, green}, {36, white}, {46, blue}, {84, green}})
	c.colors("a5", loop, []beat{{4, blue}, {40, red}, {58, white}, {70, blue}})
	c.colors("a6", loop, []beat{{16, unlit}, {34, white}, {44, blue}, {88, red}})
	// Approve goes down just before key 2 and key 3 settle.
	c.style(".press-c2{animation:tap %ds linear infinite}@keyframes tap{0%%,27.5%%,31%%,73.5%%,77%%,100%%{transform:none}28.7%%,29.8%%,74.7%%,75.8%%{transform:translateY(%spx)}}", loop, number(s.unit*0.17))
	c.style(".rings path{animation:rise 2.8s linear infinite;animation-delay:calc(var(--i)*-.56s)}@keyframes rise{0%%{transform:none;opacity:0}12%%{opacity:.95}100%%{transform:translateY(-%spx);opacity:0}}", number(s.unit*0.85))
	c.style(".turn{animation:turn %ds ease-in-out infinite}@keyframes turn{0%%,40%%{transform:rotate(-50deg)}48%%,82%%{transform:rotate(65deg)}90%%,100%%{transform:rotate(-50deg)}}", loop)
	c.style(".lean{animation:lean %ds ease-in-out infinite}@keyframes lean{0%%,60%%,72%%,100%%{transform:none}64%%,68%%{transform:translate(5px,3px)}}", loop)
	s.window(5.75, 1.0, 0, 2.95, 1.5, "a1", still["a1"], "Claude Code", []float64{1.7, 2.3, 1.1})
	s.window(7.6, 3.3, 0, 2.95, 1.5, "a2", still["a2"], "Codex", []float64{2.2, 1.4, 1.9})
	s.deck(4, still)

	// The name lies on the desk along the front edge.
	word, _ := text("agentdeck", 1, 0)
	word = word.moved(-0.12, 4.98)
	line := func(z float64) path { return s.lay(word, z) }
	c.draw(line(0).moved(0, 4), `class="t" stroke=%q stroke-opacity=".3" stroke-width="19"`, c.shadow)
	side := map[string]string{"dark": "#4b5663", "light": "#4d5864"}[c.name]
	face := map[string]string{"dark": "#f3f1ea", "light": "#141a22"}[c.name]
	for i := range 6 {
		c.draw(line(0.022*float64(i)), `class="t" stroke=%q stroke-width="14"`, side)
	}
	c.draw(line(0.15), `class="t" stroke=%q stroke-width="14"`, face)
	return c
}

// rule is the line between two parts of the README.
func rule(t theme) *canvas {
	c := &canvas{theme: t, w: 1000, h: 34, title: "", desc: "", known: map[string]bool{}}
	c.draw(route(0, point{10, 17}, point{990, 17}), `stroke=%q stroke-width="3" stroke-linecap="round"`, c.edge)
	for i, color := range []string{white, blue, amber, green, red} {
		if color == white && c.name == "light" {
			color = "#9aa6b2"
		}
		c.style(".go{animation:go 9s linear infinite;animation-delay:calc(var(--i)*-1.8s)}@keyframes go{0%%{transform:translateX(-30px)}100%%{transform:translateX(1030px)}}")
		c.add(`<g class="go" style="--i:%d" transform="translate(%d 0)">`, i, 120+190*i)
		c.draw(box(-22, 14, 44, 6, 3), "fill=%q", color)
		c.draw(circle(18, 17, 7), "fill=%q", color)
		c.draw(circle(18, 17, 12), `fill=%q opacity=".25"`, color)
		c.add("</g>")
	}
	return c
}
