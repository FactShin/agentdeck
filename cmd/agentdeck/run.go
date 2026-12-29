package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"agentdeck/internal/app"
	"agentdeck/internal/config"
	"agentdeck/internal/desktop"
	"agentdeck/internal/local"
	"agentdeck/internal/pad"
)

func cmdRun(args []string) error {
	f := flag.NewFlagSet("run", flag.ContinueOnError)
	simulated := f.Bool("sim", false, "use a simulated pad that shows real sessions but cannot approve anything")
	quiet := f.Bool("quiet", false, "write messages to the log file only")
	folder := f.String("home", "", "the agentdeck folder, if AGENTDECK_HOME is not set (autostart uses this)")
	if _, err := parse(f, args); err != nil {
		return err
	}
	if *folder != "" {
		// Sessions that the pad opens inherit it, so their hooks find the way.
		if err := os.Setenv(local.HomeVariable, *folder); err != nil {
			return err
		}
	}
	home, err := local.Home()
	if err != nil {
		return err
	}
	if err := local.EnsurePrivate(home); err != nil {
		return err
	}
	file, err := openLog(home)
	if err != nil {
		return err
	}
	defer file.Close()
	var out io.Writer = file
	if !*quiet {
		console := newPatient(os.Stderr)
		defer console.Close()
		out = io.MultiWriter(file, console)
	}
	err = run(home, *simulated, newLog(out))
	if err != nil {
		// After a start at login nobody sees what main prints.
		newLog(file).Error("agentdeck ended", "reason", err)
	}
	return err
}

func run(home string, simulated bool, log *slog.Logger) error {
	c, err := config.Load(filepath.Join(home, config.FileName))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The lock in local.Serve is what counts. This only says so before a
	// window opens or a page is shown.
	if _, err := local.Status(ctx, home); err == nil {
		return local.ErrAlreadyRunning
	}

	if c.Role == config.Satellite {
		if simulated {
			return errors.New("a simulated pad needs role = \"hub\" in the settings")
		}
		log.Info("agentdeck is running and passes this computer's sessions to the pad")
		return app.RunSatellite(ctx, home, c, log)
	}
	if simulated {
		return app.Simulate(ctx, home, c, log, showPage)
	}

	o := app.HubOptions{
		Home: home, Config: c, Finder: pad.SerialFinder(), Log: log,
		OpenTerminal: desktop.OpenTerminal,
	}
	if c.Card.Enabled {
		o.NewCard = func(events desktop.CardEvents) (app.Card, error) {
			card, err := desktop.NewCard(string(c.Card.Corner), events)
			if err != nil {
				return nil, err // a nil *Card in the interface would look like a card
			}
			return card, nil
		}
	}
	focuser, err := desktop.NewFocuser(desktop.FocusChord)
	if err != nil {
		log.Info("bringing windows forward is limited", "reason", err)
	}
	if focuser != nil {
		defer focuser.Close()
		o.Focuser = focuser
	}
	hub, err := app.NewHub(o)
	if err != nil {
		return err
	}
	log.Info("agentdeck is running, press Ctrl+C to stop")
	return hub.Run(ctx)
}

func cmdSim(args []string) error {
	f := flag.NewFlagSet("sim", flag.ContinueOnError)
	if _, err := parse(f, args); err != nil {
		return err
	}
	_, c, err := settings()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	console := newPatient(os.Stderr)
	defer console.Close()
	return app.Simulate(ctx, "", c, newLog(console), showPage)
}

func showPage(url string) {
	fmt.Println("The simulated pad is at", url)
	fmt.Println("Press Ctrl+C to stop.")
	if os.Getenv("AGENTDECK_NO_BROWSER") != "" {
		return
	}
	open := exec.Command("xdg-open", url)
	switch runtime.GOOS {
	case "windows":
		open = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		open = exec.Command("open", url)
	}
	if open.Start() == nil {
		go open.Wait()
	}
}

func cmdStatus(args []string) error {
	f := flag.NewFlagSet("status", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "print the raw data")
	if _, err := parse(f, args); err != nil {
		return err
	}
	home, err := local.Home()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := local.Status(ctx, home)
	if err != nil {
		return err
	}
	if *asJSON {
		fmt.Println(string(raw))
		return nil
	}
	var s app.Status
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("could not read the answer: %w", err)
	}
	printStatus(s)
	return nil
}

func printStatus(s app.Status) {
	if s.Role == string(config.Satellite) {
		link := "not connected"
		if s.Linked {
			link = "connected"
		}
		fmt.Println("Pad's computer:", link)
		if !s.Linked && s.Network != "" {
			fmt.Println("               ", s.Network)
		}
		return
	}
	names := map[rune]string{
		'-': "empty", 'i': "idle", 'w': "working", 'a': "needs you",
		's': "needs you at the computer", 'd': "finished", 'e': "error",
	}
	fmt.Println("Pad:            ", s.Pad)
	if s.Pad == "connected" && !s.Locked {
		fmt.Println("                 not locked, see LOCKED in the firmware's config.py")
	}
	if s.Blind {
		fmt.Println("                 can't approve, because nothing can show a request.")
		fmt.Println("                 Turn on the card in agentdeck.toml (Windows only) or add a screen to the pad.")
	}
	for i, k := range s.Keys {
		mark := ""
		if i+1 == s.Selected {
			mark = "  (selected)"
		}
		fmt.Printf("Key %d:           %s%s\n", i+1, names[k], mark)
	}
	fmt.Println("Requests held:  ", s.Held)
	fmt.Println("Other computers:", s.Network)
}

func cmdStop(args []string) error {
	f := flag.NewFlagSet("stop", flag.ContinueOnError)
	if _, err := parse(f, args); err != nil {
		return err
	}
	home, err := local.Home()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := local.Stop(ctx, home); err != nil {
		return err
	}
	fmt.Println("agentdeck has stopped. Your agents ask on the screen until it runs again.")
	return nil
}

func settings() (home string, c config.Config, err error) {
	home, err = local.Home()
	if err != nil {
		return "", c, err
	}
	c, err = config.Load(filepath.Join(home, config.FileName))
	return home, c, err
}
