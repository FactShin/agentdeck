package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentdeck/internal/config"
	"agentdeck/internal/engine"
	"agentdeck/internal/sim"
)

// Simulate runs a hub with the simulated pad on a web page and passes the
// page's address to ready.
//
// With realHome empty it plays fake sessions in a folder of its own, where the
// simulated pad may answer their requests. Otherwise it shows the real
// sessions of that folder, and every request goes to the agent's own prompt.
func Simulate(ctx context.Context, realHome string, c config.Config, log *slog.Logger, ready func(url string)) error {
	home, sandbox := realHome, realHome == ""
	page := sim.Page{Labels: labels(c)}
	if sandbox {
		base, err := os.MkdirTemp("", "agentdeck-sim-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(base)
		home = filepath.Join(base, "home")
		page.Script = &script{home: home}
		c.Network.Enabled = false
	}

	v := sim.New(sim.Options{Locked: true})
	h, err := NewHub(HubOptions{Home: home, Config: c, Finder: v.Finder(), Log: log, Sandbox: sandbox})
	if err != nil {
		return err
	}
	h.pageShows = true
	page.View = h.currentView
	page.Shown = func(tag string) { h.call(func(now time.Time) { h.setShown(now, viewCard, tag) }) }

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	url, err := sim.ServePage(ctx, v, page)
	if err != nil {
		return fmt.Errorf("could not open the simulator page: %w", err)
	}
	ready(url)
	return h.Run(ctx)
}

// currentView may be called from any goroutine.
func (h *Hub) currentView() engine.View {
	result := make(chan engine.View, 1)
	h.call(func(time.Time) { result <- h.view })
	select {
	case v := <-result:
		return v
	case <-h.done:
		return engine.View{}
	}
}

// labels describe the command keys in the words of the settings file.
func labels(c config.Config) map[engine.Control]string {
	out := map[engine.Control]string{}
	for i := 1; i <= 6; i++ {
		control := engine.Control(fmt.Sprintf("c%d", i))
		g := c.Controls[control]
		action := g.Tap
		if g.WhileHeld != "" {
			action = g.WhileHeld
		}
		out[control] = label(action)
	}
	return out
}

func label(action string) string {
	switch action {
	case "", "none":
		return "Nothing"
	case "approve":
		return "Approve"
	case "decline":
		return "Decline"
	case "to_screen":
		return "To screen"
	case "new_session":
		return "New session"
	case "focus_window":
		return "Show window"
	case "forget_session":
		return "Forget"
	case "key:Shift+Up":
		return "Effort up"
	case "key:Enter":
		return "Send"
	case "key:F13":
		return "Talk"
	}
	return strings.TrimPrefix(action, "key:")
}
