// Package app joins the parts into a running companion.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"time"

	"agentdeck/internal/config"
	"agentdeck/internal/desktop"
	"agentdeck/internal/engine"
	"agentdeck/internal/local"
	"agentdeck/internal/pad"
	"agentdeck/internal/tailnet"
	"agentdeck/internal/wire"
)

const (
	tickEvery = 50 * time.Millisecond
	saveEvery = 5 * time.Second

	// respondWithin has to be well below the silence after which a satellite
	// counts the connection as lost.
	respondWithin = 2 * time.Second
)

// Card is the pop-up window that shows what Approve would allow.
type Card interface {
	Set(desktop.CardContent)
	// Check calls TooLong if the content would not fit.
	Check(desktop.CardContent)
	Close()
}

// HubOptions configure a Hub.
type HubOptions struct {
	Home   string
	Config config.Config
	Finder pad.Finder
	Log    *slog.Logger

	// Sandbox is set by the simulator, whose home folder no real hook uses.
	// Only there may a simulated pad answer requests.
	Sandbox bool

	// NewCard opens the pop-up card. Nil means there is none.
	NewCard func(desktop.CardEvents) (Card, error)
	// Focuser raises windows. Nil means that is not available.
	Focuser Focuser
	// OpenTerminal starts a new session. Nil means that is not available.
	OpenTerminal func(argv []string, cwd string) error
}

// Focuser is the part of desktop.Focuser the hub uses.
type Focuser interface {
	Chord() string
	Request(engine.SessionInfo) error
}

// The places that can show a request.
const (
	viewCard   = "card"
	viewScreen = "screen"
)

// Hub runs on the computer with the pad. One goroutine, loop, owns the engine
// and everything below the calls channel. All others hand it functions.
type Hub struct {
	o     HubOptions
	log   *slog.Logger
	pad   *pad.Pad
	calls chan func(now time.Time)
	done  chan struct{} // closed when loop has ended

	engine *engine.Engine
	card   Card
	// pageShows means the simulator's page takes the place of the card.
	pageShows bool
	padState  engine.PadStatus
	answers   map[engine.RequestRef]func(wire.Decision)
	shown     map[string]string // what each view is showing, by request tag
	view      engine.View
	drawn     bool
	network   string // why other computers can't connect, if they can't
	sessions  sessionFiles
	stop      context.CancelFunc // set by Run, before anything can call it
}

// NewHub prepares a hub. Run starts it.
func NewHub(o HubOptions) (*Hub, error) {
	h := &Hub{
		o:       o,
		log:     o.Log,
		calls:   make(chan func(time.Time), 64),
		done:    make(chan struct{}),
		answers: map[engine.RequestRef]func(wire.Decision){},
		shown:   map[string]string{},
	}
	opts := o.Config.Engine()
	opts.SandboxOnly = o.Sandbox
	opts.InFront = desktop.InFront
	opts.Alive = desktop.Alive
	e, err := engine.New(opts)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	h.engine = e
	c := o.Config.Colors
	h.pad, err = pad.New(pad.Options{
		Finder: o.Finder,
		Colors: pad.Colors{
			Idle: c.Idle.Hex(), Working: c.Working.Hex(), Waiting: c.Waiting.Hex(),
			Done: c.Done.Hex(), Error: c.Error.Hex(),
		},
		OnEvent: h.padEvent,
	})
	if err != nil {
		return nil, err
	}
	return h, nil
}

// Run serves until ctx ends or the hook socket fails. Every held request is
// released before it returns.
func (h *Hub) Run(ctx context.Context) error {
	files, err := openSessionFiles(h.o.Home)
	if err != nil {
		return err
	}
	h.sessions = files
	defer h.sessions.close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	h.stop = cancel

	if h.o.NewCard != nil {
		card, err := h.o.NewCard(desktop.CardEvents{
			Shown:   func(tag string) { h.call(func(now time.Time) { h.setShown(now, viewCard, tag) }) },
			Hidden:  func() { h.call(func(now time.Time) { h.setShown(now, viewCard, "") }) },
			TooLong: func(tag string) { h.call(func(now time.Time) { h.tooLongForCard(now, tag) }) },
		})
		if err != nil {
			h.log.Warn("the pop-up card is not available", "reason", err)
		} else {
			h.card = card
		}
	}
	h.engine.Restore(time.Now(), h.sessions.load(h.log))

	padDone := make(chan struct{})
	go func() {
		defer close(padDone)
		h.pad.Run(ctx)
	}()
	if h.o.Config.Network.Enabled {
		go h.serveNetwork(ctx)
	}
	served := make(chan error, 1)
	go func() { served <- local.Serve(ctx, h.o.Home, (*localHandler)(h)) }()

	loopCtx, stopLoop := context.WithCancel(context.Background())
	go h.loop(loopCtx)
	go h.forgetUnpaired(ctx)

	err = <-served
	cancel()
	<-padDone
	stopLoop()
	<-h.done
	if h.card != nil {
		h.card.Close()
	}
	return err
}

// call hands f to the loop. It is dropped once the loop has ended.
func (h *Hub) call(f func(now time.Time)) {
	select {
	case h.calls <- f:
	case <-h.done:
	}
}

func (h *Hub) loop(ctx context.Context) {
	defer close(h.done)
	tick := time.NewTicker(tickEvery)
	defer tick.Stop()
	nextSave := time.Now().Add(saveEvery)
	for {
		select {
		case f := <-h.calls:
			f(time.Now())
		case <-tick.C:
			// The time in the channel is old if this loop was held up.
			now := time.Now()
			h.carryOut(h.engine.Tick(now))
			if now.After(nextSave) {
				h.sessions.save(h.engine.Save(), h.log)
				nextSave = now.Add(saveEvery)
			}
		case <-ctx.Done():
			h.carryOut(h.engine.Close(time.Now()))
			h.sessions.save(h.engine.Save(), h.log)
			return
		}
		h.draw(time.Now())
	}
}

// checkRoom hands a new request over at once if no view can show it in full.
func (h *Hub) checkRoom(now time.Time, tag string) {
	s := h.engine.Held(tag)
	switch {
	case s == nil, h.pageShows, h.padState.HasScreen && pad.FitsScreen(*s, now):
	case h.card != nil:
		h.card.Check(cardContent(engine.View{Showing: s})) // may call tooLongForCard
	default:
		h.carryOut(h.engine.CannotShow(now, tag))
	}
}

func (h *Hub) tooLongForCard(now time.Time, tag string) {
	s := h.engine.Held(tag)
	if s != nil && !(h.padState.HasScreen && pad.FitsScreen(*s, now)) {
		h.carryOut(h.engine.CannotShow(now, tag))
	}
}

// responds reports whether the loop still works. Other computers rely on it,
// because they can't see this one freeze.
func (h *Hub) responds() bool {
	timeout := time.NewTimer(respondWithin)
	defer timeout.Stop()
	alive := make(chan struct{})
	select {
	case h.calls <- func(time.Time) { close(alive) }:
	case <-h.done:
		return false
	case <-timeout.C:
		return false
	}
	select {
	case <-alive:
		return true
	case <-h.done:
	case <-timeout.C:
	}
	return false
}

// forgetUnpaired takes the sessions of computers off the pad that are no
// longer paired. Unpairing is another command, so nothing tells the hub.
func (h *Hub) forgetUnpaired(ctx context.Context) {
	store := tailnet.NewStore(h.o.Home, local.WritePrivate)
	tick := time.NewTicker(saveEvery)
	defer tick.Stop()
	for {
		found := make(chan map[string]bool, 1)
		h.call(func(time.Time) {
			names := map[string]bool{}
			for _, s := range h.engine.Save() {
				if s.Ref.Machine != "" {
					names[s.Ref.Machine] = true
				}
			}
			found <- names
		})
		select {
		case names := <-found:
			h.forgetAllBut(names, store)
		case <-h.done:
			return
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
	}
}

// forgetAllBut looks up the names. It changes nothing if the list of paired
// computers can't be read right now.
func (h *Hub) forgetAllBut(names map[string]bool, store *tailnet.Store) {
	if len(names) == 0 {
		return
	}
	peers, err := store.Peers()
	if err != nil {
		return
	}
	for _, p := range peers {
		delete(names, p.Name)
	}
	for name := range names {
		h.call(func(now time.Time) { h.carryOut(h.engine.Forget(now, name)) })
	}
}

// draw sends the current view to the pad and the card if it changed.
func (h *Hub) draw(now time.Time) {
	v := h.engine.View(now)
	if h.drawn && reflect.DeepEqual(v, h.view) {
		return
	}
	h.view, h.drawn = v, true
	h.pad.SetView(v)
	if h.card != nil {
		h.card.Set(cardContent(v))
	}
	// A quick change away from a request and back is no change for the card and
	// the screen, so they do not report it again.
	h.tellShown(now)
	h.sessions.logChanges(now, h.engine.Save(), h.log)
}

func cardContent(v engine.View) desktop.CardContent {
	s := v.Showing
	if s == nil || s.Tag == "" {
		return desktop.CardContent{}
	}
	return desktop.CardContent{
		Tag:           s.Tag,
		Tool:          string(s.Session.Ref.Tool),
		Computer:      s.Session.Ref.Machine,
		Folder:        s.Session.Folder,
		ToolName:      s.Request.ToolName,
		Summary:       s.Request.Summary,
		Detail:        s.Request.Detail,
		Deadline:      s.Deadline,
		Queued:        s.Queued,
		OthersWaiting: v.Waiting,
	}
}

// setShown records what a view is showing, by tag.
func (h *Hub) setShown(now time.Time, view, tag string) {
	h.shown[view] = tag
	h.tellShown(now)
}

// tellShown tells the engine whether any view shows the request that Approve
// would answer. A view may still have an older one.
func (h *Hub) tellShown(now time.Time) {
	if s := h.engine.View(now).Showing; s != nil && s.Tag != "" {
		for _, tag := range h.shown {
			if tag == s.Tag {
				h.engine.Shown(now, tag)
				return
			}
		}
	}
	h.engine.Hidden(now)
}

func (h *Hub) padEvent(ev pad.Event) {
	h.call(func(now time.Time) {
		switch ev := ev.(type) {
		case pad.Connected:
			h.log.Info("pad connected", "firmware", ev.Firmware, "simulated", ev.Simulated)
			if !ev.Locked && !ev.Simulated {
				h.log.Warn("the pad is not locked: any program on this computer could change its code. See LOCKED in the firmware's config.py")
			}
			h.setPad(now, engine.PadStatus{Connected: true, Simulated: ev.Simulated, HasScreen: ev.HasScreen})
		case pad.Disconnected:
			h.log.Info("pad disconnected")
			h.setShown(now, viewScreen, "")
			h.setPad(now, engine.PadStatus{})
		case pad.Input:
			in := ev.Input
			in.Age += now.Sub(ev.At)
			h.carryOut(h.engine.Input(now, in))
		case pad.InputLost:
			h.log.Info("some input from the pad was lost")
			h.setPad(now, h.padState) // forgets controls that seem to be down
			h.tellShown(now)
		case pad.Shown:
			h.setShown(now, viewScreen, ev.Tag)
		}
	})
}

func (h *Hub) setPad(now time.Time, s engine.PadStatus) {
	s.NoView = h.card == nil && !h.pageShows && !s.HasScreen
	h.padState = s
	if h.blind() {
		h.log.Warn("the pad can't approve anything, because nothing can show a request. Turn on the card in agentdeck.toml (Windows only) or add a screen to the pad")
	}
	h.carryOut(h.engine.Pad(now, s))
}

// blind reports whether requests are refused only because nobody could read
// them.
func (h *Hub) blind() bool {
	return h.padState.Connected && h.padState.NoView && h.o.Config.Approvals.RequireView
}

// carryOut runs on the loop, so anything slow goes to its own goroutine.
func (h *Hub) carryOut(effects []engine.Effect) {
	for _, e := range effects {
		switch e := e.(type) {
		case engine.Answer:
			if answer, ok := h.answers[e.Request]; ok {
				delete(h.answers, e.Request)
				answer(e.Decision)
			}
		case engine.SendKeys:
			h.sendKeys(e.Chord, e.Hold, string(e.Control))
		case engine.ReleaseKeys:
			h.pad.ReleaseKeys(string(e.Control))
		case engine.Nope:
			h.pad.Nope(e.Key)
		case engine.Focus:
			go h.focus(e.Session)
		case engine.NewSession:
			go h.newSession(e.Session)
		}
	}
}

func (h *Hub) sendKeys(name string, hold bool, control string) {
	chord, err := config.ParseChord(name)
	if err != nil {
		h.log.Error("cannot send a key", "key", name, "reason", err)
		h.pad.Nope(0)
		return
	}
	h.pad.SendKeys(chord.Codes(), hold, control)
}

// focus has the pad type the hotkey, because Windows only lets a program raise
// a window in response to a key press. Without a hotkey, Request has already
// done what it can.
func (h *Hub) focus(s engine.SessionInfo) {
	if s.Ref.Machine != "" || h.o.Focuser == nil {
		h.pad.Nope(0)
		return
	}
	if err := h.o.Focuser.Request(s); err != nil {
		h.log.Info("could not find the window", "folder", s.Folder, "reason", err)
		h.pad.Nope(0)
		return
	}
	if chord := h.o.Focuser.Chord(); chord != "" {
		h.sendKeys(chord, false, "")
	}
}

func (h *Hub) newSession(s engine.SessionInfo) {
	if s.Ref.Machine != "" || s.Cwd == "" || h.o.OpenTerminal == nil {
		h.pad.Nope(0)
		return
	}
	argv := h.o.Config.NewSession.Claude
	if s.Ref.Tool == wire.Codex {
		argv = h.o.Config.NewSession.Codex
	}
	if err := h.o.OpenTerminal(argv, s.Cwd); err != nil {
		h.log.Warn("could not open a new session", "folder", s.Folder, "reason", err)
		h.pad.Nope(0)
	}
}

// ask registers a request and returns the function to call when its connection
// closes without an answer.
func (h *Hub) ask(peer engine.Peer, ev wire.Event, answer func(wire.Decision)) func() {
	ref := engine.RequestRef{Machine: peer.Name, ID: ev.Request.ID}
	mine := new(bool) // false if another connection already uses this id
	h.call(func(now time.Time) {
		if _, taken := h.answers[ref]; taken {
			answer(wire.NoDecision)
			return
		}
		*mine = true
		h.answers[ref] = answer
		h.carryOut(h.engine.Event(now, peer, ev))
		h.checkRoom(now, h.engine.HeldTag(ref))
	})
	return func() {
		h.call(func(now time.Time) {
			if _, open := h.answers[ref]; !*mine || !open {
				return
			}
			delete(h.answers, ref)
			h.carryOut(h.engine.Gone(now, ref))
		})
	}
}

func (h *Hub) event(peer engine.Peer, ev wire.Event) {
	h.call(func(now time.Time) { h.carryOut(h.engine.Event(now, peer, ev)) })
}

var thisComputer = engine.Peer{MayApprove: true}

// localHandler serves hooks on this computer.
type localHandler Hub

func (l *localHandler) Event(ev wire.Event) { (*Hub)(l).event(thisComputer, ev) }

func (l *localHandler) Ask(ev wire.Event, answer func(wire.Decision)) func() {
	return (*Hub)(l).ask(thisComputer, ev, answer)
}

func (l *localHandler) Stop() { (*Hub)(l).stop() }

func (l *localHandler) Status() any { return (*Hub)(l).status() }

// remoteHandler serves paired computers.
type remoteHandler Hub

func (r *remoteHandler) Event(peer engine.Peer, ev wire.Event) { (*Hub)(r).event(peer, ev) }

func (r *remoteHandler) Ask(peer engine.Peer, ev wire.Event, answer func(wire.Decision)) func() {
	return (*Hub)(r).ask(peer, ev, answer)
}

func (r *remoteHandler) PeerLost(name string) {
	h := (*Hub)(r)
	h.call(func(now time.Time) {
		h.log.Info("lost the connection to a computer", "computer", name)
		h.carryOut(h.engine.PeerLost(now, name))
	})
}

func (r *remoteHandler) Alive() bool { return (*Hub)(r).responds() }

func (h *Hub) serveNetwork(ctx context.Context) {
	err := h.listen(ctx)
	if ctx.Err() != nil {
		return
	}
	h.log.Error("other computers cannot connect", "reason", err)
	h.call(func(time.Time) { h.network = err.Error() })
}

func (h *Hub) listen(ctx context.Context) error {
	id, err := tailnet.LoadIdentity(h.o.Home, local.WritePrivate)
	if err != nil {
		return err
	}
	return tailnet.ServeHub(ctx, tailnet.HubOptions{
		Port:     h.o.Config.Network.Port,
		Identity: id,
		Store:    tailnet.NewStore(h.o.Home, local.WritePrivate),
		Handler:  (*remoteHandler)(h),
		Log:      h.log,
		Problem:  func(what string) { h.call(func(time.Time) { h.network = what }) },
	})
}

// Status is what "agentdeck status" shows. It holds no private text.
type Status struct {
	Role     string `json:"role"`
	Pad      string `json:"pad"`
	Locked   bool   `json:"locked"`
	Card     bool   `json:"card"`
	Keys     string `json:"keys"` // one letter per key, as in pad messages
	Selected int    `json:"selected"`
	Waiting  int    `json:"waiting"`
	Held     int    `json:"held"`
	Network  string `json:"network"`
	Linked   bool   `json:"linked"` // satellite only
	// Blind means the pad can't approve, because nothing shows a request.
	Blind bool `json:"blind"`
}

func (h *Hub) status() Status {
	p := h.pad.Status()
	s := Status{Role: string(config.Hub), Pad: p.Problem, Locked: p.Locked}
	if p.Connected {
		s.Pad = "connected"
		if p.Simulated {
			s.Pad = "simulated"
		}
	}
	reply := make(chan struct{})
	h.call(func(time.Time) {
		for _, k := range h.view.Keys {
			s.Keys += string(rune(k.State))
		}
		s.Card, s.Blind = h.card != nil, h.blind()
		s.Selected, s.Waiting, s.Held = h.view.Selected, h.view.Waiting, len(h.answers)
		s.Network = h.network
		if s.Network == "" {
			s.Network = "off"
			if h.o.Config.Network.Enabled {
				s.Network = "on"
			}
		}
		close(reply)
	})
	select {
	case <-reply:
	case <-h.done:
	}
	return s
}
