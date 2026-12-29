// Package install adds the agentdeck hooks to the settings of Claude Code and
// Codex, and takes them out again.
//
// Plan and Remove only work out what would change. Apply writes it.
package install

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"agentdeck/internal/wire"
)

// Target says whose settings to change.
type Target struct {
	Tool wire.Tool
	// Dir is the settings folder. Empty means the one the tool itself uses:
	// CLAUDE_CONFIG_DIR or ~/.claude, CODEX_HOME or ~/.codex.
	Dir string
	// ClaudeVersion is what "claude --version" prints. Empty means unknown, and
	// then no hook is added that an older version would complain about.
	ClaudeVersion string
}

// Change describes what Apply would do.
type Change struct {
	Tool wire.Tool
	Path string // the settings file
	// Backup is where Apply keeps a copy of the old file. Empty means there is
	// no old file.
	Backup string

	Added, Updated, Removed []string // event names

	// OtherPermissionHooks names other programs that answer permission requests.
	// In Claude Code it is not documented which answer wins. In Codex any
	// refusal wins.
	OtherPermissionHooks []string
	// NeedsApproval means the user has to approve the hooks inside Codex, with
	// /hooks or on its next start, before they run.
	NeedsApproval bool
	// Notes are full sentences for the user.
	Notes []string

	file   string // Path with links followed
	exists bool
	before []byte
	after  []byte
}

// Empty reports whether there is nothing to do.
func (c Change) Empty() bool { return bytes.Equal(c.before, c.after) }

// After returns the new content of the settings file, for a preview.
func (c Change) After() []byte { return bytes.Clone(c.after) }

// Path returns the file the hooks go into.
func (t Target) Path() (string, error) {
	var variable, folder, file string
	switch t.Tool {
	case wire.Claude:
		variable, folder, file = "CLAUDE_CONFIG_DIR", ".claude", "settings.json"
	case wire.Codex:
		variable, folder, file = "CODEX_HOME", ".codex", "hooks.json"
	default:
		return "", fmt.Errorf("unknown tool %q", t.Tool)
	}
	dir := t.Dir
	if dir == "" {
		dir = os.Getenv(variable)
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find your home folder: %w", err)
		}
		dir = filepath.Join(home, folder)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, file), nil
}

// Plan works out how to add our hooks, or bring them up to date, so that they
// start hookExe. It writes nothing. The caller has to make sure that hookExe
// exists and is in a folder that other users cannot write to.
func Plan(target Target, hookExe string) (Change, error) {
	if err := checkProgram(hookExe); err != nil {
		return Change{}, err
	}
	change, doc, err := open(target)
	if err != nil {
		return Change{}, err
	}
	if err := change.install(doc, hookExe, target.ClaudeVersion); err != nil {
		return Change{}, err
	}
	change.nameBackup()
	change.OtherPermissionHooks = append(change.OtherPermissionHooks, change.inlineCodexHooks()...)
	return change, nil
}

// Remove works out how to take our hooks out again. Like Plan it writes
// nothing: pass the result to Apply.
func Remove(target Target) (Change, error) {
	change, doc, err := open(target)
	if err != nil || !change.exists {
		return change, err
	}
	change.uninstall(doc)
	change.nameBackup()
	return change, nil
}

// open reads the settings file. A file that is missing counts as empty.
func open(target Target) (Change, *document, error) {
	path, err := target.Path()
	if err != nil {
		return Change{}, nil, err
	}
	change := Change{Tool: target.Tool, Path: path}
	var doc *document
	if change.file, err = followLinks(path); err == nil {
		change.before, err = os.ReadFile(change.file)
		change.exists = err == nil
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	}
	if err == nil {
		doc, err = load(change.before)
	}
	if err != nil {
		return Change{}, nil, fmt.Errorf("cannot use %s: %w. Nothing was changed. Fix that and try again", path, err)
	}
	change.after = change.before
	return change, doc, nil
}

func load(content []byte) (*document, error) {
	doc, err := parseDocument(content)
	if err != nil {
		return nil, err
	}
	return doc, doc.checkShape()
}

// install adds or updates our hooks in doc and records what it did.
func (c *Change) install(doc *document, hookExe, claudeVersion string) error {
	var wanted []hook
	switch c.Tool {
	case wire.Claude:
		version, known := parseVersion(claudeVersion)
		if known && slices.Compare(version, execFormVersion) < 0 {
			return errors.New("this version of Claude Code is too old for agentdeck: update it to 2.1.139 or later and try again")
		}
		interrupt := known && slices.Compare(version, interruptVersion) >= 0
		if !known {
			interrupt = len(doc.ours(interruptEvent)) > 0 // added when the version was known
		}
		wanted = claudeHooks(hookExe, interrupt)
	case wire.Codex:
		wanted = codexHooks(hookExe)
	}

	for _, h := range wanted {
		places := doc.ours(h.event)
		if len(places) == 0 {
			doc.addHook(h)
			c.Added = append(c.Added, h.event)
			continue
		}
		updated := doc.updateHook(h, places[0])
		for _, extra := range slices.Backward(places[1:]) {
			c.warnAboutMoved(doc, h.event, extra)
			doc.removeHook(h.event, extra)
			updated = true
		}
		if updated {
			c.Updated = append(c.Updated, h.event)
		}
	}
	c.removeOurs(doc, func(event string) bool {
		return slices.ContainsFunc(wanted, func(h hook) bool { return h.event == event })
	})
	c.finish(doc)
	c.NeedsApproval = c.Tool == wire.Codex && !c.Empty()
	c.OtherPermissionHooks = doc.otherHandlers("PermissionRequest")
	return nil
}

func (c *Change) uninstall(doc *document) {
	c.removeOurs(doc, func(string) bool { return false })
	c.finish(doc)
}

// followLinks returns the real file behind path, so that a linked settings file
// stays a link.
func followLinks(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err == nil {
		return real, nil
	}
	// Go can't follow a folder that is a Windows junction. The system can, so
	// only the file itself matters: is it there, and is it a link?
	info, linkErr := os.Lstat(path)
	switch {
	case errors.Is(linkErr, fs.ErrNotExist):
		return path, nil
	case linkErr != nil:
		return "", linkErr
	case info.Mode()&fs.ModeSymlink == 0:
		return path, nil
	}
	// Elsewhere there are no junctions, so the link leads nowhere.
	if runtime.GOOS == "windows" {
		target, err := os.Readlink(path)
		if err == nil && !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		if info, err := os.Lstat(target); err == nil && info.Mode()&fs.ModeSymlink == 0 {
			return target, nil
		}
	}
	return "", errors.New("it is a link to a file that cannot be found")
}

func (c *Change) removeOurs(doc *document, keep func(event string) bool) {
	for _, event := range doc.events() {
		places := doc.ours(event)
		if len(places) == 0 || keep(event) {
			continue
		}
		for _, at := range slices.Backward(places) {
			c.warnAboutMoved(doc, event, at)
			doc.removeHook(event, at)
		}
		c.Removed = append(c.Removed, event)
	}
}

// warnAboutMoved tells the user when removing a hook moves later ones up. Codex
// asks about a hook again when its position changes.
func (c *Change) warnAboutMoved(doc *document, event string, at place) {
	groups := doc.groups(event).items
	moves := at.handler+1 < len(handlersOf(groups[at.group])) ||
		len(handlersOf(groups[at.group])) == 1 && at.group+1 < len(groups)
	if c.Tool == wire.Codex && moves {
		c.note(fmt.Sprintf("Codex will ask you to approve your other %s hooks again, because they move up.", event))
	}
}

func (c *Change) note(sentence string) {
	if !slices.Contains(c.Notes, sentence) {
		c.Notes = append(c.Notes, sentence)
	}
}

func (c *Change) finish(doc *document) {
	if len(c.Added)+len(c.Updated)+len(c.Removed) > 0 {
		c.after = doc.bytes()
	}
	for _, event := range doc.events() {
		for _, group := range doc.groups(event).items {
			for _, handler := range handlersOf(group) {
				if _, mixed := doc.startsOurs(handler); mixed {
					c.note(fmt.Sprintf("One of your %s hooks starts %s together with something else. It was left as it is. Edit it by hand.", event, programName))
				}
			}
		}
	}
	switch c.Tool {
	case wire.Claude:
		if n := doc.root.get("disableAllHooks"); n != nil && doc.holds(n, true) {
			c.note(`"disableAllHooks" is on in this file, so Claude Code runs no hooks. Set it to false to use agentdeck.`)
		}
	case wire.Codex:
		if len(doc.bom) > 0 {
			c.note("This file starts with a byte order mark, and Codex cannot read it. Save it as plain UTF-8.")
		}
		for _, m := range doc.root.members {
			if m.key != "hooks" && m.key != "description" {
				c.note(fmt.Sprintf("Codex does not know %q in this file and ignores the whole file because of it. Remove it.", m.key))
			}
		}
	}
}

// nameBackup picks a free name next to the settings file. For a linked file
// that is the folder of the link, because the real one may be in a repository.
func (c *Change) nameBackup() {
	if !c.exists || c.Empty() {
		return
	}
	base := c.Path + ".agentdeck-" + time.Now().Format("20060102-150405")
	c.Backup = base + ".bak"
	for i := 2; ; i++ {
		if _, err := os.Lstat(c.Backup); err != nil {
			return
		}
		c.Backup = base + "-" + strconv.Itoa(i) + ".bak"
	}
}

func checkProgram(hookExe string) error {
	if !filepath.IsAbs(hookExe) {
		return fmt.Errorf("the hook program needs a full path, not %q", hookExe)
	}
	if strings.ContainsFunc(hookExe, func(r rune) bool { return r < ' ' }) {
		return errors.New("the path of the hook program has a control character in it")
	}
	if !strings.EqualFold(baseName(hookExe), programName) {
		return fmt.Errorf("the hook program has to be called %s, or it could not be found again later", programName)
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(hookExe), ".exe") {
		return errors.New("the hook program has to be an .exe file")
	}
	return nil
}
