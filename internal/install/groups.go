package install

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Both tools use the same shape: "hooks" holds one list per event, each list
// holds groups with an optional matcher, and each group holds its handlers.

// checkShape refuses anything this package would have to guess about.
func (d *document) checkShape() error {
	if d.root.count("hooks") > 1 {
		return fmt.Errorf(`"hooks" is in it twice`)
	}
	hooks := d.root.get("hooks")
	if hooks == nil {
		return nil
	}
	if hooks.kind != '{' {
		return fmt.Errorf(`"hooks" is not an object`)
	}
	if event := hooks.repeated(); event != "" {
		return fmt.Errorf("%q is in its hooks twice", event)
	}
	for _, m := range hooks.members {
		if m.value.kind != '[' {
			return fmt.Errorf("the hooks for %q are not a list", m.key)
		}
		for i, group := range m.value.items {
			if err := checkGroup(group); err != nil {
				return fmt.Errorf("hook group %d for %q %w", i+1, m.key, err)
			}
		}
	}
	return nil
}

func checkGroup(group *node) error {
	if group.kind != '{' {
		return fmt.Errorf("is not an object")
	}
	if key := group.repeated(); key != "" {
		return fmt.Errorf("has %q twice", key)
	}
	handlers := group.get("hooks")
	if handlers == nil {
		return nil // Codex allows a group without handlers
	}
	if handlers.kind != '[' {
		return fmt.Errorf(`has "hooks" that are not a list`)
	}
	for _, handler := range handlers.items {
		if handler.kind != '{' {
			return fmt.Errorf("has a hook that is not an object")
		}
		if key := handler.repeated(); key != "" {
			return fmt.Errorf("has a hook with %q twice", key)
		}
	}
	return nil
}

// place points at one handler.
type place struct{ group, handler int }

func (d *document) groups(event string) *node {
	hooks := d.root.get("hooks")
	if hooks == nil {
		return nil
	}
	return hooks.get(event)
}

func handlersOf(group *node) []*node {
	if handlers := group.get("hooks"); handlers != nil {
		return handlers.items
	}
	return nil
}

func (d *document) handler(event string, at place) *node {
	return handlersOf(d.groups(event).items[at.group])[at.handler]
}

// ours finds our handlers for an event.
func (d *document) ours(event string) []place {
	var found []place
	groups := d.groups(event)
	if groups == nil {
		return nil
	}
	for i, group := range groups.items {
		for j, handler := range handlersOf(group) {
			if d.isOurs(handler) {
				found = append(found, place{i, j})
			}
		}
	}
	return found
}

func (d *document) isOurs(handler *node) bool {
	starts, mixed := d.startsOurs(handler)
	return starts && !mixed
}

// startsOurs reports whether a handler runs our program, and whether the user
// has added something to its command line.
func (d *document) startsOurs(handler *node) (starts, mixed bool) {
	if d.text(handler.get("type")) != "command" {
		return false, false
	}
	for _, key := range []string{"command", "commandWindows", "command_windows"} {
		command, arguments := d.text(handler.get(key)), ""
		if handler.get("args") == nil {
			command, arguments = cutWord(command)
		}
		if strings.EqualFold(baseName(command), programName) {
			starts = true
			mixed = mixed || !plainArguments.MatchString(arguments)
		}
	}
	return starts, mixed
}

// plainArguments matches what follows our program in a command line of ours.
var plainArguments = regexp.MustCompile(`^[ \t\w.-]*$`)

// events lists the event names that have hooks, in file order.
func (d *document) events() []string {
	var names []string
	if hooks := d.root.get("hooks"); hooks != nil {
		for _, m := range hooks.members {
			names = append(names, m.key)
		}
	}
	return names
}

// addHook puts a new group behind the existing ones. Codex ties its approval
// of a hook to the position in the list, so nothing may move.
func (d *document) addHook(h hook) {
	group := object{{"hooks", []object{h.handler}}}
	if h.matcher != "" {
		group = append(object{{"matcher", h.matcher}}, group...)
	}
	switch {
	case d.root.get("hooks") == nil:
		d.add(d.root, "hooks", object{{h.event, []object{group}}})
	case d.groups(h.event) == nil:
		d.add(d.root.get("hooks"), h.event, []object{group})
	default:
		d.add(d.groups(h.event), "", group)
	}
}

// updateHook brings one of our handlers up to date and leaves fields we do not
// use alone. It reports whether anything changed.
func (d *document) updateHook(h hook, at place) bool {
	before := string(d.src)
	for _, f := range h.handler {
		d.setMember(func() *node { return d.handler(h.event, at) }, f)
	}
	group := func() *node { return d.groups(h.event).items[at.group] }
	if len(handlersOf(group())) == 1 {
		matcher := field{"matcher", nil}
		if h.matcher != "" {
			matcher.value = h.matcher
		}
		d.setMember(group, matcher)
	}
	return string(d.src) != before
}

// setMember makes one member of an object equal to f. The object is given as a
// function because every edit rebuilds the tree.
func (d *document) setMember(parent func() *node, f field) {
	n := parent()
	i := n.indexOf(f.name)
	switch {
	case f.value == nil && i >= 0:
		d.remove(n, i)
	case f.value == nil:
	case i < 0:
		d.add(n, f.name, f.value)
	case !d.holds(n.members[i].value, f.value):
		d.replace(n.members[i].value, f.value)
	}
}

// removeHook takes out one of our handlers, and whatever is empty after that.
func (d *document) removeHook(event string, at place) {
	d.remove(d.groups(event).items[at.group].get("hooks"), at.handler)
	if len(handlersOf(d.groups(event).items[at.group])) > 0 {
		return
	}
	d.remove(d.groups(event), at.group)
	if d.groups(event).len() > 0 {
		return
	}
	hooks := d.root.get("hooks")
	d.remove(hooks, hooks.indexOf(event))
	if d.root.get("hooks").len() == 0 {
		d.remove(d.root, d.root.indexOf("hooks"))
	}
}

// otherHandlers names the handlers of an event that are not ours.
func (d *document) otherHandlers(event string) []string {
	var names []string
	groups := d.groups(event)
	if groups == nil {
		return nil
	}
	for _, group := range groups.items {
		for _, handler := range handlersOf(group) {
			if d.isOurs(handler) {
				continue
			}
			command := d.text(handler.get("command"))
			if handler.get("args") == nil {
				command, _ = cutWord(command)
			}
			names = append(names, handlerName(
				d.text(handler.get("type")), command, d.text(handler.get("url")), d.text(handler.get("tool"))))
		}
	}
	return names
}

// handlerName is a short name for a hook. It leaves out arguments, which can
// hold secrets.
func handlerName(kind, command, address, tool string) string {
	switch {
	case command != "":
		return baseName(command)
	case address != "":
		if u, err := url.Parse(address); err == nil && u.Host != "" {
			return u.Host
		}
	case tool != "":
		return tool
	}
	if kind == "" {
		return "unknown"
	}
	return kind + " hook"
}
