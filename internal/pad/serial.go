package pad

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Every CircuitPython board with a Pico 2 has these, so they only narrow the
// search. The hello decides.
const (
	usbVendor  = "2E8A"
	usbProduct = "000B"
)

const (
	quietTries = 3
	quietRest  = 10 * time.Second
)

// serialFinder opens the USB ports that could be the pad's. A port that said
// nothing several times in a row is left alone for a while, because it may
// belong to another board that its owner wants to use.
type serialFinder struct {
	list func() ([]string, error)
	open func(name string) (Port, error)

	mu    sync.Mutex
	quiet map[string]*quietPort
}

type quietPort struct {
	times int
	until time.Time
}

func newSerialFinder(list func() ([]string, error), open func(string) (Port, error)) *serialFinder {
	return &serialFinder{list: list, open: open, quiet: map[string]*quietPort{}}
}

func (f *serialFinder) find(ctx context.Context) ([]Port, error) {
	names, err := f.list()
	if err != nil {
		return nil, err
	}
	var ports []Port
	var firstErr error
	for _, name := range f.awake(names) {
		if ctx.Err() != nil {
			break
		}
		port, err := f.open(name)
		if err == nil {
			ports = append(ports, &trackedPort{Port: port, finder: f})
		} else if firstErr == nil {
			firstErr = err
		}
	}
	if len(ports) == 0 && firstErr == nil && len(names) > 0 {
		return nil, errNoHello // all of them are being left alone
	}
	return ports, firstErr
}

// awake drops the ports that are being left alone and forgets those that are
// gone, so a pad that is plugged in again is tried at once.
func (f *serialFinder) awake(names []string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	present := map[string]bool{}
	var out []string
	for _, name := range names {
		present[name] = true
		if q := f.quiet[name]; q == nil || !time.Now().Before(q.until) {
			out = append(out, name)
		}
	}
	for name := range f.quiet {
		if !present[name] {
			delete(f.quiet, name)
		}
	}
	return out
}

func (f *serialFinder) closed(name string, used bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if used {
		delete(f.quiet, name)
		return
	}
	q := f.quiet[name]
	if q == nil {
		q = &quietPort{}
		f.quiet[name] = q
	}
	if q.times++; q.times >= quietTries {
		q.until = time.Now().Add(quietRest)
	}
}

// trackedPort remembers whether anything was written, which only happens after
// a valid hello.
type trackedPort struct {
	Port
	finder *serialFinder
	used   atomic.Bool
}

func (t *trackedPort) Write(b []byte) (int, error) {
	t.used.Store(true)
	return t.Port.Write(b)
}

func (t *trackedPort) Close() error {
	t.finder.closed(t.Name(), t.used.Load())
	return t.Port.Close()
}
