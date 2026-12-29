// Command privacycheck refuses a commit that would publish personal data.
//
//	privacycheck staged          check everything staged, and the commit identity
//	privacycheck message FILE    check a commit message
//	privacycheck history         check every version of every file, and every commit
//
// install.sh in this folder makes Git run it before each commit and merge.
//
// It knows general patterns (emails, home folders, addresses, tokens, session
// ids). It also looks up this computer's user name and machine name when it
// runs, and reads extra words from .git/private-words, one on each line. No branch
// can change that file. A finding names the file, line and rule but never repeats
// the matched text.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
)

type rule struct {
	name string
	re   *regexp.Regexp
	ok   func(match string) bool // true when the match is a known harmless value
}

type finding struct {
	where string
	line  int
	rule  string
}

var (
	placeholderUsers = map[string]bool{
		"you": true, "me": true, "user": true, "username": true, "name": true,
		"example": true, "public": true, "runner": true, "demo": true,
	}
	svgPathData = regexp.MustCompile(`(?s)\b(d|points|values|viewBox|transform|keyTimes|keySplines|path)="[^"]*"`)
)

func rules() []rule {
	return []rule{
		{"email address", regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`), okEmail},
		{"home folder path", regexp.MustCompile(`(?i)(?:[a-z]:[\\/]+users[\\/]+|/users/|/home/)[A-Za-z0-9._\-]+`), okHome},
		{"IP address", regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`), okIP},
		{"tailnet IPv6 address", regexp.MustCompile(`(?i)\bfd7a:115c:a1e0:[0-9a-f:]+`), nil},
		{"tailnet name", regexp.MustCompile(`(?i)\b[a-z0-9\-]+\.ts\.net\b`), okTailnet},
		{"MAC address", regexp.MustCompile(`(?i)\b(?:[0-9a-f]{2}[:\-]){5}[0-9a-f]{2}\b`), nil},
		{"UUID or session id", regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`), okUUID},
		{"access token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_\-]{20,}|xox[abprs]-[A-Za-z0-9\-]{10,}|AKIA[0-9A-Z]{16}|tskey-[A-Za-z0-9\-]{10,})`), nil},
		{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`), nil},
	}
}

func okEmail(m string) bool {
	m = strings.ToLower(m)
	domain := m[strings.LastIndex(m, "@")+1:]
	return m == "noreply@anthropic.com" || m == "noreply@github.com" ||
		domain == "users.noreply.github.com" ||
		domain == "example.com" || domain == "example.org" || domain == "example.net"
}

func okHome(m string) bool {
	parts := strings.FieldsFunc(m, func(r rune) bool { return r == '/' || r == '\\' })
	return placeholderUsers[strings.ToLower(parts[len(parts)-1])]
}

func okIP(m string) bool {
	a, err := netip.ParseAddr(m)
	if err != nil {
		return true // out of range, so not an address
	}
	if a.IsLoopback() || a.IsUnspecified() {
		return true
	}
	// Ranges reserved for documentation, and the edges of the tailnet range.
	for _, p := range []string{"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24"} {
		if netip.MustParsePrefix(p).Contains(a) {
			return true
		}
	}
	return m == "100.64.0.0" || m == "100.127.255.255"
}

func okTailnet(m string) bool {
	return strings.HasPrefix(strings.ToLower(m), "example")
}

// Made-up ids in tests and docs start with eight zeros.
func okUUID(m string) bool { return strings.HasPrefix(m, "00000000-") }

// localWords are the names this computer would leak, plus the user's own list.
func localWords(gitDir string) []string {
	seen := map[string]bool{}
	var words []string
	add := func(w string) {
		w = strings.ToLower(strings.TrimSpace(w))
		if len(w) < 4 || placeholderUsers[w] || seen[w] {
			return
		}
		seen[w] = true
		words = append(words, w)
	}
	if u, err := user.Current(); err == nil {
		add(u.Username[strings.LastIndexAny(u.Username, `\/`)+1:])
		add(u.Name)
		add(filepath.Base(u.HomeDir))
	}
	if h, err := os.Hostname(); err == nil {
		add(h)
		add(strings.SplitN(h, ".", 2)[0])
	}
	if b, err := os.ReadFile(filepath.Join(gitDir, "private-words")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(l), "#") {
				add(l)
			}
		}
	}
	return words
}

func scan(where string, data []byte, words []string) []finding {
	data = asUTF8(data)
	if strings.HasSuffix(strings.ToLower(where), ".svg") {
		data = svgPathData.ReplaceAllFunc(data, func(m []byte) []byte {
			return bytes.Repeat([]byte("\n"), bytes.Count(m, []byte("\n")))
		})
	}
	var out []finding
	lineOf := func(at int) int { return bytes.Count(data[:at], []byte("\n")) + 1 }
	for _, r := range rules() {
		for _, loc := range r.re.FindAllIndex(data, -1) {
			if r.ok != nil && r.ok(string(data[loc[0]:loc[1]])) {
				continue
			}
			out = append(out, finding{where, lineOf(loc[0]), r.name})
		}
	}
	lower := bytes.ToLower(data)
	for _, w := range words {
		if at := bytes.Index(lower, []byte(w)); at >= 0 {
			out = append(out, finding{where, lineOf(at), "personal word"})
		}
	}
	return out
}

// asUTF8 converts UTF-16 text, which is what ">" writes in older versions of
// PowerShell. Every rule would miss it otherwise.
func asUTF8(data []byte) []byte {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		order = binary.LittleEndian
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		order = binary.BigEndian
	default:
		return data
	}
	units := make([]uint16, 0, len(data)/2)
	for i := 2; i+1 < len(data); i += 2 {
		units = append(units, order.Uint16(data[i:]))
	}
	return []byte(string(utf16.Decode(units)))
}

func git(args ...string) ([]byte, error) { return gitWith(nil, args...) }

func gitWith(stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func checkIdentity(ident, where string, words []string) []finding {
	if name, _, _ := strings.Cut(ident, "<"); len(scan(where, []byte(name), words)) > 0 {
		return []finding{{where, 1, "commit name is a personal word"}}
	}
	start, end := strings.Index(ident, "<"), strings.Index(ident, ">")
	if start < 0 || end < start {
		return []finding{{where, 1, "commit identity is unreadable"}}
	}
	email := strings.ToLower(ident[start+1 : end])
	if strings.HasSuffix(email, "@users.noreply.github.com") || email == "noreply@github.com" {
		return nil
	}
	return []finding{{where, 1, "commit identity is not a GitHub no-reply email"}}
}

func checkStaged(words []string) ([]finding, error) {
	var out []finding
	for _, who := range []string{"GIT_AUTHOR_IDENT", "GIT_COMMITTER_IDENT"} {
		id, err := git("var", who)
		if err != nil {
			return nil, err
		}
		out = append(out, checkIdentity(string(id), who, words)...)
	}
	list, err := git("diff", "--cached", "--name-only", "--diff-filter=ACMRT", "-z")
	if err != nil {
		return nil, err
	}
	for _, name := range strings.Split(strings.Trim(string(list), "\x00"), "\x00") {
		if name == "" {
			continue
		}
		out = append(out, scan("file name "+name, []byte(name), words)...)
		data, err := git("show", ":"+name)
		if err != nil {
			return nil, err
		}
		out = append(out, scan(name, data, words)...)
	}
	return out, nil
}

func checkHistory(words []string) ([]finding, error) {
	var out []finding
	commits, err := git("log", "--all", "-z", "--format=%H%n%an <%ae>%n%cn <%ce>%n%B")
	if err != nil {
		return nil, err
	}
	for _, c := range strings.Split(string(commits), "\x00") {
		if c == "" {
			continue
		}
		part := strings.SplitN(c, "\n", 4)
		if len(part) != 4 || len(part[0]) < 7 {
			return nil, errors.New("git log: unexpected output")
		}
		id := part[0][:7]
		out = append(out, checkIdentity(part[1], "commit "+id, words)...)
		out = append(out, checkIdentity(part[2], "commit "+id, words)...)
		out = append(out, scan("message of "+id, []byte(part[3]), words)...)
	}
	// The list of objects names each file only once, whatever else it was called.
	files, err := git("log", "--all", "-m", "--name-only", "--format=", "-z")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, name := range strings.Split(string(files), "\x00") {
		if name = strings.TrimSpace(name); name != "" && !seen[name] {
			seen[name] = true
			out = append(out, scan("file name "+name, []byte(name), words)...)
		}
	}
	objects, err := git("rev-list", "--all", "--objects")
	if err != nil {
		return nil, err
	}
	var ids strings.Builder
	var names []string
	for _, l := range strings.Split(string(objects), "\n") {
		if id, name, _ := strings.Cut(l, " "); name != "" {
			ids.WriteString(id + "\n")
			names = append(names, name)
		}
	}
	// One git for all of them. Starting one for each takes minutes on Windows.
	data, err := gitWith(strings.NewReader(ids.String()), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		var id, kind string
		var size int
		head, rest, _ := bytes.Cut(data, []byte("\n"))
		if _, err := fmt.Sscan(string(head), &id, &kind, &size); err != nil || size < 0 || size >= len(rest) || len(id) < 7 {
			return nil, fmt.Errorf("git cat-file: unexpected output for %s", name)
		}
		switch body := rest[:size]; kind {
		case "blob":
			out = append(out, scan(name+" ("+id[:7]+")", body, words)...)
		case "tag":
			out = append(out, checkTag(name, string(body), words)...)
		}
		data = rest[size+1:]
	}
	return out, nil
}

// checkTag looks at an annotated tag. No hook runs when one is made.
func checkTag(name, data string, words []string) []finding {
	head, message, _ := strings.Cut(data, "\n\n")
	out := scan("tag "+name, []byte(name+"\n"+message), words)
	for _, line := range strings.Split(head, "\n") {
		if who, found := strings.CutPrefix(line, "tagger "); found {
			out = append(out, checkIdentity(who, "tag "+name, words)...)
		}
	}
	return out
}

func run(args []string) ([]finding, error) {
	// The shared one, so that linked worktrees use the same words.
	dir, err := git("rev-parse", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	words := localWords(strings.TrimSpace(string(dir)))
	switch {
	case len(args) == 1 && args[0] == "staged":
		return checkStaged(words)
	case len(args) == 1 && args[0] == "history":
		return checkHistory(words)
	case len(args) == 2 && args[0] == "message":
		data, err := os.ReadFile(args[1])
		if err != nil {
			return nil, err
		}
		return scan("commit message", data, words), nil
	}
	return nil, errors.New("usage: privacycheck staged | history | message FILE")
}

func main() {
	found, err := run(os.Args[1:])
	if err != nil {
		// A check that could not run must not let the commit through.
		fmt.Fprintln(os.Stderr, "privacycheck could not run:", err)
		os.Exit(2)
	}
	if len(found) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "privacycheck stopped this. Look at:")
	for _, f := range found {
		fmt.Fprintf(os.Stderr, "  %s:%d  %s\n", f.where, f.line, f.rule)
	}
	os.Exit(1)
}
