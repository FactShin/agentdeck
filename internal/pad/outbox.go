package pad

import (
	"sync"
	"time"
)

type kind int

const (
	kindOnce   kind = iota // sent in order, never dropped
	kindState              // only the newest is worth sending
	kindScreen             // only the newest is worth sending
	kindFresh              // worthless once it is late
	kindBye
)

const (
	maxFresh = 16
	// A key typed late could land in another window.
	maxWait = 500 * time.Millisecond
)

type item struct {
	kind   kind
	data   []byte
	queued time.Time
}

// outbox holds what still has to be written. Its size is limited by the kinds
// of message in it, and adding to it never blocks.
type outbox struct {
	ready chan struct{} // holds a token after something was added

	mu    sync.Mutex
	items []item
	busy  time.Time // when the write in progress began, zero if there is none
}

func newOutbox() *outbox { return &outbox{ready: make(chan struct{}, 1)} }

func (o *outbox) put(k kind, data []byte, now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	switch k {
	case kindState, kindScreen:
		for i, it := range o.items {
			if it.kind == k {
				o.items = append(o.items[:i], o.items[i+1:]...)
				break
			}
		}
	case kindFresh:
		fresh := 0
		for _, it := range o.items {
			if it.kind == kindFresh {
				fresh++
			}
		}
		if fresh >= maxFresh {
			return
		}
	}
	o.items = append(o.items, item{k, data, now})
	select {
	case o.ready <- struct{}{}:
	default:
	}
}

// next takes the oldest item that is still worth sending.
func (o *outbox) next(now time.Time) (item, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for len(o.items) > 0 {
		it := o.items[0]
		o.items = o.items[1:]
		if it.kind == kindFresh && now.Sub(it.queued) > maxWait {
			continue
		}
		o.busy = now
		return it, true
	}
	return item{}, false
}

func (o *outbox) wrote() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.busy = time.Time{}
}

// stuck reports how long the write in progress has been going on.
func (o *outbox) stuck(now time.Time) time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.busy.IsZero() {
		return 0
	}
	return now.Sub(o.busy)
}

func (o *outbox) clear() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.items = nil
}
