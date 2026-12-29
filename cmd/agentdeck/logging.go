package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxLog = 1 << 20

// logFile is companion.log. Once it is large it starts again and keeps one old
// copy, because the companion can run for months.
type logFile struct {
	mu   sync.Mutex
	path string
	max  int64
	file *os.File
	size int64
}

func openLog(home string) (*logFile, error) {
	l := &logFile{path: filepath.Join(home, "companion.log"), max: maxLog}
	return l, l.open()
}

func (l *logFile) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.file, l.size = f, info.Size()
	return nil
}

func (l *logFile) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil && l.size > 0 && l.size+int64(len(b)) > l.max {
		l.file.Close() // Windows can't rename an open file
		l.file = nil
		// If this fails, for example because a virus scanner has the file open,
		// the old one simply goes on.
		_ = os.Rename(l.path, l.path+".old")
	}
	if l.file == nil {
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n, err := l.file.Write(b)
	l.size += int64(n)
	return n, err
}

func (l *logFile) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}

// patient writes from a goroutine of its own and drops what it cannot keep up
// with. A classic Windows console holds up every program that writes to it
// while the user has text selected, and that must not stop the companion.
type patient struct {
	lines chan []byte
	done  chan struct{}
}

func newPatient(w io.Writer) *patient {
	p := &patient{lines: make(chan []byte, 256), done: make(chan struct{})}
	go func() {
		defer close(p.done)
		for line := range p.lines {
			if line == nil {
				return
			}
			_, _ = w.Write(line)
		}
	}()
	return p
}

func (p *patient) Write(b []byte) (int, error) {
	select {
	case p.lines <- append([]byte{}, b...):
	default:
	}
	return len(b), nil
}

// Close gives the last lines a moment to come out.
func (p *patient) Close() {
	select {
	case p.lines <- nil:
	default:
		return
	}
	select {
	case <-p.done:
	case <-time.After(500 * time.Millisecond):
	}
}

func newLog(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && len(groups) == 0 {
				a.Value = slog.StringValue(a.Value.Time().Format("2006-01-02 15:04:05"))
			}
			return a
		},
	}))
}
