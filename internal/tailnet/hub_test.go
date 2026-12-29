package tailnet

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

func TestPairThenApprove(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	id := h.paired(t, "laptop", true)
	s, _ := startSatellite(t, id, h.info)
	connected(t, s)

	s.Event(event("a", wire.KindWorking))
	c := h.next(t, "event")
	if c.peer.Name != "laptop" || !c.peer.MayApprove || c.ev.Kind != wire.KindWorking || c.ev.Cwd == "" {
		t.Fatalf("got %+v", c)
	}
	for i, d := range []wire.Decision{wire.Allow, wire.Deny, wire.NoDecision} {
		got := newAnswers()
		s.Ask(ask("a", i), got.give)
		c := h.next(t, "ask")
		if c.ev.Request.Detail != "ls" {
			t.Fatalf("got %+v", c.ev.Request)
		}
		c.answer(d)
		got.want(t, d)
		c.answer(wire.Allow) // too late, does nothing
		got.none(t)
	}
	h.stop()
	h.next(t, "lost")
}

// Two requests on one link: the second is answered first.
func TestRepliesFindTheirRequest(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	s, _ := startSatellite(t, h.paired(t, "laptop", true), h.info)
	connected(t, s)
	first, second := newAnswers(), newAnswers()
	s.Ask(ask("a", 1), first.give)
	s.Ask(ask("a", 2), second.give)
	a, b := h.next(t, "ask"), h.next(t, "ask")
	b.answer(wire.Allow)
	second.want(t, wire.Allow)
	first.none(t)
	a.answer(wire.Deny)
	first.want(t, wire.Deny)
}

func TestHookGoesAway(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	s, _ := startSatellite(t, h.paired(t, "laptop", true), h.info)
	connected(t, s)
	got := newAnswers()
	gone := s.Ask(ask("a", 1), got.give)
	c := h.next(t, "ask")
	gone()
	gone()
	if g := h.next(t, "gone"); g.ev.Request.ID != c.ev.Request.ID {
		t.Fatalf("the wrong request is gone: %+v", g.ev.Request)
	}
	c.answer(wire.Allow)
	got.none(t)
	h.quiet(t)
}

func TestWrongFingerprint(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	id := h.paired(t, "laptop", true)
	other := func() (HubInfo, error) {
		info, _ := h.info()
		info.Fingerprint = mustIdentity(t).Fingerprint()
		return info, nil
	}
	info, _ := other()
	if _, err := dial(t.Context(), info, id, anyAddr, fast); !errors.Is(err, errWrongHub) {
		t.Fatalf("got %v", err)
	}
	s, _ := startSatellite(t, id, other)
	got := newAnswers()
	s.Ask(ask("a", 1), got.give)
	got.want(t, wire.NoDecision)
	h.quiet(t)
	if s.Connected() {
		t.Fatal("connected to the wrong hub")
	}
}

// A man in the middle holds his own certificate. The other computer has to
// notice before it sends its proof.
func TestJoinThroughAManInTheMiddle(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	code, err := parseCode(h.code(t, "laptop", true))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	heard := make(chan int, 1)
	go func() {
		raw, err := ln.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		raw.SetDeadline(time.Now().Add(patience))
		c := tls.Server(raw, tlsConfig(mustIdentity(t), func(string) error { return nil }))
		n, _ := c.Read(make([]byte, 1000))
		heard <- n
	}()
	code.addr = ln.Addr().(*net.TCPAddr).AddrPort()
	if _, err := join(t.Context(), code.String(), mustIdentity(t), anyAddr, fast); !errors.Is(err, errWrongHub) {
		t.Fatalf("got %v", err)
	}
	if n := <-heard; n != 0 {
		t.Fatalf("the man in the middle was sent %d bytes", n)
	}
}

// Even with a proof in hand, another computer or connection cannot use it.
func TestProofFromAnotherConnection(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	code, err := parseCode(h.code(t, "laptop", true))
	if err != nil {
		t.Fatal(err)
	}
	victim, thief := mustIdentity(t), mustIdentity(t)
	proofOn := func(l *link, id Identity) []byte {
		b, err := l.binding(h.id.Fingerprint(), id.Fingerprint())
		if err != nil {
			t.Fatal(err)
		}
		return prove(code.secret, b)
	}
	seen := proofOn(rawClient(t, h, victim), victim)
	for _, id := range []Identity{thief, victim} {
		l := rawClient(t, h, id)
		if _, err := l.ask(frame{T: framePair, V: wire.Version, Proof: seen}, framePaired); !errors.Is(err, errCodeRefused) {
			t.Fatalf("got %v", err)
		}
	}
	l := rawClient(t, h, victim)
	if _, err := l.ask(frame{T: framePair, V: wire.Version, Proof: proofOn(l, victim)}, framePaired); err != nil {
		t.Fatalf("the real proof was refused: %v", err)
	}
}

func TestBadCodes(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	try := func(code string) error {
		_, err := join(t.Context(), code, mustIdentity(t), anyAddr, patient())
		return err
	}
	good := h.code(t, "laptop", true)
	wrong, err := parseCode(good)
	if err != nil {
		t.Fatal(err)
	}
	wrong.secret = make([]byte, secretSize)
	if err := try(wrong.String()); !errors.Is(err, errCodeRefused) {
		t.Fatalf("wrong code: %v", err)
	}
	if err := try(good); err != nil {
		t.Fatalf("right code: %v", err)
	}
	if err := try(good); !errors.Is(err, errCodeRefused) {
		t.Fatalf("used code: %v", err)
	}

	late := h.code(t, "tower", true)
	expire(t, h.store)
	if err := try(late); !errors.Is(err, errCodeRefused) {
		t.Fatalf("expired code: %v", err)
	}

	if err := try(h.code(t, "tower", true)); err != nil {
		t.Fatalf("a new code: %v", err)
	}
	if peers, _ := h.store.Peers(); len(peers) != 2 {
		t.Fatalf("%d computers are paired, want 2", len(peers))
	}
	h.quiet(t)
}

func expire(t *testing.T, s *Store) {
	t.Helper()
	err := s.locked(func() error {
		p, err := s.readPending()
		if err != nil {
			return err
		}
		p.Expires = time.Now().Add(-time.Second)
		return s.writePending(p)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOneTryPerConnection(t *testing.T) {
	noLeaks(t)
	var log logBuffer
	h := startHub(t, func(o *HubOptions) { o.Log = slog.New(slog.NewTextHandler(&log, nil)) })
	h.listens(t)
	h.code(t, "laptop", true)
	l := rawClient(t, h, mustIdentity(t))
	bad := frame{T: framePair, V: wire.Version, Proof: make([]byte, 32)}
	if _, err := l.ask(bad, framePaired); !errors.Is(err, errCodeRefused) {
		t.Fatalf("got %v", err)
	}
	_ = l.write(bad)
	l.wantClosed(t)
	h.stop()
	if n := strings.Count(log.String(), "Refused to pair"); n != 1 {
		t.Fatalf("%d tries:\n%s", n, log.String())
	}
}

// A computer that is not paired gets nothing but a refusal.
func TestNotPaired(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	h.paired(t, "laptop", true)
	stranger := mustIdentity(t)

	l := rawClient(t, h, stranger)
	if _, err := l.ask(frame{T: frameHello, V: wire.Version, Name: "laptop"}, frameWelcome); !errors.Is(err, errNotPaired) {
		t.Fatalf("got %v", err)
	}
	l.wantClosed(t)

	ev := ask("a", 1)
	l = rawClient(t, h, stranger)
	l.mustWrite(t, frame{T: frameEvent, V: wire.Version, Event: &ev})
	l.wantClosed(t)

	s, _ := startSatellite(t, stranger, h.info)
	got := newAnswers()
	s.Ask(ask("a", 1), got.give)
	got.want(t, wire.NoDecision)
	h.quiet(t)
}

func TestNameComesFromTheCertificate(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	h.paired(t, "tower", true)
	laptop := h.paired(t, "laptop", false)
	l := rawClient(t, h, laptop)
	lines := `{"t":"hello","v":1,"name":"tower"}` + "\n" +
		`{"t":"event","name":"tower","peer":"tower","may_approve":true,"event":{"v":1,"tool":"codex","session":"00000000-a","kind":"working","machine":"tower","name":"tower"}}` + "\n"
	if _, err := io.WriteString(l.conn, lines); err != nil {
		t.Fatal(err)
	}
	if c := h.next(t, "event"); c.peer.Name != "laptop" || c.peer.MayApprove {
		t.Fatalf("got %+v", c.peer)
	}
}

func TestOnlyTLS13WithACertificate(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	info, _ := h.info()
	for name, change := range map[string]func(*tls.Config){
		"TLS 1.2":        func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS12, tls.VersionTLS12 },
		"no certificate": func(c *tls.Config) { c.Certificates = nil },
		"no protocol":    func(c *tls.Config) { c.NextProtos = nil; c.VerifyConnection = nil },
	} {
		cfg := tlsConfig(mustIdentity(t), func(string) error { return nil })
		change(cfg)
		c, err := tls.Dial("tcp", info.Addr.String(), cfg)
		if err != nil {
			continue
		}
		// With TLS 1.3 the client learns of the refusal from its first read.
		c.SetReadDeadline(time.Now().Add(patience))
		_, err = c.Read(make([]byte, 1))
		var ne net.Error
		if err == nil || errors.As(err, &ne) && ne.Timeout() {
			t.Errorf("%s: the hub kept the connection (%v)", name, err)
		}
		c.Close()
	}
}

func TestLinkLostWhileHolding(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	id := h.paired(t, "laptop", true)
	info, _ := h.info()
	tn := newTunnel(t, info.Addr)
	var down atomic.Bool
	s, _ := startSatellite(t, id, func() (HubInfo, error) {
		if down.Load() {
			return h.info()
		}
		info.Addr = tn.addr
		return info, nil
	})
	connected(t, s)
	got := newAnswers()
	s.Ask(ask("a", 1), got.give)
	held := h.next(t, "ask")

	start := time.Now()
	tn.freeze()
	got.want(t, wire.NoDecision)
	if d := time.Since(start); d > 3*fast.silence {
		t.Errorf("the satellite noticed after %v", d)
	}
	h.next(t, "gone")
	h.next(t, "lost")
	held.answer(wire.Allow)
	got.none(t)

	// The request comes back as a session waiting at the screen, not as a
	// request.
	down.Store(true)
	if c := h.next(t, "event"); c.ev.Kind != wire.KindScreenWait || c.ev.Request != nil {
		t.Fatalf("after the reconnect got %+v", c.ev)
	}
	h.quiet(t)
	got.none(t)
}

func TestOfflineKeepsOnlyTheLatestState(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	id := h.paired(t, "laptop", true)
	var up atomic.Bool
	s, _ := startSatellite(t, id, func() (HubInfo, error) {
		if !up.Load() {
			return HubInfo{}, ErrNotJoined
		}
		return h.info()
	})
	s.Event(event("a", wire.KindStart))
	s.Event(event("b", wire.KindWorking))
	s.Event(event("a", wire.KindWorking))
	s.Event(event("a", wire.KindDone))
	var answered wire.Decision = "nothing"
	s.Ask(ask("c", 1), func(d wire.Decision) { answered = d })
	if answered != wire.NoDecision {
		t.Fatalf("before Ask returned the hook got %q", answered)
	}
	up.Store(true)
	for _, want := range []struct {
		session string
		kind    wire.Kind
	}{{"b", wire.KindWorking}, {"a", wire.KindDone}, {"c", wire.KindScreenWait}} {
		c := h.next(t, "event")
		if c.ev.Session != "00000000-"+want.session || c.ev.Kind != want.kind {
			t.Fatalf("got %s for %s, want %+v", c.ev.Kind, c.ev.Session, want)
		}
	}
	h.quiet(t)
}

func TestNewConnectionReplacesTheOld(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	id := h.paired(t, "laptop", true)
	old := rawConnected(t, h, id)
	ev := ask("a", 1)
	old.mustWrite(t, frame{T: frameEvent, Event: &ev})
	held := h.next(t, "ask")
	// It keeps sending pings, so only the new connection can end it.
	old.stillValid = func() bool { return true }
	var pump sync.WaitGroup
	pump.Go(old.pump)
	defer pump.Wait()
	defer old.close()

	fresh := rawConnected(t, h, id)
	h.next(t, "gone")
	h.next(t, "lost")
	old.wantClosed(t)
	held.answer(wire.Allow) // belongs to the old connection

	next := ask("a", 2)
	fresh.mustWrite(t, frame{T: frameEvent, Event: &next})
	h.next(t, "ask").answer(wire.Deny)
	if f := fresh.nextFrame(t); f.T != frameReply || f.Reply.RequestID != next.Request.ID || f.Reply.Decision != wire.Deny {
		t.Fatalf("got %+v", f)
	}
	fresh.close()
	h.next(t, "lost")
	h.quiet(t)
}

func TestManyConnectionsAtOnceLeaveOne(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	id := h.paired(t, "laptop", true)
	info, _ := h.info()
	var wg sync.WaitGroup
	links := make(chan *link, 12)
	for range cap(links) {
		wg.Go(func() {
			l, err := dial(context.Background(), info, id, anyAddr, fast)
			if err != nil {
				return // more than the hub admits at once
			}
			links <- l
			_, _ = l.ask(frame{T: frameHello, V: wire.Version}, frameWelcome)
		})
	}
	wg.Wait()
	close(links)
	for l := range links {
		l.close()
	}
	// Each connection was over before the next one began, so there is one lost
	// for each and nothing else.
	h.stop()
	for len(h.calls) > 0 {
		h.next(t, "lost")
	}
}

func TestRevokeWhileHolding(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	s, _ := startSatellite(t, h.paired(t, "laptop", true), h.info)
	connected(t, s)
	got := newAnswers()
	s.Ask(ask("a", 1), got.give)
	c := h.next(t, "ask")
	if !c.peer.MayApprove {
		t.Fatal("the request arrived without permission")
	}
	// The command that revokes runs in another process.
	other := NewStore(h.store.home, writeFile)
	if err := other.SetMayApprove("laptop", false); err != nil {
		t.Fatal(err)
	}
	c.answer(wire.Allow)
	got.want(t, wire.NoDecision)

	s.Ask(ask("a", 2), got.give)
	if c := h.next(t, "ask"); c.peer.MayApprove {
		t.Fatal("a later request still has permission")
	}
}

func TestUnpairWhileHolding(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	s, _ := startSatellite(t, h.paired(t, "laptop", true), h.info)
	connected(t, s)
	got := newAnswers()
	s.Ask(ask("a", 1), got.give)
	h.next(t, "ask")
	if err := NewStore(h.store.home, writeFile).Unpair("LAPTOP"); err != nil {
		t.Fatal(err)
	}
	got.want(t, wire.NoDecision)
	h.next(t, "gone")
	h.next(t, "lost")
	time.Sleep(4 * fast.retryMax)
	if s.Connected() {
		t.Fatal("connected again after being unpaired")
	}
	h.quiet(t)
}

func TestBadMessagesEndTheConnection(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	id := h.paired(t, "laptop", true)
	long := strings.Repeat("x", 2*maxFrame)
	for name, line := range map[string]string{
		"garbage":             "\x00\x01\x02\n",
		"half a frame":        `{"t":"event"` + "\n",
		"wrong types":         `{"t":7}` + "\n",
		"too long":            `{"t":"ping","name":"` + long + `"}` + "\n",
		"never ends":          long,
		"no event":            `{"t":"event"}` + "\n",
		"unknown kind":        `{"t":"event","event":{"v":1,"tool":"claude","session":"00000000-a","kind":"approve"}}` + "\n",
		"ask with no request": `{"t":"event","event":{"v":1,"tool":"claude","session":"00000000-a","kind":"ask"}}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			l := rawConnected(t, h, id)
			_, _ = io.WriteString(l.conn, line)
			l.wantClosed(t)
			h.next(t, "lost")
		})
	}
	t.Run("before hello", func(t *testing.T) {
		l := rawClient(t, h, id)
		_, _ = io.WriteString(l.conn, long)
		l.wantClosed(t)
	})
	h.quiet(t)
}

func TestUnknownFramesAreIgnored(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	l := rawConnected(t, h, h.paired(t, "laptop", true))
	ev := event("a", wire.KindDone)
	l.mustWrite(t, frame{T: "later"})
	l.mustWrite(t, frame{T: frameReply, Reply: &wire.Reply{V: 1, RequestID: "00000000-request-0001", Decision: wire.Allow}})
	l.mustWrite(t, frame{T: frameGone, ID: "00000000-request-0001"})
	l.mustWrite(t, frame{T: frameEvent, Event: &ev})
	h.next(t, "event")
}

func TestRepeatedRequestID(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	l := rawConnected(t, h, h.paired(t, "laptop", true))
	ev := ask("a", 1)
	l.mustWrite(t, frame{T: frameEvent, Event: &ev})
	h.next(t, "ask")
	l.mustWrite(t, frame{T: frameEvent, Event: &ev})
	l.wantClosed(t)
	h.next(t, "gone")
	h.next(t, "lost")
}

func TestTooManyOpenRequests(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	id := h.paired(t, "laptop", true)

	t.Run("hub", func(t *testing.T) {
		l := rawConnected(t, h, id)
		for i := range maxOpen + 1 {
			ev := ask("a", i)
			l.mustWrite(t, frame{T: frameEvent, Event: &ev})
		}
		for range maxOpen {
			h.next(t, "ask")
		}
		f := l.nextFrame(t)
		if want := ask("a", maxOpen).Request.ID; f.T != frameReply || f.Reply.RequestID != want || f.Reply.Decision != wire.NoDecision {
			t.Fatalf("got %+v", f)
		}
		l.close()
		for range maxOpen {
			h.next(t, "gone")
		}
		h.next(t, "lost")
	})

	t.Run("satellite", func(t *testing.T) {
		s, stop := startSatellite(t, id, h.info)
		connected(t, s)
		held := newAnswers()
		for i := range maxOpen {
			s.Ask(ask("a", i), func(wire.Decision) {})
		}
		s.Ask(ask("a", maxOpen), held.give)
		held.want(t, wire.NoDecision)
		for range maxOpen {
			h.next(t, "ask")
		}
		stop()
		for range maxOpen {
			h.next(t, "gone")
		}
		h.next(t, "lost")
	})
}

// A satellite must not believe a reply that names another request.
func TestReplyForAnotherRequest(t *testing.T) {
	noLeaks(t)
	for name, last := range map[string]string{
		"a decision nobody knows": `{"t":"reply","reply":{"v":1,"request_id":"00000000-request-0001","decision":"allow always"}}`,
		"a field nobody knows":    `{"t":"reply","reply":{"v":1,"request_id":"00000000-request-0001","decision":"allow","only_if":"asked"}}`,
		"a field next to it":      `{"t":"reply","not":true,"reply":{"v":1,"request_id":"00000000-request-0001","decision":"allow"}}`,
	} {
		t.Run(name, func(t *testing.T) { replyForAnotherRequest(t, last) })
	}
}

func replyForAnotherRequest(t *testing.T, last string) {
	hubID, id := mustIdentity(t), mustIdentity(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	replies := []string{
		`{"t":"reply"}`,
		`{"t":"reply","reply":{"v":1,"request_id":"","decision":"allow"}}`,
		`{"t":"reply","reply":{"v":1,"request_id":"00000000-request-0002","decision":"allow"}}`,
		last,
		`{"t":"reply","reply":{"v":1,"request_id":"00000000-request-0001","decision":"allow"}}`,
	}
	stop := make(chan struct{})
	served := make(chan struct{})
	go func() {
		defer close(served)
		raw, err := ln.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		l, err := newLink(context.Background(), raw, tls.Server(raw, tlsConfig(hubID, func(string) error { return nil })), fast)
		if err != nil {
			t.Error(err)
			return
		}
		if f, err := l.read(); err != nil || f.T != frameHello {
			t.Errorf("got %+v, %v", f, err)
		}
		_ = l.write(frame{T: frameWelcome, V: wire.Version})
		for {
			f, err := l.read()
			if err != nil {
				t.Error(err)
				return
			}
			if f.T == frameEvent {
				break
			}
		}
		_, _ = io.WriteString(l.conn, strings.Join(replies, "\n")+"\n")
		<-stop
	}()
	s, _ := startSatellite(t, id, func() (HubInfo, error) {
		return HubInfo{Addr: ln.Addr().(*net.TCPAddr).AddrPort(), Fingerprint: hubID.Fingerprint()}, nil
	})
	connected(t, s)
	got := newAnswers()
	s.Ask(ask("a", 1), got.give)
	got.want(t, wire.NoDecision) // from last
	got.none(t)
	close(stop)
	<-served
}

func TestVersionMismatch(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	id := h.paired(t, "laptop", true)
	for _, first := range []string{frameHello, framePair} {
		if _, err := rawClient(t, h, id).ask(frame{T: first, V: wire.Version + 1}, frameWelcome); !errors.Is(err, errVersion) {
			t.Errorf("%s: got %v", first, err)
		}
	}
}

func TestSilentCallersAreDropped(t *testing.T) {
	noLeaks(t)
	h := startHub(t, func(o *HubOptions) {
		o.timing.connect = 150 * time.Millisecond
		o.timing.silence = 150 * time.Millisecond
	})
	h.listens(t)
	info, _ := h.info()
	var conns []net.Conn
	for range maxCallersPerAddr + 2 {
		c, err := net.Dial("tcp", info.Addr.String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.SetReadDeadline(time.Now().Add(patience))
		_, err := c.Read(make([]byte, 1))
		var ne net.Error
		if err == nil || errors.As(err, &ne) && ne.Timeout() {
			t.Fatalf("a silent caller was kept: %v", err)
		}
	}
	h.paired(t, "laptop", true) // there is room again
}

func TestCallersOutsideTheTailnet(t *testing.T) {
	noLeaks(t)
	h := startHub(t, func(o *HubOptions) { o.RemoteOK = nil })
	h.listens(t)
	if _, err := join(t.Context(), h.code(t, "laptop", true), mustIdentity(t), anyAddr, fast); err == nil {
		t.Fatal("a loopback caller got in")
	}
	if _, err := Join(t.Context(), h.code(t, "laptop", true), mustIdentity(t)); !errors.Is(err, errNotTailnet) {
		t.Fatalf("Join called an address outside the tailnet: %v", err)
	}
}

func TestHubRefusesOtherAddresses(t *testing.T) {
	noLeaks(t)
	var log logBuffer
	var asked atomic.Int32
	h := startHub(t, func(o *HubOptions) {
		o.LocalOK = nil
		o.Log = slog.New(slog.NewTextHandler(&log, nil))
		o.Addr = func(context.Context) (netip.Addr, error) {
			if asked.Add(1)%2 == 0 {
				return netip.IPv6Unspecified(), nil
			}
			return v4(127, 0, 0, 1), nil
		}
	})
	eventually(t, "the hub tries a few times", func() bool { return asked.Load() > 4 })
	if info, _ := h.info(); info.Addr.IsValid() {
		t.Fatal("the hub listens outside the tailnet")
	}
	if n := strings.Count(log.String(), "\n"); n != 1 {
		t.Errorf("logged the same problem %d times:\n%s", n, log.String())
	}
}

// Tailscale starts late, stops, and comes back.
func TestHubFollowsTailscale(t *testing.T) {
	noLeaks(t)
	var up atomic.Bool
	h := startHub(t, func(o *HubOptions) {
		o.Addr = func(ctx context.Context) (netip.Addr, error) {
			if !up.Load() {
				return netip.Addr{}, ErrNoAddress
			}
			return loopbackAddr(ctx)
		}
		o.LocalOK = func(netip.Addr) error {
			if !up.Load() {
				return errNotAssigned
			}
			return nil
		}
	})
	time.Sleep(3 * fast.listen)
	up.Store(true)
	h.listens(t)
	s, _ := startSatellite(t, h.paired(t, "laptop", true), h.info)
	connected(t, s)

	up.Store(false)
	eventually(t, "the satellite notices", func() bool { return !s.Connected() })
	h.next(t, "lost")
	up.Store(true)
	connected(t, s)
}

func TestLogsHoldNoAddress(t *testing.T) {
	noLeaks(t)
	var log logBuffer
	h := startHub(t, func(o *HubOptions) { o.Log = slog.New(slog.NewTextHandler(&log, nil)) })
	h.listens(t)
	id := h.paired(t, "laptop", true)
	s, err := NewSatellite(SatelliteOptions{
		Identity: id, Hub: h.info, ForgetAfter: time.Hour, RemoteOK: anyAddr,
		Log: slog.New(slog.NewTextHandler(&log, nil)), timing: fast,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	connected(t, s)
	s.Ask(ask("a", 1), func(wire.Decision) {})
	h.next(t, "ask")
	h.stop() // now nothing listens on that port
	eventually(t, "the satellite logs that", func() bool { return strings.Contains(log.String(), "could not reach") })
	cancel()
	<-done
	for _, secret := range []string{"127.0.0.1", "00000000-", "web-shop", h.id.Fingerprint(), id.Fingerprint()} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the log holds %q:\n%s", secret, log.String())
		}
	}
}

type logBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// instantHandler answers inside Ask and has nothing to clean up.
type instantHandler struct{ *fakeHandler }

func (instantHandler) Ask(_ engine.Peer, _ wire.Event, answer func(wire.Decision)) func() {
	answer(wire.Deny)
	return nil
}

func TestHandlerMayAnswerAtOnce(t *testing.T) {
	noLeaks(t)
	h := startHub(t, func(o *HubOptions) { o.Handler = instantHandler{o.Handler.(*testHub).fakeHandler} })
	h.listens(t)
	s, stop := startSatellite(t, h.paired(t, "laptop", true), h.info)
	connected(t, s)
	got := newAnswers()
	s.Ask(ask("a", 1), got.give)
	got.want(t, wire.Deny)
	stop()
	h.next(t, "lost")
}

// A newer version could use a field to say that a request is special.
func TestRequestWithAnUnknownFieldGoesToTheScreen(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	l := rawConnected(t, h, h.paired(t, "laptop", true))
	_, _ = io.WriteString(l.conn, `{"t":"event","event":{"v":1,"tool":"claude","session":"00000000-a","kind":"ask",`+
		`"request":{"id":"00000000-request-0001","tool_name":"Bash","summary":"x","detail":"ls","answerable":true,"wait_ms":60000,"sudo":true}}}`+"\n")
	if f := l.nextFrame(t); f.Reply == nil || f.Reply.RequestID != "00000000-request-0001" || f.Reply.Decision != wire.NoDecision {
		t.Errorf("got %+v", f)
	}
	if c := h.next(t, "event"); c.ev.Kind != wire.KindScreenWait || c.ev.Request != nil {
		t.Errorf("the handler got %+v", c.ev)
	}

	// In a mere state it changes nothing.
	_, _ = io.WriteString(l.conn, `{"t":"event","event":{"v":1,"tool":"claude","session":"00000000-a","kind":"done","mood":"good"}}`+"\n")
	if c := h.next(t, "event"); c.ev.Kind != wire.KindDone {
		t.Errorf("the handler got %+v", c.ev)
	}
}

// The connection of a hub that no longer handles anything has to end, because
// the other computer can't tell.
func TestFrozenHubLetsGo(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	s, _ := startSatellite(t, h.paired(t, "laptop", true), h.info)
	connected(t, s)
	got := newAnswers()
	s.Ask(ask("a", 1), got.give)
	h.next(t, "ask")
	got.none(t)
	h.frozen.Store(true)
	got.want(t, wire.NoDecision)
}

func TestPairingKeepsItsPlace(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	info, _ := h.info()
	id := mustIdentity(t)
	var waiting []*link
	err := withLock(h.store.home, func() error {
		for range maxCallersPerAddr {
			l := rawClient(t, h, id)
			waiting = append(waiting, l)
			l.mustWrite(t, frame{T: framePair, V: wire.Version, Proof: make([]byte, 32)})
		}
		time.Sleep(settle)
		if l, err := dial(t.Context(), info, id, anyAddr, fast); err == nil {
			l.close()
			return errors.New("one more caller got in while the others wait for the lock")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range waiting {
		l.wantClosed(t)
	}
	eventually(t, "there is room again", func() bool {
		l, err := dial(t.Context(), info, id, anyAddr, fast)
		if err == nil {
			l.close()
		}
		return err == nil
	})
}

func TestCodesNobodyAskedForAreNotLogged(t *testing.T) {
	noLeaks(t)
	var log logBuffer
	h := startHub(t, func(o *HubOptions) { o.Log = slog.New(slog.NewTextHandler(&log, nil)) })
	h.listens(t)
	for range 5 {
		l := rawClient(t, h, mustIdentity(t))
		l.mustWrite(t, frame{T: framePair, V: wire.Version, Proof: make([]byte, 32)})
		l.wantClosed(t)
	}
	if strings.Contains(log.String(), "pair") {
		t.Errorf("logged:\n%s", log.String())
	}
}

func TestHubSaysWhyNobodyCanConnect(t *testing.T) {
	noLeaks(t)
	var up atomic.Bool
	problems := make(chan string, 1000)
	startHub(t, func(o *HubOptions) {
		o.Problem = func(what string) { problems <- what }
		o.Addr = func(ctx context.Context) (netip.Addr, error) {
			if !up.Load() {
				return netip.Addr{}, ErrNoAddress
			}
			return loopbackAddr(ctx)
		}
	})
	if got := <-problems; got != ErrNoAddress.Error() {
		t.Errorf("got %q", got)
	}
	up.Store(true)
	eventually(t, "the problem is gone", func() bool { return <-problems == "" })
}
