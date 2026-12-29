package pad

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func drain(o *outbox, now time.Time) string {
	out := ""
	for {
		it, ok := o.next(now)
		if !ok {
			return out
		}
		out += string(it.data) + " "
	}
}

func TestOutboxKeepsNewestState(t *testing.T) {
	now := time.Now()
	o := newOutbox()
	o.put(kindOnce, []byte("welcome"), now)
	o.put(kindState, []byte("st1"), now)
	o.put(kindScreen, []byte("txt1"), now)
	o.put(kindFresh, []byte("key"), now)
	o.put(kindState, []byte("st2"), now)
	o.put(kindScreen, []byte("txt2"), now)
	if got, want := drain(o, now), "welcome key st2 txt2 "; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
}

func TestOutboxForgetsLateKeys(t *testing.T) {
	now := time.Now()
	o := newOutbox()
	o.put(kindFresh, []byte("late"), now.Add(-maxWait-time.Millisecond))
	o.put(kindFresh, []byte("key"), now)
	if got, want := drain(o, now), "key "; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
}

func TestOutboxIsBounded(t *testing.T) {
	now := time.Now()
	o := newOutbox()
	for range 500 {
		o.put(kindFresh, []byte("key"), now)
		o.put(kindState, []byte("st"), now)
		o.put(kindScreen, []byte("txt"), now)
	}
	if got, want := len(o.items), maxFresh+2; got != want {
		t.Errorf("%d items are waiting, want %d", got, want)
	}
}

type shortWriter struct {
	bytes.Buffer
	limit int
}

func (w *shortWriter) Write(p []byte) (int, error) { return w.Buffer.Write(p[:min(len(p), w.limit)]) }

func TestWriteAll(t *testing.T) {
	w := &shortWriter{limit: 3}
	if err := writeAll(w, []byte("0123456789")); err != nil || w.String() != "0123456789" {
		t.Errorf("wrote %q, %v", w.String(), err)
	}
	if err := writeAll(&shortWriter{}, []byte("x")); err == nil {
		t.Error("no error from a port that takes nothing")
	}
}

func TestReaderGivesUpOnAnEmptyPort(t *testing.T) {
	c := newConn(emptyPort{})
	select {
	case _, open := <-c.lines:
		if open {
			t.Error("a line came out of nothing")
		}
	case <-time.After(5 * time.Second):
		t.Error("the reader never stops")
	}
	c.close()
}

type emptyPort struct{}

func (emptyPort) Name() string              { return "COM9" }
func (emptyPort) Read([]byte) (int, error)  { return 0, nil }
func (emptyPort) Write([]byte) (int, error) { return 0, errors.New("closed") }
func (emptyPort) Close() error              { return nil }
