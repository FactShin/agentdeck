package desktop

import "sync"

// callQueue runs functions one after another on a goroutine of its own. The
// window thread uses it for callbacks, so a slow callback cannot freeze the
// window and a callback may call back into the card.
type callQueue struct {
	mu     sync.Mutex
	wake   *sync.Cond
	calls  []func()
	closed bool
}

func newCallQueue() *callQueue {
	q := &callQueue{}
	q.wake = sync.NewCond(&q.mu)
	go q.run()
	return q
}

func (q *callQueue) add(f func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.calls = append(q.calls, f)
	q.wake.Signal()
}

// close lets the calls already added finish and then ends the goroutine.
func (q *callQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	q.wake.Signal()
}

func (q *callQueue) run() {
	for {
		q.mu.Lock()
		for len(q.calls) == 0 && !q.closed {
			q.wake.Wait()
		}
		if len(q.calls) == 0 {
			q.mu.Unlock()
			return
		}
		f := q.calls[0]
		q.calls = q.calls[1:]
		q.mu.Unlock()
		f()
	}
}
