package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

type point struct{ x, y float64 }

func (p point) add(q point) point { return point{p.x + q.x, p.y + q.y} }
func (p point) sub(q point) point { return point{p.x - q.x, p.y - q.y} }
func (p point) mul(f float64) point {
	return point{p.x * f, p.y * f}
}
func (p point) len() float64 { return math.Hypot(p.x, p.y) }

// segment is one path command: M and L have one point, C has three, Z none.
type segment struct {
	op byte
	p  []point
}

type path []segment

func (p path) mapped(f func(point) point) path {
	out := make(path, len(p))
	for i, s := range p {
		out[i] = segment{op: s.op}
		for _, q := range s.p {
			out[i].p = append(out[i].p, f(q))
		}
	}
	return out
}

func (p path) moved(x, y float64) path {
	return p.mapped(func(q point) point { return point{q.x + x, q.y + y} })
}

func (p path) scaled(f float64) path {
	return p.mapped(func(q point) point { return q.mul(f) })
}

// number writes a coordinate with one decimal and without waste.
func number(v float64) string {
	s := strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
	if s == "-0" {
		return "0"
	}
	return s
}

func (p path) String() string {
	var b strings.Builder
	last := byte(0)
	for _, s := range p {
		if s.op != last || s.op == 'M' {
			b.WriteByte(s.op)
		} else {
			b.WriteByte(' ')
		}
		last = s.op
		for i, q := range s.p {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(number(q.x) + " " + number(q.y))
		}
	}
	return b.String()
}

// parse reads the subset of SVG path data used here, with absolute
// coordinates: M L H V C A Z. Arcs must be parts of circles.
func parse(d string) path {
	var out path
	var at, first point
	fields := strings.Fields(strings.ReplaceAll(d, ",", " "))
	var op byte
	next := func() float64 {
		if len(fields) == 0 {
			panic("path ends early: " + d)
		}
		v, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			panic(fmt.Sprintf("%v in %q", err, d))
		}
		fields = fields[1:]
		return v
	}
	for len(fields) > 0 {
		if c := fields[0][0]; c >= 'A' && c <= 'Z' {
			op = c
			if fields[0] = fields[0][1:]; fields[0] == "" {
				fields = fields[1:]
			}
		}
		switch op {
		case 'M':
			at = point{next(), next()}
			first = at
			out = append(out, segment{'M', []point{at}})
			op = 'L'
		case 'L':
			at = point{next(), next()}
			out = append(out, segment{'L', []point{at}})
		case 'H':
			at.x = next()
			out = append(out, segment{'L', []point{at}})
		case 'V':
			at.y = next()
			out = append(out, segment{'L', []point{at}})
		case 'C':
			c := []point{{next(), next()}, {next(), next()}, {next(), next()}}
			at = c[2]
			out = append(out, segment{'C', c})
		case 'A':
			r := next()
			next() // the second radius is the same
			next() // a circle has no rotation
			large, sweep := next() != 0, next() != 0
			to := point{next(), next()}
			out = append(out, arc(at, to, r, large, sweep)...)
			at = to
		case 'Z':
			at = first
			out = append(out, segment{op: 'Z'})
		default:
			panic("unknown path command in " + d)
		}
	}
	return out
}

// arc turns a part of a circle into curves that any affine map keeps exact.
func arc(from, to point, r float64, large, sweep bool) path {
	half := to.sub(from).mul(0.5)
	r = max(r, half.len())
	off := math.Sqrt(max(0, r*r-half.len()*half.len())) / half.len()
	if large == sweep {
		off = -off
	}
	c := from.add(half).add(point{-half.y * off, half.x * off})
	a0 := math.Atan2(from.y-c.y, from.x-c.x)
	turn := math.Atan2(to.y-c.y, to.x-c.x) - a0
	if sweep && turn < 0 {
		turn += 2 * math.Pi
	} else if !sweep && turn > 0 {
		turn -= 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(turn)/(math.Pi/2) - 1e-6))
	step := turn / float64(n)
	k := 4.0 / 3 * math.Tan(step/4) * r
	var out path
	for i := range n {
		a, b := a0+step*float64(i), a0+step*float64(i+1)
		p0 := point{c.x + r*math.Cos(a), c.y + r*math.Sin(a)}
		p1 := point{c.x + r*math.Cos(b), c.y + r*math.Sin(b)}
		out = append(out, segment{'C', []point{
			{p0.x - k*math.Sin(a), p0.y + k*math.Cos(a)},
			{p1.x + k*math.Sin(b), p1.y - k*math.Cos(b)}, p1,
		}})
	}
	return out
}

func circle(x, y, r float64) path {
	return append(parse(fmt.Sprintf("M%f %f A%f %f 0 0 1 %f %f A%f %f 0 0 1 %f %f",
		x-r, y, r, r, x+r, y, r, r, x-r, y)), segment{op: 'Z'})
}

func box(x, y, w, h, r float64) path {
	r = min(r, w/2, h/2)
	if r <= 0 {
		return parse(fmt.Sprintf("M%f %f H%f V%f H%f Z", x, y, x+w, y+h, x))
	}
	a := func(x, y float64) string { return fmt.Sprintf(" A%f %f 0 0 1 %f %f", r, r, x, y) }
	return parse(fmt.Sprintf("M%f %f H%f", x+r, y, x+w-r) + a(x+w, y+r) + fmt.Sprintf(" V%f", y+h-r) + a(x+w-r, y+h) +
		fmt.Sprintf(" H%f", x+r) + a(x, y+h-r) + fmt.Sprintf(" V%f", y+r) + a(x+r, y) + " Z")
}

// route is a line through the points with round corners.
func route(r float64, pts ...point) path {
	out := path{{'M', []point{pts[0]}}}
	for i := 1; i < len(pts)-1; i++ {
		in, away := pts[i].sub(pts[i-1]), pts[i+1].sub(pts[i])
		cut := min(r, in.len()/2, away.len()/2)
		if i == 1 {
			cut = min(r, in.len(), away.len()/2)
		}
		if i == len(pts)-2 {
			cut = min(r, away.len(), max(in.len()/2, cut))
		}
		a := pts[i].sub(in.mul(cut / in.len()))
		b := pts[i].add(away.mul(cut / away.len()))
		const k = 0.5523 // makes a quarter of a circle for a right angle
		out = append(out, segment{'L', []point{a}},
			segment{'C', []point{a.add(pts[i].sub(a).mul(k)), b.add(pts[i].sub(b).mul(k)), b}})
	}
	return append(out, segment{'L', []point{pts[len(pts)-1]}})
}

// flat returns points along the path.
func (p path) flat() []point {
	var out []point
	for _, s := range p {
		switch s.op {
		case 'M', 'L':
			out = append(out, s.p[0])
		case 'C':
			from := out[len(out)-1]
			for i := 1; i <= 8; i++ {
				t := float64(i) / 8
				u := 1 - t
				out = append(out, from.mul(u*u*u).add(s.p[0].mul(3*u*u*t)).add(s.p[1].mul(3*u*t*t)).add(s.p[2].mul(t*t*t)))
			}
		}
	}
	return out
}

func (p path) length() float64 {
	total, pts := 0.0, p.flat()
	for i := 1; i < len(pts); i++ {
		total += pts[i].sub(pts[i-1]).len()
	}
	return total
}

// hull is the outline around several shapes, such as the top and the foot of
// a key.
func hull(shapes ...path) path {
	var pts []point
	for _, s := range shapes {
		pts = append(pts, s.flat()...)
	}
	slices.SortFunc(pts, func(a, b point) int {
		if a.x != b.x {
			return int(math.Copysign(1, a.x-b.x))
		}
		return int(math.Copysign(1, a.y-b.y))
	})
	cross := func(o, a, b point) float64 { return (a.x-o.x)*(b.y-o.y) - (a.y-o.y)*(b.x-o.x) }
	half := func(pts []point) []point {
		var h []point
		for _, p := range pts {
			for len(h) >= 2 && cross(h[len(h)-2], h[len(h)-1], p) <= 0 {
				h = h[:len(h)-1]
			}
			h = append(h, p)
		}
		return h[:len(h)-1]
	}
	lower := half(pts)
	slices.Reverse(pts)
	all := append(lower, half(pts)...)
	out := path{{'M', []point{all[0]}}}
	for _, p := range all[1:] {
		out = append(out, segment{'L', []point{p}})
	}
	return append(out, segment{op: 'Z'})
}
