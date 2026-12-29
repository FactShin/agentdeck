// Package tailnet links the computer that has the pad, the hub, with the other
// computers that run agents, the satellites. docs/design.md, section Other
// computers, holds the rules.
//
// Both sides use TLS 1.3 and accept only the exact certificate they paired
// with. Everything that goes wrong ends in no decision.
//
// The errors and log lines of this package never hold an address.
package tailnet

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net"
	"time"
)

const (
	maxOpen     = 32 // requests open at once per satellite
	maxSessions = 64 // sessions a satellite remembers for the next connection
)

// WriteFunc stores a private file. It must replace the file in one step and
// leave it readable by the current user only.
type WriteFunc func(path string, data []byte) error

// timing holds every wait in the package, so tests can shorten them.
type timing struct {
	ping     time.Duration // between pings
	silence  time.Duration // a link with no message for this long is lost
	connect  time.Duration // to connect and prove who is calling
	retryMin time.Duration // before a satellite connects again
	retryMax time.Duration
	listen   time.Duration // between checks of this computer's address
	alive    time.Duration // between checks of the agents' processes
}

func (t timing) orDefault() timing {
	if t != (timing{}) {
		return t
	}
	return timing{
		ping:     time.Second,
		silence:  5 * time.Second,
		connect:  5 * time.Second,
		retryMin: time.Second,
		retryMax: 15 * time.Second,
		listen:   5 * time.Second,
		alive:    10 * time.Second,
	}
}

// sleep waits for d or until ctx is done.
func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// spread varies a delay so that computers do not all call at the same moment.
func spread(d time.Duration) time.Duration {
	return d*3/4 + rand.N(d/2+1)
}

// withoutAddr drops the addresses the net package puts in its errors.
func withoutAddr(err error) error {
	var op *net.OpError
	if errors.As(err, &op) {
		return op.Err
	}
	return err
}

// reporter logs a repeating problem once instead of on every try.
type reporter struct {
	log  *slog.Logger
	last string
}

func (r *reporter) problem(what string, err error) {
	if msg := err.Error(); msg != r.last {
		r.last = msg
		r.log.Warn(what, "reason", msg)
	}
}

func (r *reporter) solved() { r.last = "" }

func orDiscard(l *slog.Logger) *slog.Logger {
	if l == nil {
		return slog.New(slog.DiscardHandler)
	}
	return l
}
