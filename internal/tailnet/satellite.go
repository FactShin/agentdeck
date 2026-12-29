package tailnet

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"agentdeck/internal/wire"
)

// SatelliteOptions configure a Satellite.
type SatelliteOptions struct {
	Identity Identity
	// Hub returns the paired hub, usually with LoadHub. It is asked again
	// while running, so joining a hub needs no restart.
	Hub func() (HubInfo, error)
	// ForgetAfter leaves out sessions that have been quiet for this long when
	// a new link starts. It is forget_after from the settings.
	ForgetAfter time.Duration
	// Alive reports whether an agent's process still runs. Nil means always.
	Alive func(pid int) bool
	Log   *slog.Logger // nil logs nothing

	// RemoteOK is for tests only, see HubOptions.
	RemoteOK func(netip.Addr) bool

	timing timing
}

// Satellite passes the events of this computer to the hub.
type Satellite struct {
	o SatelliteOptions
	t timing

	mu       sync.Mutex
	sessions sessions
	link     *link // nil while there is no hub
	open     map[string]*heldRequest
	problem  string
}

// heldRequest is a request the hub has not answered yet.
type heldRequest struct {
	id          string
	tool        wire.Tool
	session     string
	fingerprint string
	answer      func(wire.Decision)
}

// NewSatellite returns a satellite that is not connected. Run connects it.
func NewSatellite(o SatelliteOptions) (*Satellite, error) {
	if o.Identity.key == nil || o.Hub == nil || o.ForgetAfter <= 0 {
		return nil, errors.New("a satellite needs an identity, a hub and a time after which it forgets sessions")
	}
	if o.RemoteOK == nil {
		o.RemoteOK = IsTailnet
	}
	o.Log = orDiscard(o.Log)
	return &Satellite{o: o, t: o.timing.orDefault(), open: map[string]*heldRequest{}}, nil
}

// Connected reports whether the hub is there right now.
func (s *Satellite) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.link != nil
}

// Problem says why the hub is not there, or is empty.
func (s *Satellite) Problem() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.problem
}

func (s *Satellite) setProblem(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.problem = text
}

// Event passes on something that needs no answer. It never waits. Without a
// link only the latest state of each session is kept for later.
func (s *Satellite) Event(ev wire.Event) {
	if ev.Kind == wire.KindAsk || ev.Validate() != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions.record(ev, time.Now())
	if s.link != nil {
		s.link.push(frame{T: frameEvent, Event: &ev})
	}
}

// Ask passes on a permission request. answer is called at most once, from any
// goroutine. Without a link it is called with NoDecision before Ask returns.
// The caller uses gone when the hook's connection closes. An answer that is on
// its way at that moment can still arrive.
func (s *Satellite) Ask(ev wire.Event, answer func(wire.Decision)) (gone func()) {
	if ev.Kind != wire.KindAsk || ev.Validate() != nil {
		answer(wire.NoDecision)
		return func() {}
	}
	r := &heldRequest{id: ev.Request.ID, tool: ev.Tool, session: ev.Session, fingerprint: ev.Fingerprint, answer: answer}
	if !s.hold(r, ev) {
		answer(wire.NoDecision)
		return func() {}
	}
	return func() { s.gone(r) }
}

// hold sends a request to the hub. It fails if nobody could answer it.
func (s *Satellite) hold(r *heldRequest, ev wire.Event) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions.record(ev, time.Now())
	if s.link == nil || len(s.open) >= maxOpen || s.open[r.id] != nil {
		return false
	}
	s.open[r.id] = r
	s.link.push(frame{T: frameEvent, Event: &ev})
	return true
}

func (s *Satellite) gone(r *heldRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[r.id] != r {
		return
	}
	delete(s.open, r.id)
	if s.link != nil {
		s.link.push(frame{T: frameGone, ID: r.id})
	}
}

// Run keeps this computer connected to the hub until ctx is done.
func (s *Satellite) Run(ctx context.Context) {
	report := reporter{log: s.o.Log}
	var watch sync.WaitGroup
	defer watch.Wait()
	watch.Go(func() {
		for ctx.Err() == nil {
			s.endDead()
			sleep(ctx, s.t.alive)
		}
	})
	wait := s.t.retryMin
	for ctx.Err() == nil {
		served, err := s.connect(ctx)
		if served {
			wait = s.t.retryMin
			report.solved()
		}
		if ctx.Err() != nil {
			return
		}
		report.problem("No connection to the hub. Requests are answered on this computer", err)
		s.setProblem(err.Error())
		sleep(ctx, spread(wait))
		wait = min(2*wait, s.t.retryMax)
	}
}

// connect serves one connection from start to end. served reports whether the
// hub accepted it, and err says why it is over.
func (s *Satellite) connect(ctx context.Context) (served bool, err error) {
	hub, err := s.o.Hub()
	if err != nil {
		return false, err
	}
	l, err := dial(ctx, hub, s.o.Identity, s.o.RemoteOK, s.t)
	if err != nil {
		return false, err
	}
	defer l.close()
	defer context.AfterFunc(ctx, l.close)()
	if _, err := l.ask(frame{T: frameHello, V: wire.Version}, frameWelcome); err != nil {
		return false, err
	}
	l.stillValid = func() bool {
		now, err := s.o.Hub()
		return err == nil && now == hub || err != nil && !errors.Is(err, ErrNotJoined)
	}
	s.attach(l)
	var pump sync.WaitGroup
	pump.Go(l.pump)
	defer pump.Wait()
	s.o.Log.Info("Connected to the hub")
	for {
		f, err := l.read()
		if err != nil {
			l.close()
			s.detach()
			return true, errLinkLost
		}
		if f.T == frameReply && f.Reply != nil {
			if f.unknown {
				f.Reply.Decision = wire.NoDecision
			}
			s.reply(f.Reply)
		}
	}
}

// endDead reports sessions whose process is gone without a word, for example
// because it was killed. The hub can't see that.
func (s *Satellite) endDead() {
	if s.o.Alive == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ev := range s.sessions.withProcess() {
		if s.o.Alive(ev.PID) {
			continue
		}
		end := wire.Event{V: wire.Version, Tool: ev.Tool, Session: ev.Session, Kind: wire.KindEnd, At: time.Now().UTC()}
		s.sessions.record(end, time.Now())
		if s.link != nil {
			s.link.push(frame{T: frameEvent, Event: &end})
		}
	}
}

// attach starts using a link. The replay is queued in the same step, so later
// events cannot overtake it.
func (s *Satellite) attach(l *link) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.link, s.problem = l, ""
	for _, ev := range s.sessions.replay(time.Now(), s.o.ForgetAfter) {
		l.push(frame{T: frameEvent, Event: &ev})
	}
}

// detach stops using the link and answers every request that was held over it.
func (s *Satellite) detach() {
	s.mu.Lock()
	s.link = nil
	open := s.open
	s.open = map[string]*heldRequest{}
	s.mu.Unlock()
	for _, r := range open {
		r.answer(wire.NoDecision)
	}
}

// reply passes a decision to the one request it names. A reply to a request
// that is not open on this link is ignored.
func (s *Satellite) reply(got *wire.Reply) {
	s.mu.Lock()
	r := s.open[got.RequestID]
	if r == nil {
		s.mu.Unlock()
		return
	}
	delete(s.open, r.id)
	d := got.AnswerFor(r.id)
	if d != wire.NoDecision {
		s.sessions.answered(r)
	}
	s.mu.Unlock()
	r.answer(d)
}
