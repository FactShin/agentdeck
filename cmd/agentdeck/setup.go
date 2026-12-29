package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"agentdeck/internal/desktop"
	"agentdeck/internal/install"
	"agentdeck/internal/local"
	"agentdeck/internal/wire"
)

func program(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func cmdInstall(args []string) error {
	f := flag.NewFlagSet("install", flag.ContinueOnError)
	yes := f.Bool("yes", false, "do not ask before changing settings files")
	dry := f.Bool("dry-run", false, "show what would change and stop")
	noClaude := f.Bool("no-claude", false, "leave Claude Code alone")
	noCodex := f.Bool("no-codex", false, "leave Codex alone")
	if _, err := parse(f, args); err != nil {
		return err
	}
	home, err := local.Home()
	if err != nil {
		return err
	}
	bin := filepath.Join(home, "bin")
	hook := filepath.Join(bin, program("agentdeck-hook"))

	var targets []install.Target
	if !*noClaude {
		targets = append(targets, install.Target{Tool: wire.Claude, ClaudeVersion: claudeVersion()})
	}
	if !*noCodex {
		targets = append(targets, install.Target{Tool: wire.Codex})
	}
	changes, err := plan(targets, func(t install.Target) (install.Change, error) { return install.Plan(t, hook) })
	if err != nil {
		return err
	}
	fmt.Println("The programs go to", bin)
	describe(changes)
	if *dry {
		return nil
	}
	if !*yes && !confirm("Go ahead?") {
		fmt.Println("Nothing was changed.")
		return nil
	}
	if err := copyPrograms(home, bin); err != nil {
		return err
	}
	if err := apply(changes); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := startCommand(runtime.GOOS, filepath.Join(bin, program("agentdeck")))
	if _, err := local.Status(ctx, home); err == nil {
		fmt.Printf("\nThe old version is still running. Run \"agentdeck stop\", then start the new one with:\n\n%s\n", start)
		return nil
	}
	fmt.Printf("\nDone. Start it with:\n\n%s\n", start)
	return nil
}

var plainPath = regexp.MustCompile(`^[\w:\\/.-]+$`)

// startCommand can be pasted into a terminal, whatever the user folder is
// called.
func startCommand(system, exe string) string {
	switch {
	case plainPath.MatchString(exe):
		return "  " + exe + " run"
	case system == "windows":
		return "  In PowerShell:  & '" + strings.ReplaceAll(exe, "'", "''") + "' run\n" +
			`  In cmd:         "` + exe + `" run`
	}
	return "  '" + strings.ReplaceAll(exe, "'", `'\''`) + "' run"
}

func cmdUninstall(args []string) error {
	f := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	yes := f.Bool("yes", false, "do not ask before changing settings files")
	if _, err := parse(f, args); err != nil {
		return err
	}
	changes, err := plan([]install.Target{{Tool: wire.Claude}, {Tool: wire.Codex}}, install.Remove)
	if err != nil {
		return err
	}
	describe(changes)
	if !*yes && !confirm("Go ahead?") {
		fmt.Println("Nothing was changed.")
		return nil
	}
	if err := apply(changes); err != nil {
		return err
	}
	// This also removes an entry that was turned off in the Task Manager.
	what, err := desktop.SetAutostart(false, "", nil)
	if err != nil {
		return err
	}
	fmt.Println(what)
	home, err := local.Home()
	if err != nil {
		return err
	}
	fmt.Println("\nDone. To remove everything else, run \"agentdeck stop\" and delete", home)
	return nil
}

func plan(targets []install.Target, f func(install.Target) (install.Change, error)) ([]install.Change, error) {
	var changes []install.Change
	for _, t := range targets {
		c, err := f(t)
		if err != nil {
			return nil, err
		}
		changes = append(changes, c)
	}
	return changes, nil
}

var toolNames = map[wire.Tool]string{wire.Claude: "Claude Code", wire.Codex: "Codex"}

func describe(changes []install.Change) {
	for _, c := range changes {
		fmt.Printf("\n%s: %s\n", toolNames[c.Tool], c.Path)
		if c.Empty() {
			fmt.Println("  nothing to change")
			continue
		}
		for _, part := range []struct {
			what   string
			events []string
		}{{"add", c.Added}, {"update", c.Updated}, {"remove", c.Removed}} {
			if len(part.events) > 0 {
				fmt.Printf("  %s hooks: %s\n", part.what, strings.Join(part.events, ", "))
			}
		}
		if c.Backup != "" {
			fmt.Println("  the old file is kept as", filepath.Base(c.Backup))
		}
		for _, p := range c.OtherPermissionHooks {
			fmt.Println("  note: another program also answers permission requests:", p)
		}
		for _, n := range c.Notes {
			fmt.Println("  note:", n)
		}
	}
	fmt.Println()
}

func apply(changes []install.Change) error {
	for _, c := range changes {
		if c.Empty() {
			continue
		}
		if err := install.Apply(c); err != nil {
			return fmt.Errorf("%s: %w", toolNames[c.Tool], err)
		}
		fmt.Println(toolNames[c.Tool]+":", "updated")
		if c.NeedsApproval {
			fmt.Println("  Codex runs new hooks only after you approve them: start codex and type /hooks")
		}
	}
	return nil
}

// claudeVersion is empty if Claude Code is not on the path or does not answer.
func claudeVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "claude", "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// copyPrograms puts both programs in a folder only this user can write to,
// because Codex trusts a hook by its path and not by its contents.
func copyPrograms(home, bin string) error {
	if err := local.EnsurePrivate(home); err != nil {
		return err
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	// Go can't follow a Windows junction here. The system can, so the path
	// works as it is.
	if real, err := filepath.EvalSymlinks(self); err == nil {
		self = real
	}
	from := filepath.Dir(self)
	for _, name := range []string{program("agentdeck"), program("agentdeck-hook")} {
		if err := copyProgram(filepath.Join(from, name), filepath.Join(bin, name)); err != nil {
			return err
		}
	}
	return nil
}

func copyProgram(from, to string) error {
	if a, err := os.Stat(from); err != nil {
		return fmt.Errorf("%s has to be in the same folder as agentdeck: %w", filepath.Base(from), err)
	} else if b, err := os.Stat(to); err == nil && os.SameFile(a, b) {
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	// Windows cannot replace a running program but can rename it.
	old := to + ".old"
	if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("an older agentdeck is still running. Run \"agentdeck stop\" and try again: %w", err)
	}
	fresh := to + ".new"
	if err := os.WriteFile(fresh, data, 0o700); err != nil {
		return err
	}
	if err := os.Rename(to, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(fresh, to)
}

func cmdAutostart(args []string) error {
	f := flag.NewFlagSet("autostart", flag.ContinueOnError)
	rest, err := parse(f, args, "on|off")
	if err != nil {
		return err
	}
	on, err := onOff(rest[0])
	if err != nil {
		return err
	}
	home, err := local.Home()
	if err != nil {
		return err
	}
	exe := filepath.Join(home, "bin", program("agentdeck"))
	if _, err := os.Stat(exe); on && err != nil {
		return errors.New("run \"agentdeck install\" first")
	}
	args = []string{"run", "--quiet"}
	if os.Getenv(local.HomeVariable) != "" {
		args = append(args, "--home", home) // the variable may not be set at login
	}
	what, err := desktop.SetAutostart(on, exe, args)
	if err != nil {
		return err
	}
	fmt.Println(what)
	return nil
}
