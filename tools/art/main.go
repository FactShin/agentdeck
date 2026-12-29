// Command art draws every picture in the README. The pictures come from the
// pin map in firmware/config.py, so they cannot disagree with it.
//
//	go run ./tools/art
package main

import (
	"fmt"
	"os"
	"path/filepath"
)

type figure struct {
	name string
	draw func(theme) *canvas
}

var figures = []figure{
	{"hero", hero},
	{"rule", rule},
	{"states", states},
	{"approval", approval},
	{"journey", journey},
	{"layout", layout},
	{"wiring", wiring},
	{"switch", switchClose},
	{"knob", knobClose},
	{"stick", stickClose},
	{"lights", lightsClose},
	{"screen", screenClose},
	{"stack", stack},
	{"plate", plate},
}

// render returns every picture by file name.
func render() map[string]string {
	out := map[string]string{}
	for _, f := range figures {
		for _, t := range themes {
			out[f.name+"-"+t.name+".svg"] = f.draw(t).String()
		}
	}
	return out
}

func main() {
	dir := filepath.Join("docs", "art")
	if err := run(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir string) error {
	if _, err := os.Stat("go.mod"); err != nil {
		return fmt.Errorf("run this from the top folder of the repo: %w", err)
	}
	var err error
	if gp, err = readPins(filepath.Join("firmware", "config.py")); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, svg := range render() {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(svg), 0o644); err != nil {
			return err
		}
		fmt.Printf("%-24s %4d KB\n", name, len(svg)/1024)
	}
	return nil
}
