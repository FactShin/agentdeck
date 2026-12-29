package config

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Load reads the settings file at path. A missing file means the defaults, and
// so does every setting the file leaves out. The error lists everything that
// is wrong with the file, one problem per line.
func Load(path string) (Config, error) {
	src, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read the settings: %w", err)
	}
	return parse(filepath.Base(path), src)
}

func parse(file string, src []byte) (Config, error) {
	c, problems := apply(Default(), src)
	if len(problems) > 0 {
		return Config{}, problemError{file, problems}
	}
	return c, nil
}

// problem is one thing the user has to fix.
type problem struct {
	line int // 0 when unknown
	text string
}

type problemError struct {
	file     string
	problems []problem
}

func (e problemError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s needs fixing:", e.file)
	for _, p := range e.problems {
		b.WriteString("\n  ")
		if p.line > 0 {
			fmt.Fprintf(&b, "line %d: ", p.line)
		}
		b.WriteString(p.text)
	}
	return b.String()
}

// apply changes base to what src says.
func apply(base Config, src []byte) (Config, []problem) {
	var tree map[string]any
	if err := toml.Unmarshal(src, &tree); err != nil {
		return Config{}, []problem{syntaxProblem(err)}
	}

	lines := lineIndex(src)
	var problems []problem
	report := func(name, text string) {
		problems = append(problems, problem{lines.find(name), text})
	}
	base.Controls = maps.Clone(base.Controls)
	set := map[string]bool{}
	walk(tree, "", func(name string, value any) {
		if err := applyOne(&base, name, value); err != nil {
			report(name, err.Error())
			return
		}
		set[name] = true
	})
	for _, name := range settleHeldKeys(&base, set) {
		report(name, describe(name)+` can't be combined with tap or hold on the same key. Remove one of them or set it to "none"`)
	}

	slices.SortStableFunc(problems, func(a, b problem) int {
		return cmp.Or(cmp.Compare(a.line, b.line), cmp.Compare(a.text, b.text))
	})
	return base, problems
}

// walk calls visit for every setting, and for every section that is unknown.
func walk(tree map[string]any, section string, visit func(name string, value any)) {
	for key, value := range tree {
		name := key
		if section != "" {
			name = section + "." + key
		}
		if sub, ok := value.(map[string]any); ok && isSection(name) {
			walk(sub, name, visit)
			continue
		}
		visit(name, value)
	}
}

func applyOne(c *Config, name string, value any) error {
	if set, ok := settings[name]; ok {
		if err := set(c, value); err != nil {
			return fmt.Errorf("%s: %w", describe(name), err)
		}
		return nil
	}
	if isSection(name) {
		return fmt.Errorf("%s is a section. Write [%s] on a line of its own and its settings below it", name, name)
	}
	if _, ok := value.(map[string]any); ok {
		return fmt.Errorf("there is no section [%s]. The sections are %s", name, strings.Join(sections(), ", "))
	}
	section, key := split(name)
	if section == "" {
		return fmt.Errorf("there is no setting %q outside a section. Those are %s", key, strings.Join(settingsIn(""), ", "))
	}
	return fmt.Errorf("[%s] has no setting %q. It has %s", section, key, strings.Join(settingsIn(section), ", "))
}

func describe(name string) string {
	section, key := split(name)
	if section == "" {
		return key
	}
	return key + " in [" + section + "]"
}

func split(name string) (section, key string) {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[:i], name[i+1:]
	}
	return "", name
}

func isSection(name string) bool {
	for known := range settings {
		if strings.HasPrefix(known, name+".") {
			return true
		}
	}
	return false
}

func sections() []string {
	seen := map[string]bool{}
	for name := range settings {
		if section, _ := split(name); section != "" {
			seen[section] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

func settingsIn(section string) []string {
	var found []string
	for name := range settings {
		if s, key := split(name); s == section {
			found = append(found, key)
		}
	}
	slices.Sort(found)
	return found
}

const backslashHelp = `Write every \ in a path twice, or use / instead`

func syntaxProblem(err error) problem {
	var pe toml.ParseError
	if !errors.As(err, &pe) {
		return problem{text: err.Error()}
	}
	text := "this can't be read: " + pe.Message
	if strings.Contains(pe.Message, "escape") {
		text += ". " + backslashHelp
	}
	return problem{pe.Position.Line, text}
}
