package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"agentdeck/internal/hookclient"
	"agentdeck/internal/sim"
	"agentdeck/internal/wire"
)

// Fake sessions work in these folders, on these commands.
var (
	fakeFolders  = [sim.Sessions]string{"web-shop", "api-server", "notes-app", "game-jam", "blog", "dotfiles"}
	fakeCommands = [...]string{
		"npm run build && npm test",
		"git push origin feature/search",
		"python tools/import_orders.py --dry-run",
		"docker compose up -d --build",
	}
)

// fakeWork is how long a fake session takes to run an approved command.
const fakeWork = 2 * time.Second

// script plays fake sessions by calling the hook program's own code with
// made-up input, so the simulator covers the whole path to the pad.
type script struct {
	home string

	mu    sync.Mutex
	tools [sim.Sessions]wire.Tool // empty while there is no session
	calls int
}

func (s *script) Do(action string, session int) error {
	if session < 1 || session > sim.Sessions {
		return fmt.Errorf("there is no fake session %d", session)
	}
	i := session - 1
	s.mu.Lock()
	defer s.mu.Unlock()

	switch action {
	case sim.ActionStart, sim.ActionStartCodex:
		if s.tools[i] != "" {
			return errors.New("this session is already running")
		}
		s.tools[i] = wire.Claude
		if action == sim.ActionStartCodex {
			s.tools[i] = wire.Codex
		}
		s.send(i, "SessionStart", map[string]any{"source": "startup"})
		return nil
	}
	if s.tools[i] == "" {
		return errors.New("start this session first")
	}
	switch action {
	case sim.ActionWork:
		s.send(i, "UserPromptSubmit", nil)
	case sim.ActionAsk:
		s.ask(i)
	case sim.ActionQuestion:
		if s.tools[i] == wire.Codex {
			s.send(i, "PreToolUse", map[string]any{"tool_name": "request_user_input", "tool_input": map[string]any{}, "tool_use_id": "call-1"})
		} else {
			s.send(i, "Notification", map[string]any{"notification_type": "elicitation_dialog", "message": "A question"})
		}
	case sim.ActionFinish:
		s.send(i, "Stop", map[string]any{"stop_hook_active": false})
	case sim.ActionFail:
		if s.tools[i] == wire.Codex {
			s.send(i, "PostModelRequest", map[string]any{"status": "failed", "error": "made-up error"})
		} else {
			s.send(i, "StopFailure", map[string]any{"error": "server_error"})
		}
	case sim.ActionEnd:
		s.send(i, "SessionEnd", map[string]any{"reason": "other"})
		s.tools[i] = ""
	default:
		return fmt.Errorf("unknown action %q", action)
	}
	return nil
}

// ask plays a permission request. If it is allowed, the fake command runs and
// finishes, as it would in a real session.
func (s *script) ask(i int) {
	command := fakeCommands[s.calls%len(fakeCommands)]
	s.calls++
	tool := s.tools[i]
	fields := func() map[string]any {
		return map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}}
	}
	go func() {
		if !bytes.Contains(s.hook(tool, i, "PermissionRequest", fields()), []byte(`"allow"`)) {
			return
		}
		time.Sleep(fakeWork)
		done := fields()
		done["tool_use_id"] = "call-1"
		done["tool_response"] = map[string]any{"stdout": "ok"}
		s.hook(tool, i, "PostToolUse", done)
	}()
}

func (s *script) send(i int, event string, fields map[string]any) {
	s.hook(s.tools[i], i, event, fields)
}

func (s *script) hook(tool wire.Tool, i int, event string, fields map[string]any) []byte {
	input := map[string]any{
		"session_id":      fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1),
		"cwd":             filepath.Join(os.TempDir(), fakeFolders[i]),
		"hook_event_name": event,
		"turn_id":         "turn-1",
	}
	for k, v := range fields {
		input[k] = v
	}
	b, err := json.Marshal(input)
	if err != nil {
		return nil
	}
	env := func(name string) string {
		if name == "AGENTDECK_HOME" {
			return s.home
		}
		return ""
	}
	var out bytes.Buffer
	hookclient.Main([]string{"-wait", "60", string(tool)}, bytes.NewReader(b), &out, env)
	return out.Bytes()
}
