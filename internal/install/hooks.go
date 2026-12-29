package install

import (
	"strconv"

	"agentdeck/internal/wire"
)

// hook is one entry we want in the file.
type hook struct {
	event   string
	matcher string // empty matches everything
	handler object
}

// How long each tool lets the permission hook run, and how much of that the
// program may use. The companion lets go much earlier, and the program gives up
// on a frozen companion, so these are the last resort. Codex shows no prompt of
// its own until the hook has ended, which is why it gets less.
const (
	claudeAskSeconds     = 600
	claudeAskWaitSeconds = 590
	codexAskSeconds      = 120
	codexAskWaitSeconds  = 110
)

// Short limits for hooks that only pass on a state. Codex gets more because on
// Windows it starts PowerShell for every hook.
const (
	claudeStatusSeconds = 5
	claudeEndSeconds    = 2 // raises the 1.5 seconds all SessionEnd hooks share
	codexStatusSeconds  = 10
	codexEndSeconds     = 3 // the most Codex allows for SessionEnd and Interrupt
)

const interruptEvent = "Interrupt"

// claudeHooks uses the exec form, which starts the program without a shell. A
// failure is set to "continue" because, on Windows without Git Bash, Claude
// Code can treat an unset value as "block".
func claudeHooks(program string, withInterrupt bool) []hook {
	handler := func(seconds int, args ...string) object {
		return object{
			{"type", "command"},
			{"command", program},
			{"args", append(args, string(wire.Claude))},
			{"timeout", seconds},
			{"onFailure", "continue"},
			{"async", nil},
			{"asyncRewake", nil},
		}
	}
	status := func(event string) hook { return hook{event: event, handler: handler(claudeStatusSeconds)} }

	hooks := []hook{
		status("SessionStart"),
		status("UserPromptSubmit"),
		status("PreToolUse"),
		{event: "PermissionRequest", handler: handler(claudeAskSeconds, "-wait", strconv.Itoa(claudeAskWaitSeconds))},
		status("PostToolUse"),
		status("PostToolUseFailure"),
		status("PermissionDenied"),
		{
			event:   "Notification",
			matcher: "permission_prompt|elicitation_dialog|elicitation_url_dialog",
			handler: handler(claudeStatusSeconds),
		},
		status("ElicitationResult"),
		status("SubagentStart"),
		status("Stop"),
		status("StopFailure"),
	}
	if withInterrupt {
		hooks = append(hooks, status(interruptEvent))
	}
	return append(hooks, hook{event: "SessionEnd", handler: handler(claudeEndSeconds)})
}

// codexHooks gives the command twice: Codex runs commandWindows through
// PowerShell on Windows and command through sh elsewhere.
func codexHooks(program string) []hook {
	handler := func(seconds int, arguments string, more ...field) object {
		arguments += " " + string(wire.Codex)
		return append(object{
			{"type", "command"},
			{"command", shellQuote(program) + arguments},
			{"commandWindows", "& " + powerShellQuote(program) + arguments},
			{"command_windows", nil}, // another spelling Codex accepts
			{"timeout", seconds},
			{"onFailure", nil},
		}, more...)
	}
	background := func(event string, seconds int) hook {
		return hook{event: event, handler: handler(seconds, "", field{"async", true})}
	}

	return []hook{
		background("SessionStart", codexStatusSeconds),
		background("UserPromptSubmit", codexStatusSeconds),
		background("PreModelRequest", codexStatusSeconds),
		background("PostModelRequest", codexStatusSeconds),
		background("PreToolUse", codexStatusSeconds),
		{
			event: "PermissionRequest",
			handler: handler(codexAskSeconds, " -wait "+strconv.Itoa(codexAskWaitSeconds),
				field{"async", nil},
				field{"statusMessage", "Waiting for your agentdeck pad"}),
		},
		background("PostToolUse", codexStatusSeconds),
		background("SubagentStart", codexStatusSeconds),
		background("Stop", codexStatusSeconds),
		background(interruptEvent, codexEndSeconds),
		// Codex never runs this one in the background, and warns if asked to.
		{event: "SessionEnd", handler: handler(codexEndSeconds, "", field{"async", nil})},
	}
}
