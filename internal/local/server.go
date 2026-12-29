package local

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"agentdeck/internal/wire"
)

// Handler receives what hooks send. Its methods are called from many
// goroutines at once and must return quickly, because Serve waits for them
// when it stops.
type Handler interface {
	Event(ev wire.Event)
	// Ask receives a permission request. The first call of answer goes to the
	// hook; answer never blocks and later calls do nothing. The returned gone
	// is called once if the connection ends without an answer, either because
	// the hook went away or because Serve is stopping. gone may be nil.
	Ask(ev wire.Event, answer func(wire.Decision)) (gone func())
	// Status returns something that encodes to JSON without private text.
	Status() any
	// Stop asks the companion to end. It must not wait for that.
	Stop()
}

const (
	maxConnections = 256
	lineTime       = 2 * time.Second // to receive the whole line
	replyTime      = 2 * time.Second // to send the reply
	acceptPause    = 100 * time.Millisecond
	maxAcceptFails = 50 // in a row
)

// statusLine asks the companion about itself or tells it to stop, over the same socket.
type statusLine struct {
	V  int    `json:"v"`
	Op string `json:"op"`
}

const (
	statusOp = "status"
	stopOp   = "stop"
)

type server struct {
	handler  Handler
	slots    chan struct{} // one per open connection
	lineTime time.Duration
}

func newServer(h Handler) *server {
	return &server{handler: h, slots: make(chan struct{}, maxConnections), lineTime: lineTime}
}

// Serve listens for hooks in home until ctx ends, and then returns nil. It
// returns ErrAlreadyRunning if another companion uses the same folder. A
// request that is still open when it stops gets "no decision".
func Serve(ctx context.Context, home string, h Handler) error {
	return newServer(h).run(ctx, home)
}

func (s *server) run(ctx context.Context, home string) error {
	path, err := SocketPath(home)
	if err != nil {
		return err
	}
	if err := EnsurePrivate(home); err != nil {
		return err
	}
	folder := filepath.Dir(path)
	if err := EnsurePrivate(folder); err != nil {
		return err
	}
	lock, err := takeLock(filepath.Join(folder, "agentdeck.lock"))
	if err != nil {
		return err
	}
	defer lock.Close()

	// Holding the lock means that a socket still there was left by a crash.
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the old socket: %w", err)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("listen for hooks: %w", err)
	}
	return s.accept(ctx, listener)
}

func (s *server) accept(ctx context.Context, listener net.Listener) error {
	var open sync.WaitGroup
	defer open.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer listener.Close()
	context.AfterFunc(ctx, func() { listener.Close() })

	fails := 0
	for {
		conn, err := listener.Accept()
		if ctx.Err() != nil {
			if err == nil {
				conn.Close()
			}
			return nil
		}
		if err != nil {
			// Running out of file handles, for example, can pass.
			if fails++; fails == maxAcceptFails {
				return fmt.Errorf("listen for hooks: %w", err)
			}
			time.Sleep(acceptPause)
			continue
		}
		fails = 0
		select {
		case s.slots <- struct{}{}:
			open.Go(func() {
				defer func() { <-s.slots }()
				defer conn.Close()
				s.serve(ctx, conn)
			})
		default:
			conn.Close() // the hook takes that as no decision
		}
	}
}

// serve handles one connection. A line that is not right in every way is
// dropped without a reply, which the hook takes as no decision.
func (s *server) serve(ctx context.Context, conn net.Conn) {
	line, extra, err := s.readLine(ctx, conn)
	if err != nil {
		return
	}
	var control statusLine
	if json.Unmarshal(line, &control) != nil {
		return
	}
	if control.Op != "" {
		if control.V != wire.Version {
			return
		}
		switch control.Op {
		case statusOp:
			send(conn, s.handler.Status())
		case stopOp:
			send(conn, struct{}{})
			s.handler.Stop()
		}
		return
	}
	ev, err := decodeEvent(line)
	switch {
	case err != nil:
	case ev.Kind != wire.KindAsk:
		s.handler.Event(ev)
	case !extra:
		s.ask(ctx, conn, ev)
	}
}

// readLine returns the first line. extra is true if more came after it.
func (s *server) readLine(ctx context.Context, conn net.Conn) (line []byte, extra bool, err error) {
	if err := conn.SetReadDeadline(time.Now().Add(s.lineTime)); err != nil {
		return nil, false, err
	}
	stop := interruptReads(ctx, conn)
	defer stop()
	r := bufio.NewReader(io.LimitReader(conn, wire.MaxLine))
	line, err = r.ReadBytes('\n')
	return line, r.Buffered() > 0, err
}

// interruptReads makes a read on conn fail as soon as ctx ends.
func interruptReads(ctx context.Context, conn net.Conn) (stop func() bool) {
	return context.AfterFunc(ctx, func() { conn.SetReadDeadline(time.Now()) })
}

func decodeEvent(line []byte) (wire.Event, error) {
	var ev wire.Event
	if err := json.Unmarshal(line, &ev); err != nil {
		return ev, err
	}
	if err := ev.Validate(); err != nil {
		return ev, err
	}
	if ev.Kind == wire.KindAsk {
		// A field this version does not know could change what is being
		// asked, so the answer has to be given on the screen.
		strict := json.NewDecoder(bytes.NewReader(line))
		strict.DisallowUnknownFields()
		if err := strict.Decode(&wire.Event{}); err != nil {
			return ev, err
		}
	}
	return ev, nil
}

// ask keeps the connection open until the handler answers or the hook leaves,
// whichever is first. Only one of the two can happen.
func (s *server) ask(ctx context.Context, conn net.Conn, ev wire.Event) {
	if conn.SetReadDeadline(time.Time{}) != nil {
		return
	}
	stop := interruptReads(ctx, conn)
	defer stop()

	var settled atomic.Bool
	decided := make(chan wire.Decision, 1)
	gone := s.handler.Ask(ev, func(d wire.Decision) {
		if settled.CompareAndSwap(false, true) {
			decided <- d
		}
	})

	// The hook sends nothing more, so a read only returns when the hook is
	// gone, breaks the rules, or ctx ends.
	left := make(chan struct{})
	go func() {
		defer close(left)
		conn.Read(make([]byte, 1))
	}()

	decision := wire.NoDecision
	select {
	case decision = <-decided:
	case <-left:
		if !settled.CompareAndSwap(false, true) {
			decision = <-decided
		} else if gone != nil {
			gone()
		}
	}
	send(conn, wire.Reply{V: wire.Version, RequestID: ev.Request.ID, Decision: decision})
	conn.Close()
	<-left
}

// send writes v as one line. If that fails the hook sees the connection close
// without a reply, which is no decision.
func send(conn net.Conn, v any) {
	line, err := wire.Encode(v)
	if err != nil {
		return
	}
	if conn.SetWriteDeadline(time.Now().Add(replyTime)) == nil {
		conn.Write(line)
	}
}
