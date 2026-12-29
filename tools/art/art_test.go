package main

import (
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
)

const root = "../../"

func setUp(t *testing.T) string {
	t.Helper()
	var err error
	if gp, err = readPins(root + "firmware/config.py"); err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile(root + "README.md")
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(readme), "\r\n", "\n")
}

func TestPicturesAreCurrent(t *testing.T) {
	setUp(t)
	pictures := render()
	for name, svg := range pictures {
		have, err := os.ReadFile(root + "docs/art/" + name)
		if err != nil || strings.ReplaceAll(string(have), "\r\n", "\n") != svg {
			t.Errorf("docs/art/%s is out of date. Run: go run ./tools/art", name)
		}
	}
	files, err := os.ReadDir(root + "docs/art")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if _, ok := pictures[f.Name()]; !ok {
			t.Errorf("docs/art/%s is not drawn by this program", f.Name())
		}
	}
}

func TestPicturesWorkOnGitHub(t *testing.T) {
	setUp(t)
	for name, svg := range render() {
		d := xml.NewDecoder(strings.NewReader(svg))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if !strings.Contains(svg, "prefers-reduced-motion") {
			t.Errorf("%s has no still version", name)
		}
		for _, bad := range []string{"<script", "<text", "<image", "href=", "@import", "NaN", "Inf", "%!"} {
			if strings.Contains(svg, bad) {
				t.Errorf("%s contains %q", name, bad)
			}
		}
	}
}

func TestReadmePinsMatchTheFirmware(t *testing.T) {
	readme := setUp(t)
	_, table, _ := strings.Cut(readme, "<!-- pins:")
	table, _, ok := strings.Cut(table, "<!-- pins end -->")
	if !ok {
		t.Fatal("the pin map is missing")
	}
	rows := regexp.MustCompile(`(?m)^\| ([^|]+) \| GP(\d+) \| (\d+) \|`).FindAllStringSubmatch(table, -1)
	seen := map[string]bool{}
	for _, r := range rows {
		n, known := gp[r[1]]
		if got := "GP" + r[2] + " " + r[3]; !known || got != fmt.Sprintf("GP%d %d", n, physical[n]) {
			t.Errorf("%s: the README says %s, the firmware GP%d on pin %d", r[1], got, n, physical[n])
		}
		seen[r[1]] = true
	}
	if len(seen) != len(gp) {
		t.Errorf("the README lists %d pins, the firmware has %d", len(seen), len(gp))
	}

	// Everywhere else a GP number is followed by its pin number.
	named := map[int]bool{}
	for _, n := range gp {
		named[n] = true
	}
	for _, r := range regexp.MustCompile(`GP(\d+)(?:,| on) pin (\d+)`).FindAllStringSubmatch(readme, -1) {
		var n, p int
		fmt.Sscan(r[1], &n)
		fmt.Sscan(r[2], &p)
		if physical[n] != p || !named[n] {
			t.Errorf("the README says %q", r[0])
		}
	}
}

func TestReadmePictures(t *testing.T) {
	readme := setUp(t)
	pictures := render()
	used := map[string]bool{}
	for _, p := range regexp.MustCompile(`(?s)<picture>.*?</picture>`).FindAllString(readme, -1) {
		m := regexp.MustCompile(`(?s)^<picture>\s*<source media="\(prefers-color-scheme: dark\)" srcset="docs/art/([a-z]+)-dark\.svg">\s*<img src="docs/art/([a-z]+)-light\.svg" width="(?:100%|520|680)" alt="([^"]*)">\s*</picture>$`).FindStringSubmatch(p)
		if m == nil || m[1] != m[2] {
			t.Errorf("unexpected picture:\n%s", p)
			continue
		}
		if pictures[m[1]+"-dark.svg"] == "" {
			t.Errorf("no picture named %s", m[1])
		}
		// The line between two parts is only decoration.
		if (m[3] == "") != (m[1] == "rule") {
			t.Errorf("%s: alt text %q", m[1], m[3])
		}
		used[m[1]] = true
	}
	if len(used) != len(figures) {
		t.Errorf("the README shows %d of %d pictures", len(used), len(figures))
	}
	for _, m := range regexp.MustCompile(`\]\(#([^)]+)\)`).FindAllStringSubmatch(readme, -1) {
		found := false
		for _, h := range regexp.MustCompile(`(?m)^#+ (.+)$`).FindAllStringSubmatch(readme, -1) {
			slug := strings.ReplaceAll(strings.ToLower(regexp.MustCompile(`[^\w\- ]`).ReplaceAllString(h[1], "")), " ", "-")
			found = found || slug == m[1]
		}
		if !found {
			t.Errorf("the README links to #%s, which does not exist", m[1])
		}
	}
}
