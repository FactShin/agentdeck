package tailnet

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

// Limits on connections that have not said who they are.
const (
	maxCallers        = 32
	maxCallersPerAddr = 4
)

// Handler receives what the satellites send. Calls for one computer come one
// at a time and in order. Calls for different computers can come at once.
type Handler interface {
	// Event reports something that needs no answer.
	Event(peer engine.Peer, ev wire.Event)
	// Ask reports a permission request. answer may be called once, from any
	// goroutine, even before Ask returns. Later calls do nothing. The returned
	// function is called if the request ends without an answer, and may be nil.
	Ask(peer engine.Peer, ev wire.Event, answer func(wire.Decision)) (gone func())
	// PeerLost reports that a computer's connection ended. The gone functions
	// of its open requests were called before.
	PeerLost(name string)
	// Alive reports whether requests are still being handled. It is asked with
	// every ping and may take up to 2 seconds. If it says no, the connection
	// ends, so that agents on the other computer do not wait for nothing.
	Alive() bool
}

// HubOptions configure ServeHub.
type HubOptions struct {
	Port     int
	Identity Identity
	Store    *Store
	Handler  Handler
	Log      *slog.Logger // nil logs nothing

	// Problem is told why other computers cannot connect, and "" once they can.
	// It may be nil.
	Problem func(string)

	Addr func(context.Context) (netip.Addr, error) // nil means LocalAddr

	// LocalOK and RemoteOK are for tests only, which run on the loopback
	// address. Nil means the real checks: listen only on a tailnet address of
	// this computer, and accept only callers from tailnet addresses. Never set
	// them from a config file or a flag.
	LocalOK  func(netip.Addr) error
	RemoteOK func(netip.Addr) bool

	timing    timing
	listening func(netip.AddrPort) // tests learn the port here and may use port 0
}

type hub struct {
	o HubOptions
	t timing

	mu      sync.Mutex
	links   map[string]*hubLink // by name
	callers map[netip.Addr]int
	waiting int // sum of callers
}

// ServeHub accepts satellites until ctx is done, and returns after the last
// call to the handler. It returns an error only if the options are wrong.
// While Tailscale is not connected it keeps trying, and it moves along when
// this computer's address changes.
func ServeHub(ctx context.Context, o HubOptions) error {
	if o.Store == nil || o.Handler == nil || o.Identity.key == nil {
		return errors.New("the hub needs an identity, a store and a handler")
	}
	if o.listening == nil {
		if err := checkPort(o.Port); err != nil {
			return err
		}
	}
	if o.LocalOK == nil {
		o.LocalOK = isLocalTailnet
	}
	if o.RemoteOK == nil {
		o.RemoteOK = IsTailnet
	}
	o.Log = orDiscard(o.Log)
	if o.Problem == nil {
		o.Problem = func(string) {}
	}
	h := &hub{o: o, t: o.timing.orDefault(), links: map[string]*hubLink{}, callers: map[netip.Addr]int{}}
	report := reporter{log: o.Log}
	for ctx.Err() == nil {
		ln, addr, err := h.listen(ctx)
		if err != nil {
			if ctx.Err() == nil {
				report.problem("Other computers cannot connect yet", err)
				o.Problem(err.Error())
			}
		} else {
			report.solved()
			o.Problem("")
			o.Log.Info("Ready for other computers")
			h.serve(ctx, ln, addr)
		}
		sleep(ctx, h.t.listen)
	}
	return nil
}

func (h *hub) listen(ctx context.Context) (net.Listener, netip.Addr, error) {
	addr, err := localAddr(ctx, h.o.Addr, h.o.LocalOK)
	if err != nil {
		return nil, addr, err
	}
	at := netip.AddrPortFrom(addr, uint16(h.o.Port))
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", at.String())
	if err != nil {
		return nil, addr, withoutAddr(err)
	}
	if h.o.listening != nil {
		h.o.listening(ln.Addr().(*net.TCPAddr).AddrPort())
	}
	return ln, addr, nil
}

// serve accepts connections until ctx is done or addr is no longer an address
// of this computer. Every connection has ended when it returns.
func (h *hub) serve(ctx context.Context, ln net.Listener, addr netip.Addr) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	defer context.AfterFunc(ctx, func() { ln.Close() })()
	defer ln.Close()

	wg.Go(func() {
		for ctx.Err() == nil {
			if h.o.LocalOK(addr) != nil {
				h.o.Log.Warn("Tailscale disconnected or changed this computer's address. Other computers cannot connect until it is back")
				h.o.Problem("Tailscale is not connected")
				cancel()
				return
			}
			sleep(ctx, h.t.listen)
		}
	})
	for {
		raw, err := ln.Accept()
		if err != nil {
			if ctx.Err() == nil {
				h.o.Log.Warn("Stopped listening for other computers, trying again", "reason", withoutAddr(err))
			}
			return
		}
		caller := raw.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()
		if !h.o.RemoteOK(caller) || !h.admit(caller) {
			raw.Close()
			continue
		}
		wg.Go(func() { h.meet(ctx, raw, caller) })
	}
}

func (h *hub) admit(caller netip.Addr) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.waiting >= maxCallers || h.callers[caller] >= maxCallersPerAddr {
		return false
	}
	h.waiting++
	h.callers[caller]++
	return true
}

func (h *hub) known(caller netip.Addr) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.waiting--
	if h.callers[caller]--; h.callers[caller] == 0 {
		delete(h.callers, caller)
	}
}

// meet finds out who is calling and what for. A computer that is not paired
// gets one try at pairing, and nothing else.
func (h *hub) meet(ctx context.Context, raw net.Conn, caller netip.Addr) {
	defer raw.Close()
	defer context.AfterFunc(ctx, func() { raw.Close() })()

	// The place in the queue is kept until the caller is known. Pairing takes a
	// lock that every paired computer needs too.
	known := sync.OnceFunc(func() { h.known(caller) })
	defer known()
	l, f, err := h.firstFrame(ctx, raw)
	if err != nil {
		return
	}
	defer l.close()
	if f.V != wire.Version {
		l.refuse(refusedVersion)
		return
	}
	switch f.T {
	case framePair:
		h.pair(l, f.Proof)
	case frameHello:
		peer, ok, err := h.o.Store.peer(l.peerFingerprint())
		if err != nil {
			h.o.Log.Error("Refused a computer because the list of paired computers is unreadable", "reason", err)
			return
		}
		if !ok {
			l.refuse(refusedNotPaired)
			return
		}
		known()
		h.run(l, peer.Name)
	}
}

func (h *hub) firstFrame(ctx context.Context, raw net.Conn) (*link, frame, error) {
	// Any certificate may knock. What it is allowed to do is decided after its
	// owner proved to hold the key.
	anyone := func(string) error { return nil }
	l, err := newLink(ctx, raw, tls.Server(raw, tlsConfig(h.o.Identity, anyone)), h.t)
	if err != nil {
		return nil, frame{}, err
	}
	f, err := l.read()
	return l, f, err
}

func (h *hub) pair(l *link, proof []byte) {
	fingerprint := l.peerFingerprint()
	binding, err := l.binding(h.o.Identity.Fingerprint(), fingerprint)
	if err != nil {
		return
	}
	peer, err := h.o.Store.redeem(proof, binding, fingerprint)
	if errors.Is(err, errNoCode) { // anyone could fill the log with these
		l.refuse(refusedCode)
		return
	}
	if err != nil {
		h.o.Log.Warn("Refused to pair a computer", "reason", err)
		l.refuse(refusedCode)
		return
	}
	h.o.Log.Info("Paired a computer", "name", peer.Name)
	if err := l.write(frame{T: framePaired, Name: peer.Name}); err != nil {
		h.o.Log.Warn("The other computer did not hear that pairing worked. Pair it again if it says so", "name", peer.Name)
	}
}

// refuse tells the caller why. Nothing depends on the message arriving.
func (l *link) refuse(reason string) {
	_ = l.write(frame{T: frameRefused, Reason: reason})
}

// attach makes hl the connection for its name and ends the one before it.
func (h *hub) attach(hl *hubLink) {
	h.mu.Lock()
	before := h.links[hl.name]
	h.links[hl.name] = hl
	h.mu.Unlock()
	if before != nil {
		before.close()
		<-before.finished
	}
}

func (h *hub) detach(hl *hubLink) {
	h.mu.Lock()
	if h.links[hl.name] == hl {
		delete(h.links, hl.name)
	}
	h.mu.Unlock()
	close(hl.finished)
}

// run serves one paired computer until its connection ends.
func (h *hub) run(l *link, name string) {
	hl := &hubLink{
		link: l, hub: h, name: name,
		fingerprint: l.peerFingerprint(),
		open:        map[string]*hubRequest{},
		finished:    make(chan struct{}),
	}
	h.attach(hl)
	defer h.detach(hl)
	if err := l.write(frame{T: frameWelcome, V: wire.Version}); err != nil {
		return
	}
	h.o.Log.Info("Computer connected", "name", name)
	hl.serve()
	h.o.Log.Info("Computer disconnected", "name", name)
}
