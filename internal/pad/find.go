package pad

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// These are shown to the user.
var (
	errNoPad    = errors.New("no pad found. Plug it in. If it is plugged in, try another USB cable, because some only carry power")
	errNoHello  = errors.New("a board is plugged in, but the agentdeck firmware does not answer on it. Copy the firmware to the board, then unplug it and plug it in again")
	errUnplug   = errors.New("the pad was unplugged. Plug it in again")
	errSilent   = errors.New("the pad stopped answering. If it stays like this, unplug it and plug it in again")
	errStuck    = errors.New("the pad stopped listening. If it stays like this, unplug it and plug it in again")
	errRestart  = errors.New("the pad is starting again")
	errStopping = errors.New("agentdeck is closing")
)

// find opens the candidate ports, waits for one to say hello and closes the
// others. It sends nothing, because a port may be a CircuitPython console, and
// there a stray byte can stop the firmware.
func (p *Pad) find(ctx context.Context) (*conn, hello, error) {
	ports, openErr := p.opts.Finder(ctx)
	if len(ports) == 0 {
		if openErr == nil {
			openErr = errNoPad
		}
		return nil, hello{}, openErr
	}

	ctx, cancel := context.WithTimeout(ctx, helloWait)
	defer cancel()

	type answer struct {
		conn  *conn
		hello hello
		err   error
	}
	answers := make(chan answer, len(ports))
	conns := make([]*conn, len(ports))
	for i, port := range ports {
		conns[i] = newConn(port)
		go func() {
			h, err := conns[i].waitHello(ctx)
			answers <- answer{conns[i], h, err}
		}()
	}

	var found *answer
	reason := openErr
	for range conns {
		a := <-answers
		switch {
		case a.err == nil && found == nil:
			found = &a
			cancel()
		case errors.Is(a.err, errProtocol), reason == nil:
			reason = a.err
		}
	}

	var closing sync.WaitGroup
	for _, c := range conns {
		if found == nil || c != found.conn {
			closing.Go(c.close)
		}
	}
	closing.Wait()
	if found == nil {
		return nil, hello{}, reason
	}
	return found.conn, found.hello, nil
}

// waitHello reads until the pad says hello, and leaves the lines after it.
func (c *conn) waitHello(ctx context.Context) (hello, error) {
	for {
		select {
		case <-ctx.Done():
			return hello{}, errNoHello
		case in, ok := <-c.lines:
			if !ok {
				return hello{}, errNoHello
			}
			var m message
			if json.Unmarshal(in.text, &m) != nil {
				continue
			}
			if h, ok, err := readHello(m); ok {
				return h, err
			}
		}
	}
}

// overdue reports whether more than the allowed silence lies between two
// moments.
func overdue(heard, now time.Time) bool { return now.Sub(heard) > silenceLimit }
