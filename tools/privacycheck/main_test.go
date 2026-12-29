package main

import (
	"os"
	"strings"
	"testing"
)

// Values that must be caught are joined at run time so that this file itself
// passes the check.
func join(parts ...string) string {
	s := ""
	for _, p := range parts {
		s += p
	}
	return s
}

func TestScanCatches(t *testing.T) {
	cases := map[string]string{
		"email address":        join("someone", "@", "mail.test"),
		"home folder path":     join(`C:\Us`, `ers\somebody\x`),
		"IP address":           join("100.", "101.102.103"),
		"tailnet IPv6 address": join("fd7a:115c:", "a1e0:ab12::1"),
		"tailnet name":         join("tail1234", ".ts", ".net"),
		"MAC address":          join("aa:bb:cc:", "dd:ee:ff"),
		"UUID or session id":   join("12345678-1234-", "1234-1234-123456789abc"),
		"access token":         join("gh", "p_", "abcdefghijklmnopqrstuvwxyz"),
		"private key":          join("-----BEGIN ", "PRIVATE KEY-----"),
		"personal word":        "path/to/SomeBody/file",
	}
	for want, text := range cases {
		found := scan("notes.md", []byte("first line\n"+text+"\n"), []string{"somebody"})
		hit := false
		for _, f := range found {
			hit = hit || (f.rule == want && f.line == 2)
		}
		if !hit {
			t.Errorf("%s: not caught on line 2, got %v", want, found)
		}
	}
}

func TestScanAllowsPlaceholders(t *testing.T) {
	for _, text := range []string{
		"pad@example.com", "noreply@anthropic.com",
		`C:\Users\you\.claude`, "/home/you/.codex", "/Users/you/x",
		"127.0.0.1", "0.0.0.0", "192.0.2.10", "100.64.0.0/10",
		"example-mac.ts.net", "00000000-0000-4000-8000-000000000001",
		"999.1.2.3",
	} {
		if found := scan("notes.md", []byte(text), nil); len(found) != 0 {
			t.Errorf("%q should be allowed, got %v", text, found)
		}
	}
}

func TestScanIgnoresSVGNumbersButNotText(t *testing.T) {
	ip := join("100.", "101.102.103")
	if found := scan("a.svg", []byte(`<path d="M`+ip+` 5"/>`), nil); len(found) != 0 {
		t.Errorf("path data should be ignored, got %v", found)
	}
	if found := scan("a.svg", []byte(`<text>`+ip+`</text>`), nil); len(found) != 1 {
		t.Errorf("visible text must be checked, got %v", found)
	}
}

func TestIdentity(t *testing.T) {
	if f := checkIdentity("Dev <1+dev@users.noreply.github.com> 1 +0000", "a", []string{"jane"}); f != nil {
		t.Errorf("no-reply identity refused: %v", f)
	}
	for _, id := range []string{"Dev <dev@example.com> 1 +0000", "broken"} {
		if f := checkIdentity(id, "a", nil); len(f) != 1 {
			t.Errorf("%q should be refused", id)
		}
	}
}

func TestRealNameInTheCommit(t *testing.T) {
	ident := "Jane Doe <1+dev@users.noreply.github.com> 1 +0000"
	if f := checkIdentity(ident, "a", []string{"jane doe"}); len(f) != 1 {
		t.Errorf("got %v", f)
	}
}

func TestUTF16IsRead(t *testing.T) {
	for _, big := range []bool{false, true} {
		data := []byte{0xff, 0xfe}
		if big {
			data = []byte{0xfe, 0xff}
		}
		for _, b := range []byte("by some" + "one") {
			if big {
				data = append(data, 0, b)
			} else {
				data = append(data, b, 0)
			}
		}
		if f := scan("notes.txt", data, []string{"someone"}); len(f) != 1 {
			t.Errorf("big endian %v: got %v", big, f)
		}
	}
}

func TestHistoryIncludesTagsAndOldFileNames(t *testing.T) {
	t.Chdir(t.TempDir())
	for name, value := range map[string]string{
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "Dev", "GIT_AUTHOR_EMAIL": "1+dev@users.noreply.github.com",
		"GIT_COMMITTER_NAME": "Dev", "GIT_COMMITTER_EMAIL": "1+dev@users.noreply.github.com",
	} {
		t.Setenv(name, value)
	}
	do := func(args ...string) {
		t.Helper()
		if _, err := git(args...); err != nil {
			t.Fatal(err)
		}
	}
	file := func(name string) {
		t.Helper()
		if err := os.WriteFile(name, []byte("same text"), 0o600); err != nil {
			t.Fatal(err)
		}
		do("add", "-A")
		do("commit", "-m", "Add a file")
	}
	do("init", "-q")
	file("notes.txt")
	file("some" + "body.txt")
	do("rm", "-q", "some"+"body.txt")
	do("commit", "-m", "Remove it")
	do("tag", "-a", "v1", "-m", "Thanks to some"+"body")
	t.Setenv("GIT_COMMITTER_EMAIL", "dev@example.com")
	do("tag", "-a", "v2", "-m", "Second")

	found, err := checkHistory([]string{"somebody"})
	if err != nil {
		t.Fatal(err)
	}
	var where []string
	for _, f := range found {
		where = append(where, f.where)
	}
	if got := strings.Join(where, ", "); got != "file name somebody.txt, tag v1, tag v2" && got != "file name somebody.txt, tag v2, tag v1" {
		t.Errorf("found it in: %s", got)
	}
}
