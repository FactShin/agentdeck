package engine

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

// TestRandomSequences drives the engine with random input and compares it
// after every step with a model that knows only what went in and came out.
func TestRandomSequences(t *testing.T) {
	const (
		sequences = 4000
		steps     = 70
	)
	var total counts
	for seed := range uint64(sequences) {
		m := newModel(t, seed)
		m.run(steps)
		if m.problem != "" {
			again := newModel(t, seed)
			again.tracing = true
			again.run(steps)
			t.Fatalf("seed %d: %s\nsteps:\n%s", seed, m.problem, strings.Join(again.trace, "\n"))
		}
		total.add(m.counts)
	}
	// Without these the checks above could pass by never being reached.
	t.Logf("%+v", total)
	if total.asks < 10*sequences || total.held < 2*sequences || total.allows < sequences/2 ||
		total.denies < sequences/10 || total.refused < sequences || total.bumps < sequences/10 ||
		total.byHolding < sequences/10 || total.revoked < sequences/100 || total.letGo < sequences/100 {
		t.Errorf("the sequences reach too little: %+v", total)
	}
}

type counts struct{ asks, held, allows, denies, byHolding, refused, revoked, bumps, letGo int }

func (c *counts) add(o counts) {
	c.asks += o.asks
	c.held += o.held
	c.allows += o.allows
	c.denies += o.denies
	c.byHolding += o.byHolding
	c.revoked += o.revoked
	c.refused += o.refused
	c.bumps += o.bumps
	c.letGo += o.letGo
}

type modelAsk struct {
	ref      RequestRef
	session  SessionRef
	agent    string
	tag      string
	deadline time.Time
}

type modelPress struct {
	at     time.Time
	tag    string
	target SessionRef
	change int
}

type model struct {
	counts
	rng *rand.Rand
	e   *Engine
	o   Options
	now time.Time

	peers   []Peer
	pad     PadStatus
	inFront bool
	ticked  time.Time
	open    []*modelAsk // in the order they were asked
	tags    map[string]bool
	nextID  int
	presses map[Control]modelPress
	space   bool // held down by c5

	// What is on show, and since when.
	selected SessionRef
	showing  *modelAsk
	since    time.Time
	viewed   time.Time
	change   int // counts changes of the two fields above

	saved   []Saved // after the last step
	view    View
	problem string
	tracing bool
	trace   []string
}

func newModel(t *testing.T, seed uint64) *model {
	m := &model{
		rng: rand.New(rand.NewPCG(seed, 7)), now: start, peers: []Peer{hub, hub, laptop, guest},
		tags: map[string]bool{}, presses: map[Control]modelPress{},
	}
	o := defaults()
	o.RequireView = m.chance(50)
	o.GuardKeys = m.chance(80)
	o.SandboxOnly = m.chance(20)
	o.InFront = func(SessionInfo, []SessionInfo) bool { return m.inFront }
	o.Alive = func(pid int) bool { return pid != 105 || m.now.Before(start.Add(20*time.Second)) }
	o.Controls["a1"] = Gesture{Double: "approve", Hold: "forget_session"}
	o.Controls["a2"] = Gesture{Hold: "approve"}
	o.Controls["kp"] = Gesture{Hold: "approve"}
	o.Controls["jd"] = Gesture{Hold: "decline"}
	if m.chance(50) {
		o.Controls["c5"] = Gesture{WhileHeld: "key:Space"}
	}
	if m.chance(50) {
		o.Controls["c2"] = Gesture{Tap: "approve", Hold: "to_screen"}
	}
	e, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	m.e, m.o = e, o
	m.saved, m.view = e.Save(), e.View(m.now)
	return m
}

func (m *model) chance(percent int) bool { return m.rng.IntN(100) < percent }

func pick[T any](m *model, from []T) T { return from[m.rng.IntN(len(from))] }

func (m *model) fail(format string, args ...any) {
	if m.problem == "" {
		m.problem = fmt.Sprintf(format, args...)
	}
}

func (m *model) note(format string, args ...any) {
	if m.tracing {
		m.trace = append(m.trace, fmt.Sprintf("%8s  ", m.now.Sub(start))+fmt.Sprintf(format, args...))
	}
}

func (m *model) run(steps int) {
	m.setPad(PadStatus{Connected: true, HasScreen: m.chance(30)})
	for range steps {
		if m.problem != "" {
			return
		}
		m.step()
	}
	m.note("close")
	out := m.e.Close(m.now)
	m.check(out, nil)
	if len(m.open) != 0 {
		m.fail("%d requests are still open after Close", len(m.open))
	}
}

func (m *model) step() {
	pause := []time.Duration{0, 0, 0, 5, 50, 200, 450, 700, 3000, 6000}
	m.now = m.now.Add(pick(m, pause) * time.Millisecond)
	if m.chance(1) {
		m.now = m.now.Add(4 * time.Hour)
	}
	if m.chance(40) {
		m.tick()
	}
	switch n := m.rng.IntN(100); {
	case n < 25:
		m.ask()
	case n < 45:
		m.otherEvent()
	case n < 57:
		m.tapKey(Control(fmt.Sprintf("a%d", 1+m.rng.IntN(Keys))))
	case n < 72:
		m.carefulPress()
	case n < 86:
		m.carelessInput()
	case n < 89:
		m.gone()
	case n < 91:
		peer := pick(m, m.peers)
		m.note("link to %q lost", peer.Name)
		m.check(m.e.PeerLost(m.now, peer.Name), nil)
		for _, a := range m.open {
			if a.ref.Machine == peer.Name {
				m.fail("a request of a lost computer is still open")
			}
		}
	case n < 94:
		m.setPad(PadStatus{Connected: m.chance(80), Simulated: m.chance(15), HasScreen: m.chance(30), NoView: m.chance(20)})
	case n < 97:
		m.shown()
	case n < 98:
		m.note("hidden")
		m.e.Hidden(m.now)
		m.viewed = time.Time{}
		m.check(nil, nil)
	case n < 99:
		m.inFront = !m.inFront
		m.note("in front: %v", m.inFront)
	default:
		peer := &m.peers[2]
		peer.MayApprove = !peer.MayApprove
		m.note("%q may approve: %v", peer.Name, peer.MayApprove)
	}
}

func (m *model) canHold() bool {
	return m.pad.Connected && (!m.pad.Simulated || m.o.SandboxOnly) && !(m.o.RequireView && m.pad.NoView)
}

func (m *model) setPad(p PadStatus) {
	m.note("pad %+v", p)
	if m.pad.HasScreen || p.HasScreen {
		m.viewed = time.Time{}
	}
	m.pad = p
	clear(m.presses)
	m.space = false
	m.check(m.e.Pad(m.now, p), nil)
	if !m.canHold() && len(m.open) > 0 {
		m.fail("requests are held without a pad that can answer")
	}
}

func (m *model) event(kind wire.Kind) (Peer, wire.Event) {
	n := m.rng.IntN(10)
	peer := m.peers[n%len(m.peers)]
	ev := event(n, kind)
	ev.PID = 100 + n%6
	if n%3 == 0 {
		ev.Tool = wire.Codex
	}
	if m.chance(25) {
		ev.Agent = "sub1"
	}
	if m.chance(50) {
		ev.At = m.now.Add(-time.Duration(m.rng.IntN(500)) * time.Millisecond)
	}
	ev.Fingerprint = pick(m, []string{"", "fp1", "fp2", "fp3", "fp4"})
	return peer, ev
}

func (m *model) otherEvent() {
	peer, ev := m.event(pick(m, []wire.Kind{
		wire.KindStart, wire.KindPrompt, wire.KindWorking, wire.KindWorking, wire.KindResolved,
		wire.KindResolved, wire.KindScreenWait, wire.KindDone, wire.KindDone, wire.KindError,
		wire.KindModelFailed, wire.KindModelOK, wire.KindInterrupted, wire.KindEnd,
	}))
	m.note("%s from %q for %s/%s agent %q %s", ev.Kind, peer.Name, ev.Tool, ev.Session, ev.Agent, ev.Fingerprint)
	m.check(m.e.Event(m.now, peer, ev), nil)
	m.checkPermission(peer)

	ref := SessionRef{peer.Name, ev.Tool, ev.Session}
	for _, a := range m.open {
		if a.session != ref {
			continue
		}
		switch ev.Kind {
		case wire.KindEnd, wire.KindError, wire.KindInterrupted:
			m.fail("%v is still open after %s", a.ref, ev.Kind)
		case wire.KindDone, wire.KindPrompt:
			// Subagents may go on by themselves.
			if a.agent == "" {
				m.fail("%v is still open after %s", a.ref, ev.Kind)
			}
		}
	}
}

func (m *model) ask() {
	peer, ev := m.event(wire.KindAsk)
	m.nextID++
	id := m.nextID
	if m.chance(8) {
		id = 1 + m.rng.IntN(id)
	}
	ev.Request.ID = requestID(id)
	ev.Request.Answerable = m.chance(90)
	ev.Request.WaitMS = pick(m, []int64{-1, 0, 1500, 6000, 40_000, longWait, longWait, longWait, longWait})
	hold := m.o.HoldClaude
	if ev.Tool == wire.Codex {
		hold = m.o.HoldCodex
	} else if ev.Agent != "" {
		hold = m.o.HoldClaudeSubagent
	}
	hold = min(hold, time.Duration(ev.Request.WaitMS)*time.Millisecond-2*time.Second)
	a := &modelAsk{
		ref:      RequestRef{peer.Name, ev.Request.ID},
		session:  SessionRef{peer.Name, ev.Tool, ev.Session},
		agent:    ev.Agent,
		deadline: m.now.Add(hold),
	}
	m.asks++
	m.note("ask %v for %v agent %q answerable %v wait %d", a.ref, a.session, ev.Agent, ev.Request.Answerable, ev.Request.WaitMS)

	duplicate := slices.ContainsFunc(m.open, func(o *modelAsk) bool { return o.ref == a.ref })
	out := m.e.Event(m.now, peer, ev)
	if len(out) > 1 {
		// Other requests may only be released if the permission is gone.
		m.revoked++
		if peer.MayApprove {
			m.fail("one request gave %+v", out)
		}
	}
	switch {
	case duplicate:
		// Neither the old nor the new connection may get a decision.
		if len(out) == 0 || out[0] != (Answer{Request: a.ref}) {
			m.fail("a duplicate id gave %+v", out)
		}
		m.check(out, nil)
	case len(out) == 0:
		m.held++
		if !m.canHold() || !peer.MayApprove || !ev.Request.Answerable || hold <= 0 {
			m.fail("a request was held that can't be answered")
		}
		m.open = append(m.open, a)
		m.check(nil, nil)
	default:
		m.refused++
		if out[0] != (Answer{Request: a.ref}) {
			m.fail("a refused request gave %+v", out)
		}
		m.check(out[1:], nil)
	}
	m.checkPermission(peer)
}

// checkPermission runs after every event of a computer.
func (m *model) checkPermission(peer Peer) {
	for _, a := range m.open {
		if a.ref.Machine == peer.Name && !peer.MayApprove {
			m.fail("%v is held for a computer that may not approve", a.ref)
		}
	}
}

func (m *model) gone() {
	if len(m.open) == 0 {
		return
	}
	a := pick(m, m.open)
	m.note("gone %v", a.ref)
	m.close(a)
	if out := m.e.Gone(m.now, a.ref); len(out) != 0 {
		m.fail("Gone gave %+v", out)
	}
	m.check(nil, nil)
}

// stalled reports whether the ticks stopped for so long that nobody knows how
// long a control was down.
func (m *model) stalled() bool { return m.now.Sub(m.ticked) > 250*time.Millisecond }

func (m *model) tick() {
	m.note("tick")
	holds := map[Control]modelPress{}
	for c, p := range m.presses {
		if m.now.Sub(p.at) >= m.o.HoldAfter {
			delete(m.presses, c)
			if !m.stalled() {
				holds[c] = p
			}
		}
	}
	m.ticked = m.now
	answered := func(d wire.Decision) *modelAsk {
		for c, p := range holds {
			if a := m.answers(m.o.Controls[c].Hold, p, d); a != nil {
				return a
			}
		}
		return nil
	}

	decided := false
	m.check(m.e.Tick(m.now), func(d wire.Decision, a *modelAsk) bool {
		decided = true
		m.byHolding++
		return answered(d) == a
	})
	for _, d := range []wire.Decision{wire.Allow, wire.Deny} {
		if a := answered(d); !decided && a != nil && slices.Contains(m.open, a) {
			m.fail("a proper hold for %s did nothing", d)
		}
	}
	if m.space && m.guarded() {
		m.fail("Space stays down while a session waits")
	}
	for _, a := range m.open {
		if !m.now.Before(a.deadline) {
			m.fail("%v is held past its time", a.ref)
		}
	}
}

func (m *model) shown() {
	tag := pick(m, []string{m.tag(), "tag1", ""})
	m.note("shown %q", tag)
	m.e.Shown(m.now, tag)
	if m.showing != nil && tag == m.showing.tag && m.viewed.IsZero() {
		m.viewed = m.now
	}
	m.check(nil, nil)
}

func (m *model) tag() string {
	if m.showing == nil {
		return ""
	}
	return m.showing.tag
}

func (m *model) tapKey(c Control) {
	m.input(Input{Control: c, Kind: Down, Tag: m.tag()})
	m.now = m.now.Add(80 * time.Millisecond)
	m.input(Input{Control: c, Kind: Up, Tag: m.tag()})
}

// holdKey keeps a control down while the program ticks as it should.
func (m *model) holdKey(c Control) {
	m.tick()
	m.input(Input{Control: c, Kind: Down, Tag: m.tag()})
	for range 11 + m.rng.IntN(3) { // 550 to 650 ms
		m.now = m.now.Add(50 * time.Millisecond)
		m.tick()
	}
	m.input(Input{Control: c, Kind: Up, Tag: m.tag()})
}

// carefulPress does what a user would do to answer a request.
func (m *model) carefulPress() {
	if len(m.open) == 0 {
		return
	}
	if m.showing == nil {
		for _, s := range m.saved {
			if s.Ref == m.open[0].session {
				m.tapKey(controls[s.Key-1])
			}
		}
	}
	if m.showing == nil {
		return
	}
	m.e.Shown(m.now, m.tag())
	if m.viewed.IsZero() {
		m.viewed = m.now
	}
	m.now = m.now.Add(time.Duration(350+m.rng.IntN(150)) * time.Millisecond)
	c := pick(m, []Control{"c2", "c2", "c2", "c3", "kp", "jd", "a1", "a2"})
	switch m.o.Controls[c].Hold {
	case "approve", "decline":
		m.holdKey(c)
		return
	}
	m.tapKey(c)
	if c == "a1" {
		m.tapKey(c)
	}
}

func (m *model) carelessInput() {
	in := Input{Control: pick(m, controls), Tag: pick(m, []string{m.tag(), m.tag(), "", "tag1", "tag2"})}
	in.Kind = pick(m, []InputKind{Down, Down, Up})
	if turns(in.Control) {
		in.Kind, in.Steps = Turn, m.rng.IntN(4)
	}
	in.Age = time.Duration(pick(m, []int{0, 3, 40, 499, 500, 501, 2000, -1})) * time.Millisecond
	m.input(in)
}

func (m *model) input(in Input) {
	m.note("input %+v", in)
	if !m.pad.Connected {
		if out := m.e.Input(m.now, in); len(out) != 0 {
			m.fail("input without a pad gave %+v", out)
		}
		m.check(nil, nil)
		return
	}

	// Work out which action the press stands for.
	g := m.o.Controls[in.Control]
	fresh := in.Age >= 0 && in.Age <= 500*time.Millisecond
	press := modelPress{at: m.now.Add(-in.Age), tag: in.Tag, target: m.selected, change: m.change}
	if key := agentKey(in.Control); key != 0 {
		press.target = m.onKey(key)
	}
	action := ""
	switch {
	case in.Kind == Down && g.Hold == "" && g.WhileHeld == "" && fresh:
		action = g.Tap
	case in.Kind == Down:
		delete(m.presses, in.Control)
		if fresh && g.Hold != "" {
			m.presses[in.Control] = press
		}
	case in.Kind == Up:
		var began bool
		press, began = m.presses[in.Control]
		delete(m.presses, in.Control)
		switch {
		case !began || !fresh:
		case m.now.Add(-in.Age).Sub(press.at) >= m.o.HoldAfter:
			if !m.stalled() {
				action = g.Hold
			}
		case agentKey(in.Control) != 0:
			action = g.Double // or nothing, for a single press
		default:
			action = g.Tap
		}
	}

	if in.Control == "c5" && in.Kind == Up {
		m.space = false
	}
	out := m.e.Input(m.now, in)
	for _, effect := range out {
		if keys, ok := effect.(SendKeys); ok && keys.Chord == "Enter" {
			m.checkGuard()
		}
	}
	decided := false
	m.check(out, func(d wire.Decision, a *modelAsk) bool {
		decided = true
		return m.answers(action, press, d) == a
	})
	if agentKey(in.Control) != 0 || decided {
		return
	}
	for _, d := range []wire.Decision{wire.Allow, wire.Deny} {
		if a := m.answers(action, press, d); a != nil && slices.Contains(m.open, a) {
			m.fail("a proper press for %s did nothing", d)
		}
	}
}

// answers returns the request that a press may answer with d, or nil.
func (m *model) answers(action string, p modelPress, d wire.Decision) *modelAsk {
	want := map[string]wire.Decision{"approve": wire.Allow, "decline": wire.Deny}[action]
	a := m.showing
	since := m.since
	if m.o.RequireView {
		since = m.viewed
	}
	switch {
	case a == nil, want != d, !m.canHold(),
		p.tag != a.tag, p.change != m.change, p.target != m.selected,
		since.IsZero(), p.at.Sub(since) < 400*time.Millisecond,
		!m.now.Before(a.deadline):
		return nil
	}
	return a
}

func (m *model) checkGuard() {
	if m.guarded() {
		m.fail("a key was typed while a session waits")
	}
}

func (m *model) guarded() bool {
	waiting, selectedWaits := false, false
	for _, s := range m.saved {
		if s.Ref.Machine == "" && (s.State == StateAsking || s.State == StateScreen) {
			waiting = true
			selectedWaits = selectedWaits || s.Ref == m.selected
		}
	}
	return m.o.GuardKeys && waiting && !(selectedWaits && m.inFront)
}

func (m *model) onKey(key int) SessionRef {
	for _, s := range m.saved {
		if s.Key == key {
			return s.Ref
		}
	}
	return SessionRef{}
}

func (m *model) oldest(s SessionRef) *modelAsk {
	for _, a := range m.open {
		if a.session == s {
			return a
		}
	}
	return nil
}

func (m *model) close(a *modelAsk) {
	m.open = slices.DeleteFunc(m.open, func(o *modelAsk) bool { return o == a })
}

// check compares the effects and the new view with the model. mayDecide says
// whether a decision is right. Nil means that nothing may be decided now.
func (m *model) check(out []Effect, mayDecide func(wire.Decision, *modelAsk) bool) {
	decisions := 0
	for _, effect := range out {
		switch keys := effect.(type) {
		case SendKeys:
			if keys.Hold && keys.Chord == "Space" {
				m.checkGuard()
				m.space = true
			}
		case ReleaseKeys:
			if !m.space {
				m.fail("released a key that was not down")
			}
			m.space = false
			m.letGo++
		}
		answer, ok := effect.(Answer)
		if !ok {
			continue
		}
		i := slices.IndexFunc(m.open, func(a *modelAsk) bool { return a.ref == answer.Request })
		if i < 0 {
			m.fail("an answer for %v, which is not open", answer.Request)
			return
		}
		a := m.open[i]
		if answer.Decision != wire.NoDecision {
			decisions++
			if mayDecide == nil || !mayDecide(answer.Decision, a) {
				m.fail("%q for %v without a proper press", answer.Decision, a.ref)
			}
			if m.oldest(a.session) != a {
				m.fail("%v is not the oldest request", a.ref)
			}
			if answer.Decision == wire.Allow {
				m.allows++
			} else {
				m.denies++
			}
		}
		m.close(a)
	}
	if decisions > 1 {
		m.fail("%d decisions at once", decisions)
	}

	before, view, saved := m.saved, m.e.View(m.now), m.e.Save()
	m.checkKeys(before, saved, view)
	m.saved, m.view = saved, view
	m.updateShowing()
	if m.tracing {
		m.note("    %s sel %d tag %q open %d %+v", states(view), view.Selected, m.tag(), len(m.open), out)
	}
}

func states(v View) string {
	var b strings.Builder
	for _, k := range v.Keys {
		b.WriteByte(byte(k.State))
	}
	return b.String()
}

func (m *model) checkKeys(before, saved []Saved, v View) {
	keys := map[int]Saved{}
	refs := map[SessionRef]Saved{}
	waiting := 0
	for _, s := range saved {
		if _, twice := refs[s.Ref]; twice {
			m.fail("session %v is there twice", s.Ref)
		}
		refs[s.Ref] = s
		if s.State == StateAsking || s.State == StateScreen {
			waiting++
		}
		if (s.State == StateAsking) != (m.oldest(s.Ref) != nil) {
			m.fail("session %v is %c with open request %v", s.Ref, s.State, m.oldest(s.Ref))
		}
		if s.Key == 0 {
			if s.State == StateAsking {
				m.fail("session %v holds a request without a key", s.Ref)
			}
			continue
		}
		if _, twice := keys[s.Key]; twice {
			m.fail("two sessions on key %d", s.Key)
		}
		keys[s.Key] = s
	}
	for _, a := range m.open {
		if _, ok := refs[a.session]; !ok {
			m.fail("%v is open but its session is gone", a.ref)
		}
	}
	for i, k := range v.Keys {
		s, ok := keys[i+1]
		if !ok {
			s.State = StateNone
		}
		if k.State != s.State || k.Tool != s.Ref.Tool {
			m.fail("key %d shows %c, its session is %c", i+1, k.State, s.State)
		}
	}
	if v.Selected != 0 {
		if s, ok := keys[v.Selected]; !ok || v.Showing == nil || v.Showing.Session.Ref != s.Ref {
			m.fail("the selected key %d does not match what is on show", v.Selected)
		} else if s.State == StateAsking || s.State == StateScreen {
			waiting--
		}
	} else if v.Showing != nil {
		m.fail("something is on show without a selected key")
	}
	if v.Waiting != waiting {
		m.fail("%d others wait, the view says %d", waiting, v.Waiting)
	}

	for _, old := range before {
		s, ok := refs[old.Ref]
		if !ok || old.Key == 0 || s.Key == old.Key {
			continue
		}
		m.bumps++
		quiet := s.State == StateIdle || s.State == StateDone || s.State == StateError
		if s.Key != 0 || !quiet || v.Showing != nil && v.Showing.Session.Ref == s.Ref {
			m.fail("session %v in state %c went from key %d to %d", s.Ref, s.State, old.Key, s.Key)
		}
		if _, taken := keys[old.Key]; !taken {
			m.fail("session %v lost key %d for nothing", s.Ref, old.Key)
		}
	}
}

func (m *model) updateShowing() {
	var selected SessionRef
	var showing *modelAsk
	if s := m.view.Showing; s != nil {
		selected = s.Session.Ref
		showing = m.oldest(selected)
		switch {
		case showing == nil:
			if s.Tag != "" {
				m.fail("a tag is on show without a request")
			}
		case s.Tag == "" || s.Request.ID != showing.ref.ID || !s.Deadline.Equal(showing.deadline):
			m.fail("on show is %+v, want %+v", s, showing)
		case showing.tag == "":
			if m.tags[s.Tag] {
				m.fail("tag %q was used before", s.Tag)
			}
			m.tags[s.Tag] = true
			showing.tag = s.Tag
		case showing.tag != s.Tag:
			m.fail("the tag of %v changed", showing.ref)
		}
	}
	if selected != m.selected || showing != m.showing {
		m.selected, m.showing = selected, showing
		m.since, m.viewed = m.now, time.Time{}
		m.change++
	}
}
