package pad

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

var testColors = Colors{Idle: "ffffff", Working: "#0050FF", Waiting: "#ff8c00", Done: "#00c83c", Error: "#ff0000"}

// pipePort is the companion's end of a pipe. It counts what is written to it.
type pipePort struct {
	net.Conn
	name  string
	wrote atomic.Int64
}

func (p *pipePort) Name() string { return p.name }

func (p *pipePort) Write(b []byte) (int, error) {
	p.wrote.Add(int64(len(b)))
	return p.Conn.Write(b)
}

// device plays the pad's end.
type device struct {
	t    *testing.T
	conn net.Conn
	port *pipePort
	got  chan map[string]any // everything the companion sent, closed at the end
}

func newDevice(t *testing.T, name string) *device {
	near, far := net.Pipe()
	d := &device{t: t, conn: far, port: &pipePort{Conn: near, name: name}, got: make(chan map[string]any, 4096)}
	t.Cleanup(func() { far.Close() })
	return d
}

// listen collects messages. A device that never calls it does not read.
func (d *device) listen() *device {
	go func() {
		defer close(d.got)
		lines := bufio.NewScanner(d.conn)
		for lines.Scan() {
			if len(lines.Bytes())+1 > maxLine {
				d.t.Errorf("message of %d bytes: %s", len(lines.Bytes())+1, lines.Text())
			}
			for _, b := range lines.Bytes() {
				if b < ' ' || b > '~' {
					d.t.Errorf("message is not plain ASCII: %q", lines.Text())
				}
			}
			var m map[string]any
			if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
				d.t.Errorf("unreadable message %q: %v", lines.Text(), err)
			}
			d.got <- m
		}
	}()
	return d
}

func (d *device) raw(s string) {
	d.t.Helper()
	d.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := d.conn.Write([]byte(s)); err != nil {
		d.t.Fatalf("the companion did not read %q: %v", s, err)
	}
}

func (d *device) say(format string, args ...any) {
	d.t.Helper()
	d.raw(fmt.Sprintf(format, args...) + "\n")
}

func (d *device) hello(boot string) {
	d.t.Helper()
	d.say(`{"t":"hello","p":1,"boot":%q,"fw":"0.1.0","screen":0,"locked":0}`, boot)
}

// next waits for a message of one type and skips the others.
func (d *device) next(typ string) map[string]any {
	d.t.Helper()
	limit := time.After(10 * time.Second)
	for {
		select {
		case m, ok := <-d.got:
			if !ok {
				d.t.Fatalf("the port closed before a %q message", typ)
			}
			if m["t"] == typ {
				return m
			}
		case <-limit:
			d.t.Fatalf("no %q message", typ)
		}
	}
}

// join says hello and proves it got the welcome. It returns the nonce.
func (d *device) join(boot string) string {
	d.t.Helper()
	d.hello(boot)
	n := d.next("welcome")["n"].(string)
	d.say(`{"t":"hb","n":%q}`, n)
	return n
}

func (d *device) input(n string, seq int, control, kind string) {
	d.t.Helper()
	d.say(`{"t":"in","n":%q,"s":%d,"c":%q,"e":%q,"r":"7be1","age":3}`, n, seq, control, kind)
}

// rig runs a Pad against a fixed list of devices per scan. The last entry is
// used again for every later scan.
type rig struct {
	t      *testing.T
	pad    *Pad
	stop   context.CancelFunc
	ended  chan struct{}
	mu     sync.Mutex
	events []Event
	scans  int
}

func start(t *testing.T, scans ...[]*device) *rig {
	t.Helper()
	r := &rig{t: t, ended: make(chan struct{})}
	p, err := New(Options{
		Colors: testColors,
		Finder: func(context.Context) ([]Port, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.scans++
			if r.scans > len(scans) {
				return nil, nil
			}
			var ports []Port
			for _, d := range scans[r.scans-1] {
				ports = append(ports, d.port)
			}
			return ports, nil
		},
		OnEvent: func(e Event) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.events = append(r.events, e)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	r.pad = p
	ctx, cancel := context.WithCancel(t.Context())
	r.stop = cancel
	go func() {
		defer close(r.ended)
		p.Run(ctx)
	}()
	return r
}

// take returns the events since the last call, once everything has settled.
func (r *rig) take() []Event {
	synctest.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.events
	r.events = nil
	return out
}

// inputs returns the controls among the events since the last call.
func (r *rig) inputs() string {
	out := ""
	for _, e := range r.take() {
		switch e := e.(type) {
		case Input:
			out += fmt.Sprintf("%s-%s ", e.Control, e.Kind)
		case InputLost:
			out += "lost "
		}
	}
	return out
}

func (r *rig) finish() {
	r.stop()
	<-r.ended
}

// inBubble runs f with a fake clock. Leaked goroutines fail the test.
func inBubble(t *testing.T, f func(t *testing.T)) {
	t.Helper()
	synctest.Test(t, f)
}

func asking(tag, tool, detail string, deadline time.Time) engine.View {
	v := engine.View{Selected: 3, Showing: &engine.Showing{
		Session: engine.SessionInfo{
			Ref:    engine.SessionRef{Tool: wire.Claude, ID: "00000000-0000-4000-8000-000000000001"},
			Folder: "web-shop",
		},
		State:    engine.StateAsking,
		Tag:      tag,
		Request:  wire.Request{ToolName: tool, Detail: detail, Answerable: true},
		Deadline: deadline,
	}}
	v.Keys[0] = engine.KeyView{State: engine.StateIdle, Tool: wire.Claude}
	v.Keys[1] = engine.KeyView{State: engine.StateWorking, Tool: wire.Codex}
	v.Keys[2] = engine.KeyView{State: engine.StateAsking, Tool: wire.Claude}
	return v
}
