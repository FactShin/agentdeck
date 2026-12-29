package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/local"
)

// sessionFiles keeps the session list across restarts, so a session gets its
// old key back, and writes the session log.
type sessionFiles struct {
	path    string
	log     *local.SessionLog
	saved   []byte
	problem string // why the last save failed
	states  map[engine.SessionRef]engine.State
}

func openSessionFiles(home string) (sessionFiles, error) {
	if err := local.EnsurePrivate(home); err != nil {
		return sessionFiles{}, err
	}
	l, err := local.OpenSessionLog(home)
	if err != nil {
		return sessionFiles{}, err
	}
	return sessionFiles{
		path:   filepath.Join(home, "sessions.json"),
		log:    l,
		states: map[engine.SessionRef]engine.State{},
	}, nil
}

func (f *sessionFiles) close() { f.log.Close() }

// load returns nothing if the file is missing or damaged: the list is only a
// convenience and fills up again by itself.
func (f *sessionFiles) load(log *slog.Logger) []engine.Saved {
	b, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var list []engine.Saved
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	if err != nil {
		log.Warn("could not read the saved session list, starting empty", "reason", err)
		return nil
	}
	f.saved = b
	return list
}

func (f *sessionFiles) save(list []engine.Saved, log *slog.Logger) {
	b, err := json.Marshal(list)
	if err == nil && !bytes.Equal(b, f.saved) {
		if err = local.WritePrivate(f.path, b); err == nil {
			f.saved = b
		}
	}
	// It is tried again every few seconds, so the same problem is logged once.
	if err == nil {
		f.problem = ""
	} else if err.Error() != f.problem {
		f.problem = err.Error()
		log.Warn("could not save the session list", "reason", err)
	}
}

func (f *sessionFiles) logChanges(now time.Time, list []engine.Saved, log *slog.Logger) {
	states := make(map[engine.SessionRef]engine.State, len(list))
	write := func(s engine.Saved, state engine.State) {
		err := f.log.Write(local.LogEntry{
			At: now, Computer: s.Ref.Machine, Tool: s.Ref.Tool,
			Session: s.Ref.ID, Folder: s.Folder, State: state,
		})
		if err != nil {
			log.Warn("could not write the session log", "reason", err)
		}
	}
	for _, s := range list {
		states[s.Ref] = s.State
		if old, known := f.states[s.Ref]; !known || old != s.State {
			write(s, s.State)
		}
	}
	for ref := range f.states {
		if _, still := states[ref]; !still {
			write(engine.Saved{Ref: ref}, engine.StateNone)
		}
	}
	f.states = states
}
