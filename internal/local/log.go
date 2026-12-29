package local

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

// SessionLog keeps a short history of session states in log/agentdeck.log. It
// can only take values that are safe to keep: never a prompt, a command, a
// full path or a full session id.
type SessionLog struct {
	mu   sync.Mutex
	path string
	max  int64
	file *os.File
	size int64
}

// LogEntry is one line of the log.
type LogEntry struct {
	At       time.Time
	Computer string // label of a paired computer, empty for this one
	Tool     wire.Tool
	Session  string // only the last 8 characters are written, Codex ids begin with the time
	Folder   string // only the last part is written
	State    engine.State
}

const maxLogSize = 1 << 20

var stateNames = map[engine.State]string{
	engine.StateNone:    "none",
	engine.StateIdle:    "idle",
	engine.StateWorking: "working",
	engine.StateAsking:  "asking",
	engine.StateScreen:  "screen",
	engine.StateDone:    "done",
	engine.StateError:   "error",
}

// OpenSessionLog opens the log in home, which it creates if needed.
func OpenSessionLog(home string) (*SessionLog, error) {
	folder := filepath.Join(home, "log")
	for _, dir := range []string{home, folder} {
		if err := EnsurePrivate(dir); err != nil {
			return nil, err
		}
	}
	l := &SessionLog{path: filepath.Join(folder, "agentdeck.log"), max: maxLogSize}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *SessionLog) open() error {
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open the log: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return fmt.Errorf("open the log: %w", err)
	}
	l.file, l.size = f, info.Size()
	return nil
}

// Write adds one line. When the file is full it becomes agentdeck.log.1,
// replacing the previous one, and a new file starts.
func (l *SessionLog) Write(e LogEntry) error {
	line := e.line()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return fmt.Errorf("write the log: %w", os.ErrClosed)
	}
	if l.size > 0 && l.size+int64(len(line)) > l.max {
		if err := l.rotate(); err != nil {
			return err
		}
	}
	n, err := l.file.WriteString(line)
	l.size += int64(n)
	if err != nil {
		return fmt.Errorf("write the log: %w", err)
	}
	return nil
}

func (l *SessionLog) rotate() error {
	l.file.Close() // Windows can't rename an open file
	l.file = nil
	renameErr := replaceFile(l.path, l.path+".1")
	if err := l.open(); err != nil {
		return err
	}
	if renameErr != nil {
		return fmt.Errorf("start a new log file: %w", renameErr)
	}
	return nil
}

// Close closes the file. Later writes fail.
func (l *SessionLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

func (e LogEntry) line() string {
	computer := e.Computer
	if computer == "" {
		computer = "this computer"
	}
	state, ok := stateNames[e.State]
	if !ok {
		state = "unknown"
	}
	folder := e.Folder[strings.LastIndexAny(e.Folder, `/\`)+1:]
	return strings.Join([]string{
		e.At.UTC().Format(time.RFC3339),
		printable(computer, 32),
		printable(string(e.Tool), 16),
		printable(lastPart(e.Session), 8),
		printable(folder, 64),
		state,
	}, "\t") + "\n"
}

// printable keeps a value from breaking the line or running on.
func printable(s string, limit int) string {
	out := make([]rune, 0, limit)
	for _, r := range s {
		if len(out) == limit {
			break
		}
		if !unicode.IsPrint(r) {
			r = '?'
		}
		out = append(out, r)
	}
	return string(out)
}

// lastPart returns the last 8 bytes of a session id.
func lastPart(id string) string { return id[max(0, len(id)-8):] }
