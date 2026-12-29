package engine

import (
	"cmp"
	"slices"
	"time"

	"agentdeck/internal/wire"
)

// Save returns every session in a form that is safe to write to disk.
func (e *Engine) Save() []Saved {
	out := make([]Saved, 0, len(e.sessions))
	for _, s := range e.sessions {
		out = append(out, Saved{Ref: s.ref, Folder: s.folder, Key: s.key, State: s.state(), PID: s.pid})
	}
	slices.SortStableFunc(out, func(a, b Saved) int { return cmp.Compare(a.Key, b.Key) })
	return out
}

// Restore brings saved sessions back after a restart. Their requests are gone
// from the pad, but the prompts may still be on the screen. A session that was
// working comes back idle.
func (e *Engine) Restore(now time.Time, saved []Saved) {
	for _, old := range saved {
		known := old.Ref.Tool == wire.Claude || old.Ref.Tool == wire.Codex
		if !known || old.Ref.ID == "" || e.find(old.Ref) != nil {
			continue
		}
		s := &session{
			ref:       old.Ref,
			folder:    folderName(old.Folder),
			pid:       old.PID,
			base:      StateIdle,
			waiting:   map[string]bool{},
			lastEvent: now,
		}
		switch old.State {
		case StateDone, StateError:
			s.base = old.State
		case StateAsking, StateScreen:
			s.waiting[""] = true
		}
		if old.Key >= 1 && old.Key <= Keys && e.onKey(old.Key) == nil {
			s.key = old.Key
		}
		e.sessions = append(e.sessions, s)
	}
	e.settle(now)
}
