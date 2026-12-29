// Package wire defines the messages between a hook process, a satellite and
// the hub. See docs/design.md for the rules around them.
package wire

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Version is raised when an older reader could misunderstand a message.
const Version = 1

// MaxLine is the longest JSON line either side accepts, newline included.
const MaxLine = 64 << 10

// maxPath is the longest folder. Linux allows 4096 bytes and Windows 32767
// characters, but nobody works in a folder that deep.
const maxPath = 4096

// Tool names the agent a session belongs to.
type Tool string

const (
	Claude Tool = "claude"
	Codex  Tool = "codex"
)

// Kind is what happened, already translated from the tool's own event name.
type Kind string

const (
	KindStart       Kind = "start"        // a session appeared
	KindPrompt      Kind = "prompt"       // the user sent a prompt
	KindWorking     Kind = "working"      // a tool is about to run, or other activity
	KindResolved    Kind = "resolved"     // a tool finished; Fingerprint says which
	KindAsk         Kind = "ask"          // a permission request; Request is set
	KindScreenWait  Kind = "screen_wait"  // something needs an answer at the computer
	KindDone        Kind = "done"         // the turn finished
	KindError       Kind = "error"        // the turn failed
	KindModelFailed Kind = "model_failed" // one model call failed and may be retried
	KindModelOK     Kind = "model_ok"     // a model call started or succeeded
	KindInterrupted Kind = "interrupted"  // the user stopped the turn
	KindEnd         Kind = "end"          // the session is gone
)

var kinds = map[Kind]bool{
	KindStart: true, KindPrompt: true, KindWorking: true, KindResolved: true,
	KindAsk: true, KindScreenWait: true, KindDone: true, KindError: true,
	KindModelFailed: true, KindModelOK: true, KindInterrupted: true, KindEnd: true,
}

// Event is one line from a hook process.
//
// Cwd, and Summary and Detail in Request, may hold private text. They are kept
// in memory for display and must never be logged or written to disk.
type Event struct {
	V       int       `json:"v"`
	Tool    Tool      `json:"tool"`
	Session string    `json:"session"`
	Agent   string    `json:"agent,omitempty"` // subagent id, empty for the main agent
	Kind    Kind      `json:"kind"`
	At      time.Time `json:"at"`
	Cwd     string    `json:"cwd,omitempty"`
	PID     int       `json:"pid,omitempty"` // the agent's process on its own computer, 0 if unknown
	// Fingerprint identifies a tool call without revealing it. An ask and the
	// resolved event for the same call carry the same value.
	Fingerprint string   `json:"fp,omitempty"`
	Request     *Request `json:"request,omitempty"`
}

// Request is a permission request waiting for an answer.
type Request struct {
	ID       string `json:"id"`        // random, made by the hook process
	ToolName string `json:"tool_name"` // for example "Bash"
	Summary  string `json:"summary"`   // one line, such as a file name
	Detail   string `json:"detail"`    // the full command, or what is known about the change
	// Answerable is false when a plain yes is not a valid answer, or when
	// Detail could not hold everything the user has to see.
	Answerable bool `json:"answerable"`
	// WaitMS is how long the hook process itself can wait. The hub answers
	// before this runs out.
	WaitMS int64 `json:"wait_ms"`
}

// Decision is the answer to a request. The zero value makes no decision, so
// the agent shows its own prompt.
type Decision string

const (
	NoDecision Decision = ""
	Allow      Decision = "allow"
	Deny       Decision = "deny"
)

// Reply is the one line that goes back for a KindAsk event. RequestID must
// match the request, or the hook treats the reply as no decision.
type Reply struct {
	V         int      `json:"v"`
	RequestID string   `json:"request_id"`
	Decision  Decision `json:"decision"`
}

// Validate reports whether an event is complete enough to act on.
func (e *Event) Validate() error {
	switch {
	case e.V != Version:
		return fmt.Errorf("message version %d, want %d", e.V, Version)
	case e.Tool != Claude && e.Tool != Codex:
		return errors.New("unknown tool")
	case e.Session == "" || len(e.Session) > 128:
		return errors.New("bad session id")
	case len(e.Agent) > 128 || len(e.Fingerprint) > 128:
		return errors.New("field too long")
	case len(e.Cwd) > maxPath:
		return errors.New("folder too long")
	case !kinds[e.Kind]:
		return errors.New("unknown kind")
	case (e.Kind == KindAsk) != (e.Request != nil):
		return errors.New("request does not match kind")
	case e.Request != nil && (len(e.Request.ID) < 16 || len(e.Request.ID) > 64):
		return errors.New("bad request id")
	}
	return nil
}

// AnswerFor returns the decision only if this reply belongs to the request.
// Anything unexpected is no decision.
func (r *Reply) AnswerFor(requestID string) Decision {
	if r == nil || r.V != Version || requestID == "" || r.RequestID != requestID {
		return NoDecision
	}
	if r.Decision == Allow || r.Decision == Deny {
		return r.Decision
	}
	return NoDecision
}

// Encode returns v as one JSON line, or an error if it would be too long.
func Encode(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b)+1 > MaxLine {
		return nil, errors.New("message too long")
	}
	return append(b, '\n'), nil
}
