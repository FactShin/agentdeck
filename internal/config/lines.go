package config

import (
	"regexp"
	"strings"
)

// lineNumbers maps a dotted setting or section name to the line it is on.
type lineNumbers map[string]int

var (
	sectionLine = regexp.MustCompile(`^\s*\[\[?([^\[\]]+)\]`)
	settingLine = regexp.MustCompile(`^\s*([A-Za-z0-9_\-."' \t]+?)\s*=`)
)

// lineIndex finds the lines by itself because the TOML package does not say
// where a value came from. It only serves error messages.
func lineIndex(src []byte) lineNumbers {
	index := lineNumbers{}
	section := ""
	for i, line := range strings.Split(string(src), "\n") {
		if m := sectionLine.FindStringSubmatch(line); m != nil {
			name := plainName(m[1])
			section = name + "."
			index.add(name, i+1)
		} else if m := settingLine.FindStringSubmatch(line); m != nil {
			index.add(section+plainName(m[1]), i+1)
		}
	}
	return index
}

// add also records the sections around name, because [a.b] creates a as well.
func (l lineNumbers) add(name string, line int) {
	for ; name != ""; name, _ = split(name) {
		if _, ok := l[name]; !ok {
			l[name] = line
		}
	}
}

// find falls back to the enclosing section, for example for an inline table.
func (l lineNumbers) find(name string) int {
	for name != "" {
		if line, ok := l[name]; ok {
			return line
		}
		name, _ = split(name)
	}
	return 0
}

func plainName(s string) string {
	parts := strings.Split(s, ".")
	for i, p := range parts {
		parts[i] = strings.Trim(p, " \t\"'")
	}
	return strings.Join(parts, ".")
}
