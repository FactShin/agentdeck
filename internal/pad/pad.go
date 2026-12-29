// Package pad talks to the pad over its USB data port. docs/design.md holds the
// protocol.
package pad

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"agentdeck/internal/engine"
)

const (
	helloWait     = 2500 * time.Millisecond // how long candidate ports get to say hello
	rescanEvery   = time.Second
	tickEvery     = 250 * time.Millisecond
	stateEvery    = 700 * time.Millisecond // with the tick, about every 750 ms
	silenceLimit  = 3 * time.Second
	writeLimit    = 2 * time.Second
	helloLeftover = 1500 * time.Millisecond // a bit more than the pad's hello interval
)

// Port is an open connection that might lead to the pad.
type Port interface {
	io.ReadWriteCloser
	Name() string
}

// Finder opens every port that could be the pad's. It may return ports and an
// error together. The error should tell the user what to do.
type Finder func(ctx context.Context) ([]Port, error)

// Colors are the light colors as "rrggbb". A # in front is allowed.
type Colors struct{ Idle, Working, Waiting, Done, Error string }

// Options configure a Pad. OnEvent is called from one goroutine at a time. It
// must return quickly and may call any method of Pad.
type Options struct {
	Finder  Finder
	Colors  Colors
	OnEvent func(Event)
}

// Status describes the connection for the user. Port may contain the pad's
// serial number on some systems, so do not log it.
type Status struct {
	Connected bool
	Port      string
	Firmware  string
	HasScreen bool
	Locked    bool
	Simulated bool
	Gaps      int    // times that input went missing on this connection
	Problem   string // why there is no pad and what to do, empty when connected
}

// Pad keeps a connection to the pad for as long as Run runs.
type Pad struct {
	opts   Options
	colors paletteMsg

	mu     sync.Mutex
	view   engine.View
	link   *link // nil when there is nobody to send to
	status Status
}

// New checks the options.
func New(o Options) (*Pad, error) {
	if o.Finder == nil || o.OnEvent == nil {
		return nil, errors.New("pad: Finder and OnEvent are required")
	}
	p := &Pad{opts: o, colors: paletteMsg{T: "pal"}}
	p.setProblem(errNoPad)
	for _, c := range []struct {
		name, value string
		to          *string
	}{
		{"idle", o.Colors.Idle, &p.colors.Idle},
		{"working", o.Colors.Working, &p.colors.Working},
		{"waiting", o.Colors.Waiting, &p.colors.Waiting},
		{"done", o.Colors.Done, &p.colors.Done},
		{"error", o.Colors.Error, &p.colors.Error},
	} {
		hex, err := hexColor(c.value)
		if err != nil {
			return nil, fmt.Errorf("color %q: %w", c.name, err)
		}
		*c.to = hex
	}
	return p, nil
}

func hexColor(s string) (string, error) {
	digits := strings.ToLower(strings.TrimPrefix(s, "#"))
	if len(digits) != 6 || strings.Trim(digits, "0123456789abcdef") != "" {
		return "", fmt.Errorf("%q is not a color, write it like #ff8c00", s)
	}
	return digits, nil
}

// Run looks for the pad and serves it until ctx ends. When it returns, the pad
// has been told and the port is closed.
func (p *Pad) Run(ctx context.Context) {
	for ctx.Err() == nil {
		c, h, err := p.find(ctx)
		if err == nil {
			err = p.serve(ctx, c, h)
			c.close()
		}
		if ctx.Err() != nil {
			err = errStopping
		}
		p.setProblem(err)

		select {
		case <-ctx.Done():
		case <-time.After(rescanEvery):
		}
	}
}

// serve keeps one port going, across restarts of the pad behind it. It always
// returns the reason it stopped.
func (p *Pad) serve(ctx context.Context, c *conn, h hello) error {
	c.startWriting()
	for nonce := ""; ; {
		l := newLink(p, c, h, nonce)
		nonce = l.nonce
		again, err := l.run(ctx)
		if err == nil {
			p.drop(l, errRestart)
			h = again
			continue
		}
		p.drop(l, err)
		return err
	}
}

// drop forgets a finished connection.
func (p *Pad) drop(l *link, reason error) {
	p.mu.Lock()
	p.link = nil
	p.mu.Unlock()
	p.setProblem(reason)
	if l.live {
		p.opts.OnEvent(Disconnected{})
	}
}

func (p *Pad) setProblem(reason error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = Status{Problem: sentence(reason.Error())}
}

// sentence turns an error into text for the user.
func sentence(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// SetView shows v on the pad now, and again whenever a pad connects. Call it
// after every change, even one that is taken back at once, because Shown is only
// reported again for a request that came up again.
func (p *Pad) SetView(v engine.View) {
	if v.Showing != nil {
		showing := *v.Showing
		v.Showing = &showing
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.view = v
	if p.link != nil {
		p.link.publish(time.Now(), false)
	}
}

// SendKeys makes the pad press USB keyboard codes together. With hold set it
// keeps them down until control is released. Without a pad, or if the pad does
// not take the message at once, nothing is typed.
func (p *Pad) SendKeys(codes []byte, hold bool, control string) {
	if len(codes) == 0 {
		return
	}
	m := keyMsg{T: "key", E: "tap"}
	for _, c := range codes {
		m.Codes = append(m.Codes, int(c))
	}
	if hold {
		m.E, m.Control = "hold", control
	}
	p.send(func(nonce string) any { m.N = nonce; return m })
}

// ReleaseKeys makes the pad let go of the keys it holds for a control.
func (p *Pad) ReleaseKeys(control string) {
	p.send(func(nonce string) any { return keyMsg{T: "key", N: nonce, E: "release", Control: control} })
}

// Nope blinks key 1 to 6, or every key for 0, because a press did nothing.
func (p *Pad) Nope(key int) {
	if key < 0 || key > engine.Keys {
		return
	}
	p.send(func(nonce string) any { return nopeMsg{T: "nope", N: nonce, Key: key} })
}

func (p *Pad) send(build func(nonce string) any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.link == nil || !p.link.live {
		return
	}
	if data, err := encode(build(p.link.nonce)); err == nil {
		p.link.conn.out.put(kindFresh, data, time.Now())
	}
}

// Status returns the state of the connection.
func (p *Pad) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}
