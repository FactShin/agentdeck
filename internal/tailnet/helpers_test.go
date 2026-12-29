package tailnet

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

const (
	patience = 10 * time.Second      // only reached when a test fails
	settle   = 60 * time.Millisecond // long enough to see something that should not come
)

var fast = timing{
	ping:     30 * time.Millisecond,
	silence:  1500 * time.Millisecond,
	connect:  2 * time.Second,
	retryMin: 10 * time.Millisecond,
	retryMax: 40 * time.Millisecond,
	listen:   20 * time.Millisecond,
	alive:    20 * time.Millisecond,
}

// patient is for pairing. The hub answers once the new computer is safely on
// disk, and a busy disk is slow.
func patient() timing {
	t := fast
	t.connect, t.silence = patience, patience
	return t
}

func anyAddr(netip.Addr) bool { return true }

func loopbackOnly(a netip.Addr) error {
	if !a.IsLoopback() {
		return errNotTailnet
	}
	return nil
}

func loopbackAddr(context.Context) (netip.Addr, error) {
	return netip.AddrFrom4([4]byte{127, 0, 0, 1}), nil
}

// writeFile replaces a file in one step, like the real write function.
func writeFile(path string, data []byte) error {
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

func mustIdentity(t *testing.T) Identity {
	t.Helper()
	id, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("gave up waiting: %s", what)
		}
	}
}

// noLeaks fails the test if a goroutine of this package outlives it. Call it
// first, so that it checks last.
func noLeaks(t *testing.T) {
	t.Helper()
	left := func() string {
		buf := make([]byte, 1<<20)
		buf = buf[:runtime.Stack(buf, true)]
		var found []string
		for _, g := range strings.Split(string(buf), "\n\n")[1:] {
			if strings.Contains(g, "internal/tailnet.") && !strings.Contains(g, "tailnet.TestMain") {
				found = append(found, g)
			}
		}
		return strings.Join(found, "\n\n")
	}
	t.Cleanup(func() {
		for end := time.Now().Add(patience); left() != ""; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Errorf("goroutines left behind:\n%s", left())
				return
			}
		}
	})
}

// call is one call to the fake handler, in order.
type call struct {
	what   string // event, ask, gone or lost
	peer   engine.Peer
	ev     wire.Event
	answer func(wire.Decision)
}

type fakeHandler struct {
	calls  chan call
	frozen atomic.Bool
}

func (h *fakeHandler) Alive() bool { return !h.frozen.Load() }

func (h *fakeHandler) Event(p engine.Peer, ev wire.Event) {
	h.calls <- call{what: "event", peer: p, ev: ev}
}

func (h *fakeHandler) Ask(p engine.Peer, ev wire.Event, answer func(wire.Decision)) func() {
	h.calls <- call{what: "ask", peer: p, ev: ev, answer: answer}
	return func() { h.calls <- call{what: "gone", peer: p, ev: ev} }
}

func (h *fakeHandler) PeerLost(name string) {
	h.calls <- call{what: "lost", peer: engine.Peer{Name: name}}
}

// testHub is a hub on the loopback address with a fake handler.
type testHub struct {
	*fakeHandler
	id    Identity
	store *Store
	stop  func() // waits until ServeHub has returned

	mu   sync.Mutex
	addr netip.AddrPort
}

// startHub waits until the hub listens, unless the options are changed.
func startHub(t *testing.T, change ...func(*HubOptions)) *testHub {
	t.Helper()
	h := &testHub{
		fakeHandler: &fakeHandler{calls: make(chan call, 1000)},
		id:          mustIdentity(t),
		store:       NewStore(t.TempDir(), writeFile),
	}
	o := HubOptions{
		Identity: h.id, Store: h.store, Handler: h,
		Addr: loopbackAddr, LocalOK: loopbackOnly, RemoteOK: netip.Addr.IsLoopback,
		timing: fast,
		listening: func(a netip.AddrPort) {
			h.mu.Lock()
			h.addr = a
			h.mu.Unlock()
		},
	}
	for _, c := range change {
		c(&o)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ServeHub(ctx, o) }()
	h.stop = sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("ServeHub: %v", err)
			}
		case <-time.After(patience):
			t.Error("ServeHub did not stop")
		}
	})
	t.Cleanup(h.stop)
	if len(change) == 0 {
		h.listens(t)
	}
	return h
}

func (h *testHub) listens(t *testing.T) {
	t.Helper()
	eventually(t, "the hub listens", func() bool { info, _ := h.info(); return info.Addr.IsValid() })
}

func (h *testHub) info() (HubInfo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return HubInfo{Addr: h.addr, Fingerprint: h.id.Fingerprint()}, nil
}

func (h *testHub) code(t *testing.T, name string, mayApprove bool) string {
	t.Helper()
	info, _ := h.info()
	code, err := NewPairing(t.Context(), PairingOptions{
		Store: h.store, Identity: h.id, Port: int(info.Addr.Port()),
		Name: name, MayApprove: mayApprove, Addr: loopbackAddr, LocalOK: loopbackOnly,
	})
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// paired returns the identity of a computer that has joined the hub.
func (h *testHub) paired(t *testing.T, name string, mayApprove bool) Identity {
	t.Helper()
	id := mustIdentity(t)
	if _, err := join(t.Context(), h.code(t, name, mayApprove), id, anyAddr, patient()); err != nil {
		t.Fatal(err)
	}
	return id
}

func (h *testHub) next(t *testing.T, what string) call {
	t.Helper()
	select {
	case c := <-h.calls:
		if c.what != what {
			t.Fatalf("handler got %q for %q, want %q", c.what, c.peer.Name, what)
		}
		return c
	case <-time.After(patience):
		t.Fatalf("handler never got %q", what)
	}
	panic("unreachable")
}

func (h *testHub) quiet(t *testing.T) {
	t.Helper()
	select {
	case c := <-h.calls:
		t.Fatalf("handler got %q for %q, want nothing", c.what, c.peer.Name)
	case <-time.After(settle):
	}
}

// startSatellite runs a satellite and returns a function that stops it.
func startSatellite(t *testing.T, id Identity, hub func() (HubInfo, error)) (*Satellite, func()) {
	t.Helper()
	s, err := NewSatellite(SatelliteOptions{
		Identity: id, Hub: hub, ForgetAfter: time.Hour, RemoteOK: anyAddr, timing: fast,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	return s, stop
}

func connected(t *testing.T, s *Satellite) {
	t.Helper()
	eventually(t, "the satellite connects", s.Connected)
}

func event(session string, kind wire.Kind) wire.Event {
	return wire.Event{V: wire.Version, Tool: wire.Claude, Session: "00000000-" + session, Kind: kind, Cwd: "/home/you/web-shop"}
}

func ask(session string, request int) wire.Event {
	ev := event(session, wire.KindAsk)
	ev.Fingerprint = fmt.Sprintf("call-%d", request)
	ev.Request = &wire.Request{ID: fmt.Sprintf("00000000-request-%04d", request), ToolName: "Bash", Summary: "list files", Detail: "ls", Answerable: true, WaitMS: 1000}
	return ev
}

// answers collects what a satellite tells one hook.
type answers chan wire.Decision

func newAnswers() answers { return make(answers, 10) }

func (a answers) give(d wire.Decision) { a <- d }

func (a answers) want(t *testing.T, want wire.Decision) {
	t.Helper()
	select {
	case got := <-a:
		if got != want {
			t.Fatalf("the hook got %q, want %q", got, want)
		}
	case <-time.After(patience):
		t.Fatalf("the hook got no answer, want %q", want)
	}
}

func (a answers) none(t *testing.T) {
	t.Helper()
	select {
	case got := <-a:
		t.Fatalf("the hook got %q, want nothing", got)
	case <-time.After(settle):
	}
}

// rawClient speaks to a hub without the rules a Satellite keeps to.
func rawClient(t *testing.T, h *testHub, id Identity) *link {
	t.Helper()
	info, _ := h.info()
	l, err := dial(t.Context(), info, id, anyAddr, fast)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.close)
	return l
}

func rawConnected(t *testing.T, h *testHub, id Identity) *link {
	t.Helper()
	l := rawClient(t, h, id)
	if _, err := l.ask(frame{T: frameHello, V: wire.Version}, frameWelcome); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *link) mustWrite(t *testing.T, f frame) {
	t.Helper()
	if err := l.write(f); err != nil {
		t.Fatal(err)
	}
}

// nextFrame skips pings.
func (l *link) nextFrame(t *testing.T) frame {
	t.Helper()
	for {
		f, err := l.read()
		if err != nil {
			t.Fatalf("the hub closed the connection: %v", err)
		}
		if f.T != framePing {
			return f
		}
	}
}

func (l *link) wantClosed(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(patience); time.Now().Before(end); {
		if _, err := l.read(); err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Fatal("the hub went silent but kept the connection open")
			}
			return
		}
	}
	t.Fatal("the hub kept the connection open")
}

// tunnel carries bytes between a satellite and a hub until it is frozen. From
// then on both connections stay open but nothing arrives, and new ones fail.
type tunnel struct {
	addr   netip.AddrPort
	frozen chan struct{}
	freeze func()
}

func newTunnel(t *testing.T, to netip.AddrPort) *tunnel {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tn := &tunnel{addr: ln.Addr().(*net.TCPAddr).AddrPort(), frozen: make(chan struct{})}
	tn.freeze = sync.OnceFunc(func() { close(tn.frozen) })
	var wg sync.WaitGroup
	var mu sync.Mutex
	var conns []net.Conn
	carry := func(dst, src net.Conn) {
		buf := make([]byte, 4096)
		for {
			n, err := src.Read(buf)
			select {
			case <-tn.frozen:
				io.Copy(io.Discard, src)
				return
			default:
			}
			if n > 0 {
				dst.Write(buf[:n])
			}
			if err != nil {
				dst.Close()
				return
			}
		}
	}
	wg.Go(func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case <-tn.frozen:
				a.Close()
				continue
			default:
			}
			b, err := net.Dial("tcp", to.String())
			if err != nil {
				a.Close()
				continue
			}
			mu.Lock()
			conns = append(conns, a, b)
			mu.Unlock()
			wg.Go(func() { carry(a, b) })
			wg.Go(func() { carry(b, a) })
		}
	})
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return tn
}

func homeFile(s *Store, name string) string { return filepath.Join(s.home, name) }
