package tailnet

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"

	"agentdeck/internal/wire"
)

const (
	maxFrame = wire.MaxLine + 1<<10 // an event, and the frame around it
	maxQueue = 256                  // frames waiting to be sent
)

// Frame types. Unknown ones are ignored.
const (
	frameHello   = "hello"   // satellite: start working, V is set
	frameWelcome = "welcome" // hub: the answer to hello
	framePair    = "pair"    // satellite: Proof and V are set
	framePaired  = "paired"  // hub: Name is what it calls the satellite
	frameRefused = "refused" // hub: Reason is set, and the connection ends
	frameEvent   = "event"   // satellite: Event is set
	frameGone    = "gone"    // satellite: request ID no longer waits
	frameReply   = "reply"   // hub: Reply is set
	framePing    = "ping"    // both
)

// Reasons to refuse a connection.
const (
	refusedVersion   = "version"
	refusedCode      = "code"
	refusedNotPaired = "not_paired"
)

// frame is one JSON line between a hub and a satellite.
type frame struct {
	T      string      `json:"t"`
	V      int         `json:"v,omitempty"`
	Proof  []byte      `json:"proof,omitempty"`
	Name   string      `json:"name,omitempty"`
	Reason string      `json:"reason,omitempty"`
	Event  *wire.Event `json:"event,omitempty"`
	Reply  *wire.Reply `json:"reply,omitempty"`
	ID     string      `json:"id,omitempty"`

	// unknown is set for a request or a reply with a field that this version
	// does not know. It must not lead to a decision.
	unknown bool
}

// link is one connection after the TLS handshake. One goroutine reads from it.
// Until pump runs that same goroutine may also write.
type link struct {
	raw  net.Conn
	conn *tls.Conn
	r    *bufio.Reader
	t    timing

	// Set before pump runs, and called on its goroutine.
	beforeWrite func(*frame)
	stillValid  func() bool // asked with every ping

	mu     sync.Mutex
	queue  []frame
	wake   chan struct{} // holds one value while the queue is not empty
	done   chan struct{} // closed by close
	closed bool
}

// newLink runs the handshake. The caller closes raw if it fails.
func newLink(ctx context.Context, raw net.Conn, conn *tls.Conn, t timing) (*link, error) {
	if err := raw.SetDeadline(time.Now().Add(t.connect)); err != nil {
		return nil, err
	}
	if err := conn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	return &link{
		raw: raw, conn: conn, t: t,
		r:    bufio.NewReaderSize(conn, maxFrame),
		wake: make(chan struct{}, 1),
		done: make(chan struct{}),
	}, nil
}

// peerFingerprint identifies the certificate the other side proved to hold.
func (l *link) peerFingerprint() string { return peerFingerprint(l.conn.ConnectionState()) }

// binding ties a pairing proof to both certificates and to this connection.
func (l *link) binding(hub, satellite string) ([]byte, error) {
	state := l.conn.ConnectionState()
	unique, err := state.ExportKeyingMaterial("EXPORTER-agentdeck-pairing", nil, 32)
	if err != nil {
		return nil, err
	}
	return append([]byte("agentdeck pairing\n"+hub+"\n"+satellite+"\n"), unique...), nil
}

// read returns the next frame. Any error means the link is lost: silence, a
// line that is too long, or one that is not a frame.
func (l *link) read() (frame, error) {
	if err := l.conn.SetReadDeadline(time.Now().Add(l.t.silence)); err != nil {
		return frame{}, err
	}
	line, err := l.r.ReadSlice('\n')
	if err != nil {
		return frame{}, err
	}
	var f frame
	if err := json.Unmarshal(line, &f); err != nil {
		return frame{}, errors.New("unreadable message")
	}
	if f.Reply != nil || f.Event != nil && f.Event.Kind == wire.KindAsk {
		strict := json.NewDecoder(bytes.NewReader(line))
		strict.DisallowUnknownFields()
		f.unknown = strict.Decode(&frame{}) != nil
	}
	return f, nil
}

func (l *link) write(f frame) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if len(b) >= maxFrame {
		return errors.New("message too long")
	}
	if err := l.conn.SetWriteDeadline(time.Now().Add(l.t.silence)); err != nil {
		return err
	}
	_, err = l.conn.Write(append(b, '\n'))
	return err
}

// push queues a frame without waiting. A link that cannot keep up is closed,
// because a lost frame would leave the two sides with different ideas of what
// is open.
func (l *link) push(f frame) {
	l.mu.Lock()
	full := len(l.queue) >= maxQueue
	if !full && !l.closed {
		l.queue = append(l.queue, f)
	}
	l.mu.Unlock()
	if full {
		l.close()
		return
	}
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *link) take() []frame {
	l.mu.Lock()
	defer l.mu.Unlock()
	q := l.queue
	l.queue = nil
	return q
}

// pump sends queued frames and pings until the link closes, and closes it when
// sending fails or it is no longer valid.
func (l *link) pump() {
	defer l.close()
	ping := time.NewTicker(l.t.ping)
	defer ping.Stop()
	for {
		select {
		case <-l.done:
			return
		case <-l.wake:
		case <-ping.C:
			if !l.stillValid() {
				return
			}
			l.push(frame{T: framePing})
		}
		for _, f := range l.take() {
			if l.beforeWrite != nil {
				l.beforeWrite(&f)
			}
			if l.write(f) != nil {
				return
			}
		}
	}
}

// close ends the link at once and can be called more than once. It closes the
// socket below TLS, because saying goodbye first could block.
func (l *link) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		l.closed = true
		l.queue = nil
		close(l.done)
		l.raw.Close()
	}
}
