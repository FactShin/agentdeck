package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// document is a JSON text that can be changed in place. An edit replaces only
// the bytes it is about, so order, number formatting, white space and fields
// this program knows nothing about stay exactly as the user left them.
type document struct {
	bom     []byte
	src     []byte
	root    *node
	newline string
	unit    string // one step of indentation
	oneLine bool   // the whole file is on one line, and stays that way
}

// node is one value, given by its place in the text.
type node struct {
	start, end int
	kind       byte // the first byte of the value: { [ " or another
	members    []member
	items      []*node
}

type member struct {
	key   string
	start int // of the opening quote of the key
	value *node
}

var utf8BOM = []byte("\ufeff")

// parseDocument accepts exactly what the JSON standard allows. An empty text
// counts as an empty object.
func parseDocument(text []byte) (*document, error) {
	d := &document{src: bytes.Clone(text), newline: "\n", unit: "  "}
	if rest, ok := bytes.CutPrefix(d.src, utf8BOM); ok {
		d.bom, d.src = utf8BOM, rest
	}
	if len(bytes.TrimSpace(d.src)) == 0 {
		d.src = []byte("{}\n")
	}
	var value any
	if err := json.Unmarshal(d.src, &value); err != nil {
		return nil, fmt.Errorf("it is not valid JSON%s: %w", d.lineOf(err), err)
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, errors.New("it does not hold a JSON object")
	}
	d.parse()
	if i := bytes.IndexByte(d.src, '\n'); i > 0 && d.src[i-1] == '\r' {
		d.newline = "\r\n"
	}
	if len(d.root.members) > 0 {
		d.oneLine = !bytes.Contains(bytes.TrimSpace(d.src), []byte("\n"))
		if indent, first := d.indentAt(d.root.members[0].start); first && indent != "" {
			d.unit = indent
		}
	}
	return d, nil
}

func (d *document) lineOf(err error) string {
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) {
		return ""
	}
	at := min(int(syntax.Offset), len(d.src))
	return fmt.Sprintf(" (line %d)", 1+bytes.Count(d.src[:at], []byte("\n")))
}

func (d *document) bytes() []byte {
	return append(bytes.Clone(d.bom), d.src...)
}

// parse rebuilds the tree. The text is known to be valid.
func (d *document) parse() {
	p := parser{src: d.src}
	d.root = p.value()
}

type parser struct {
	src []byte
	pos int
}

func (p *parser) skipSpace() {
	for p.pos < len(p.src) && strings.IndexByte(" \t\r\n", p.src[p.pos]) >= 0 {
		p.pos++
	}
}

func (p *parser) value() *node {
	p.skipSpace()
	n := &node{start: p.pos, kind: p.src[p.pos]}
	switch n.kind {
	case '{', '[':
		p.pos++
		for p.skipSpace(); p.src[p.pos] != '}' && p.src[p.pos] != ']'; p.skipSpace() {
			if p.src[p.pos] == ',' {
				p.pos++
				p.skipSpace()
			}
			if n.kind == '[' {
				n.items = append(n.items, p.value())
				continue
			}
			key := p.value()
			p.skipSpace()
			p.pos++ // the colon
			n.members = append(n.members, member{p.decode(key), key.start, p.value()})
		}
		p.pos++
	case '"':
		for p.pos++; p.src[p.pos] != '"'; p.pos++ {
			if p.src[p.pos] == '\\' {
				p.pos++
			}
		}
		p.pos++
	default:
		for p.pos < len(p.src) && strings.IndexByte(" \t\r\n,]}", p.src[p.pos]) < 0 {
			p.pos++
		}
	}
	n.end = p.pos
	return n
}

func (p *parser) decode(n *node) string {
	var s string
	_ = json.Unmarshal(p.src[n.start:n.end], &s) // cannot fail, the text is valid
	return s
}

// get returns the value of a key, or nil.
func (n *node) get(key string) *node {
	if i := n.indexOf(key); i >= 0 {
		return n.members[i].value
	}
	return nil
}

func (n *node) indexOf(key string) int {
	return slices.IndexFunc(n.members, func(m member) bool { return m.key == key })
}

func (n *node) count(key string) int {
	count := 0
	for _, m := range n.members {
		if m.key == key {
			count++
		}
	}
	return count
}

// repeated returns a key that is there more than once, or "".
func (n *node) repeated() string {
	seen := map[string]bool{}
	for _, m := range n.members {
		if seen[m.key] {
			return m.key
		}
		seen[m.key] = true
	}
	return ""
}

func (n *node) len() int { return len(n.members) + len(n.items) }

// child returns where the i-th member or item starts and ends.
func (n *node) child(i int) (start, end int) {
	if n.kind == '{' {
		return n.members[i].start, n.members[i].value.end
	}
	return n.items[i].start, n.items[i].end
}

func (d *document) text(n *node) string {
	var s string
	if n == nil || json.Unmarshal(d.src[n.start:n.end], &s) != nil {
		return ""
	}
	return s
}

func (d *document) splice(start, end int, text string) {
	d.src = append(append(bytes.Clone(d.src[:start]), text...), d.src[end:]...)
	d.parse()
}

// add puts a new last child into an object or list. The key is ignored for a
// list. Existing text is only followed by a comma, never touched.
func (d *document) add(parent *node, key string, value any) {
	render := func(indent string, oneLine bool) string {
		w := writer{newline: d.newline, unit: d.unit, oneLine: oneLine}
		if parent.kind == '{' {
			w.key(key)
		}
		w.value(value, indent)
		return w.String()
	}
	count := parent.len()
	if count == 0 {
		if d.oneLine {
			d.splice(parent.start+1, parent.end-1, render("", true))
			return
		}
		outer, _ := d.indentAt(parent.start)
		inner := outer + d.unit
		d.splice(parent.start+1, parent.end-1, d.newline+inner+render(inner, false)+d.newline+outer)
		return
	}
	start, end := parent.child(count - 1)
	if !bytes.Contains(d.src[parent.start:parent.end], []byte("\n")) {
		d.splice(end, end, ","+render("", true))
		return
	}
	indent, _ := d.indentAt(start)
	d.splice(end, end, ","+d.newline+indent+render(indent, false))
}

func (d *document) replace(n *node, value any) {
	indent, _ := d.indentAt(n.start)
	w := writer{newline: d.newline, unit: d.unit, oneLine: d.oneLine}
	w.value(value, indent)
	d.splice(n.start, n.end, w.String())
}

// remove takes out the i-th child with one comma next to it.
func (d *document) remove(parent *node, i int) {
	start, end := parent.child(i)
	switch {
	case i > 0:
		_, start = parent.child(i - 1)
	case parent.len() > 1:
		end, _ = parent.child(1)
	default:
		start, end = parent.start+1, parent.end-1
	}
	d.splice(start, end, "")
}

// indentAt returns the white space at the start of the line that pos is on, and
// whether nothing else comes before pos.
func (d *document) indentAt(pos int) (indent string, first bool) {
	line := d.src[bytes.LastIndexByte(d.src[:pos], '\n')+1 : pos]
	rest := bytes.TrimLeft(line, " \t")
	return string(line[:len(line)-len(rest)]), len(rest) == 0
}

// holds reports whether the value in the text means the same as want.
func (d *document) holds(n *node, want any) bool {
	w := writer{oneLine: true}
	w.value(want, "")
	return reflect.DeepEqual(decoded(d.src[n.start:n.end]), decoded([]byte(w.String())))
}

func decoded(raw []byte) any {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	_ = decoder.Decode(&value) // both sides are valid JSON
	return value
}

// object is a JSON object with a fixed order.
type object []field

type field struct {
	name  string
	value any // string, bool, int, []string, []object or object; nil means "must not be there"
}

type writer struct {
	strings.Builder
	newline, unit string
	oneLine       bool
}

func (w *writer) key(key string) {
	w.WriteString(quoted(key))
	w.WriteByte(':')
	if !w.oneLine {
		w.WriteByte(' ')
	}
}

func (w *writer) value(value any, indent string) {
	switch v := value.(type) {
	case object:
		v = slices.DeleteFunc(slices.Clone(v), func(f field) bool { return f.value == nil })
		w.list('{', '}', len(v), indent, func(i int, indent string) {
			w.key(v[i].name)
			w.value(v[i].value, indent)
		})
	case []object:
		w.list('[', ']', len(v), indent, func(i int, indent string) { w.value(v[i], indent) })
	case []string:
		separator := ", "
		if w.oneLine {
			separator = ","
		}
		all := make([]string, len(v))
		for i, s := range v {
			all[i] = quoted(s)
		}
		w.WriteString("[" + strings.Join(all, separator) + "]")
	case string:
		w.WriteString(quoted(v))
	default:
		fmt.Fprint(w, v)
	}
}

func (w *writer) list(open, end byte, count int, indent string, write func(i int, indent string)) {
	w.WriteByte(open)
	inner := indent + w.unit
	for i := range count {
		if i > 0 {
			w.WriteByte(',')
		}
		if !w.oneLine {
			w.WriteString(w.newline + inner)
		}
		write(i, inner)
	}
	if !w.oneLine && count > 0 {
		w.WriteString(w.newline + indent)
	}
	w.WriteByte(end)
}

func quoted(s string) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(s) // a string cannot fail
	return strings.TrimSuffix(out.String(), "\n")
}
