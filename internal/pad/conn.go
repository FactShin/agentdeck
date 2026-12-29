package pad

import (
	"io"
	"sync"
	"time"
)

const (
	closeWait = time.Second            // a stuck driver may not hold up the rest
	byeWait   = 300 * time.Millisecond // to get the last message out
	maxIdle   = 100                    // reads in a row that return nothing
)

// line is one line from the port and the moment it was read.
type line struct {
	text []byte
	at   time.Time
}

// conn is one open port. It reads from the start, but writes nothing until
// startWriting is called.
type conn struct {
	port  Port
	lines chan line // closed when the port can no longer be read
	out   *outbox

	done    chan struct{} // closed by close
	written chan struct{} // closed when the writer has stopped
	once    sync.Once
}

func newConn(port Port) *conn {
	c := &conn{
		port:    port,
		lines:   make(chan line, 64),
		out:     newOutbox(),
		done:    make(chan struct{}),
		written: make(chan struct{}),
	}
	go c.read()
	return c
}

func (c *conn) read() {
	defer close(c.lines)
	var split splitter
	buf := make([]byte, 512)
	for idle := 0; idle < maxIdle; {
		n, err := c.port.Read(buf)
		now := time.Now()
		for _, text := range split.feed(buf[:n]) {
			select {
			case c.lines <- line{text, now}:
			case <-c.done:
				return
			}
		}
		if err != nil {
			return
		}
		if n > 0 {
			idle = 0
		} else {
			idle++
		}
	}
}

func (c *conn) startWriting() { go c.write() }

func (c *conn) write() {
	defer close(c.written)
	for {
		it, ok := c.out.next(time.Now())
		if !ok {
			select {
			case <-c.out.ready:
				continue
			case <-c.done:
				return
			}
		}
		err := writeAll(c.port, it.data)
		c.out.wrote()
		if err != nil {
			// Closing the port ends the reader too, which is how the
			// connection notices.
			c.close()
			return
		}
		if it.kind == kindBye {
			return
		}
	}
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

// goodbye sends one last message instead of whatever was waiting.
func (c *conn) goodbye(data []byte) {
	c.out.clear()
	c.out.put(kindBye, data, time.Now())
	select {
	case <-c.written:
	case <-time.After(byeWait):
	}
}

func (c *conn) close() {
	c.once.Do(func() {
		close(c.done)
		closed := make(chan struct{})
		go func() {
			c.port.Close()
			close(closed)
		}()
		select {
		case <-closed:
		case <-time.After(closeWait):
		}
	})
}

// splitter cuts a stream into lines. A line that is too long is dropped whole,
// so its tail can never be taken for a message.
type splitter struct {
	buf     []byte
	tooLong bool
}

func (s *splitter) feed(p []byte) [][]byte {
	var lines [][]byte
	for _, b := range p {
		switch {
		case b == '\n':
			if !s.tooLong && len(s.buf) > 0 {
				lines = append(lines, append([]byte(nil), s.buf...))
			}
			s.buf, s.tooLong = s.buf[:0], false
		case len(s.buf) >= maxLine-1:
			s.tooLong = true
		default:
			s.buf = append(s.buf, b)
		}
	}
	return lines
}
