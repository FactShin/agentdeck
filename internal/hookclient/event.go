package hookclient

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"agentdeck/internal/wire"
)

// newEvent translates one hook payload. It returns false for anything the
// companion has no use for.
func newEvent(tool wire.Tool, input []byte, at time.Time, env func(string) string) (wire.Event, bool) {
	payload, ok := parseFields(input)
	if !ok {
		return wire.Event{}, false
	}
	event := wire.Event{
		V:       wire.Version,
		Tool:    tool,
		Session: payload.text("session_id"),
		Agent:   payload.text("agent_id"),
		Kind:    kindOf(tool, payload),
		At:      at.UTC(),
		Cwd:     payload.text("cwd"),
	}
	if event.Kind == "" {
		return wire.Event{}, false
	}
	switch {
	case tool == wire.Claude:
		event.PID = positive(env("CLAUDE_PID"))
	case event.Kind == wire.KindStart, event.Kind == wire.KindPrompt, event.Kind == wire.KindAsk:
		// Looking it up takes a few ms, so not on every tool call.
		event.PID = codexProcess(os.Getpid(), processes())
	}
	if name := payload.text("tool_name"); name != "" {
		event.Fingerprint = fingerprint(name, payload["tool_input"])
	}
	if event.Kind == wire.KindAsk {
		request, err := newRequest(payload, readsOneWay(input))
		if err != nil {
			return wire.Event{}, false
		}
		event.Request = request
	}
	return event, event.Validate() == nil
}

// kindOf maps the tool's event name to ours, or to "" if it means nothing to
// the companion. The names the two tools share mean the same in both.
func kindOf(tool wire.Tool, payload fields) wire.Kind {
	subagent := payload.text("agent_id") != ""

	switch payload.text("hook_event_name") {
	case "SessionStart":
		if subagent || payload.text("source") == "compact" {
			return ""
		}
		return wire.KindStart

	case "UserPromptSubmit":
		// Codex also sends this for the task given to a subagent. A real prompt
		// closes every open request of the session, and that one must not.
		if subagent {
			return wire.KindWorking
		}
		return wire.KindPrompt

	case "PreToolUse":
		if tool == wire.Codex && payload.text("tool_name") == "request_user_input" {
			return wire.KindScreenWait
		}
		return wire.KindWorking

	case "SubagentStart":
		// SubagentStop is documented to fire without a type for Claude Code's own
		// helpers, such as prompt suggestions, which run while the session is
		// idle. If this event does the same, it must not turn the key blue.
		if payload.text("agent_type") == "" {
			return ""
		}
		return wire.KindWorking

	case "ElicitationResult":
		return wire.KindWorking

	case "PostToolUse", "PostToolUseFailure", "PermissionDenied":
		return wire.KindResolved

	case "PermissionRequest":
		return wire.KindAsk

	case "Notification":
		switch payload.text("notification_type") {
		case "permission_prompt", "elicitation_dialog", "elicitation_url_dialog":
			return wire.KindScreenWait
		}
		return ""

	case "PreModelRequest", "PostModelRequest":
		return modelKind(payload, subagent)
	}

	// The rest speak for the whole session, which a subagent cannot do.
	if subagent {
		return ""
	}
	switch payload.text("hook_event_name") {
	case "Stop":
		if agentsRunning(payload) {
			return wire.KindWorking
		}
		return wire.KindDone
	case "StopFailure":
		return wire.KindError
	case "Interrupt":
		return wire.KindInterrupted
	case "SessionEnd":
		return wire.KindEnd
	}
	return ""
}

// modelKind covers Codex model calls. Only calls of the main turn count: a
// subagent's failure is not the session's, and its success must not hide one.
func modelKind(payload fields, subagent bool) wire.Kind {
	if subagent || payload.text("kind") == "background_compaction" {
		return ""
	}
	if payload.text("hook_event_name") == "PreModelRequest" {
		return wire.KindModelOK
	}
	switch payload.text("status") {
	case "completed":
		return wire.KindModelOK
	case "failed":
		return wire.KindModelFailed
	}
	return ""
}

// agentsRunning reports whether Claude Code stopped only to wait for its own
// background agents. Shells and monitors do not count, because a dev server
// runs for as long as the session does. Teammates stay listed between tasks, so
// they do not count either.
func agentsRunning(payload fields) bool {
	var tasks []json.RawMessage
	if json.Unmarshal(payload["background_tasks"], &tasks) != nil {
		return false
	}
	for _, raw := range tasks {
		task, _ := parseFields(raw)
		switch task.text("type") {
		case "subagent", "workflow":
			if !finished(task.text("status")) {
				return true
			}
		}
	}
	return false
}

// finished is written as a list of end states because the documentation names
// no states, and says that every listed task is in flight.
func finished(status string) bool {
	switch strings.ToLower(status) {
	case "completed", "failed", "killed", "stopped", "cancelled", "canceled":
		return true
	}
	return false
}

func positive(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func newRequestID() (string, error) {
	var id [16]byte
	if _, err := io.ReadFull(rand.Reader, id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}
