package tailnet

import (
	"errors"
	"sync"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

var (
	errUnpaired = errors.New("the computer is not paired any more")
	errRepeated = errors.New("the computer used a request id twice")
	errBadEvent = errors.New("the computer sent something that is not an event")
)

// hubLink is the connection to one paired computer. Its name comes from the
// stored pairing of the certificate and never from a message.
type hubLink struct {
	*link
	hub         *hub
	name        string
	fingerprint string
	finished    chan struct{} // closed after the last call to the handler

	openMu sync.Mutex
	open   map[string]*hubRequest
}

type hubRequest struct{ gone func() }

// serve reads until the connection ends, then ends every open request.
func (hl *hubLink) serve() {
	hl.beforeWrite = hl.checkReply
	hl.stillValid = func() bool {
		_, err := hl.peer()
		return err == nil && hl.hub.o.Handler.Alive()
	}
	var pump sync.WaitGroup
	pump.Go(hl.pump)
	for {
		f, err := hl.read()
		if err != nil || hl.receive(f) != nil {
			break
		}
	}
	hl.close()
	for _, r := range hl.takeAll() {
		if r.gone != nil {
			r.gone()
		}
	}
	hl.hub.o.Handler.PeerLost(hl.name)
	pump.Wait()
}

// peer looks up the computer again, so that unpairing it and changing what it
// may do count at once.
func (hl *hubLink) peer() (engine.Peer, error) {
	p, ok, err := hl.hub.o.Store.peer(hl.fingerprint)
	if err != nil {
		return engine.Peer{}, err
	}
	if !ok || p.Name != hl.name {
		return engine.Peer{}, errUnpaired
	}
	return engine.Peer{Name: p.Name, MayApprove: p.MayApprove}, nil
}

// receive handles one frame. An error ends the connection.
func (hl *hubLink) receive(f frame) error {
	switch f.T {
	case frameGone:
		if r := hl.takeOne(f.ID, nil); r != nil && r.gone != nil {
			r.gone()
		}
	case frameEvent:
		if f.Event == nil || f.Event.Validate() != nil {
			return errBadEvent
		}
		peer, err := hl.peer()
		if err != nil {
			return err
		}
		if f.Event.Kind != wire.KindAsk {
			hl.hub.o.Handler.Event(peer, *f.Event)
			return nil
		}
		if f.unknown {
			// It could change what is being asked.
			hl.reply(f.Event.Request.ID, wire.NoDecision)
			onScreen := *f.Event
			onScreen.Kind, onScreen.Request = wire.KindScreenWait, nil
			hl.hub.o.Handler.Event(peer, onScreen)
			return nil
		}
		return hl.ask(peer, *f.Event)
	}
	return nil
}

func (hl *hubLink) ask(peer engine.Peer, ev wire.Event) error {
	id := ev.Request.ID
	r := new(hubRequest)
	hl.openMu.Lock()
	_, repeated := hl.open[id]
	full := len(hl.open) >= maxOpen
	if !repeated && !full {
		hl.open[id] = r
	}
	hl.openMu.Unlock()
	switch {
	case repeated:
		return errRepeated
	case full:
		hl.reply(id, wire.NoDecision)
		return nil
	}
	// gone is only used by this goroutine, after Ask returned.
	r.gone = hl.hub.o.Handler.Ask(peer, ev, func(d wire.Decision) {
		if hl.takeOne(id, r) != nil {
			hl.reply(id, d)
		}
	})
	return nil
}

func (hl *hubLink) reply(id string, d wire.Decision) {
	hl.push(frame{T: frameReply, Reply: &wire.Reply{V: wire.Version, RequestID: id, Decision: d}})
}

// checkReply runs right before a frame is sent. A decision goes out only if
// the computer may still have its requests approved here.
func (hl *hubLink) checkReply(f *frame) {
	if f.Reply == nil || f.Reply.Decision == wire.NoDecision {
		return
	}
	if p, err := hl.peer(); err != nil || !p.MayApprove {
		f.Reply.Decision = wire.NoDecision
	}
}

// takeOne removes an open request and returns it, or nil if it has already
// ended. If want is not nil it has to be that very request.
func (hl *hubLink) takeOne(id string, want *hubRequest) *hubRequest {
	hl.openMu.Lock()
	defer hl.openMu.Unlock()
	r := hl.open[id]
	if r == nil || want != nil && r != want {
		return nil
	}
	delete(hl.open, id)
	return r
}

func (hl *hubLink) takeAll() map[string]*hubRequest {
	hl.openMu.Lock()
	defer hl.openMu.Unlock()
	open := hl.open
	hl.open = nil
	return open
}
