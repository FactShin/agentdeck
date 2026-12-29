package hookclient

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

const sessionID = "00000000-0000-4000-8000-000000000001"

var testTime = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

// hookInput adds the fields every payload has to the given ones.
func hookInput(t *testing.T, extra string) []byte {
	t.Helper()
	payload := map[string]json.RawMessage{
		"session_id":      json.RawMessage(`"` + sessionID + `"`),
		"transcript_path": json.RawMessage(`"/home/you/transcript"`),
		"cwd":             json.RawMessage(`"/home/you/web-shop"`),
	}
	if err := json.Unmarshal([]byte(extra), &payload); err != nil {
		t.Fatalf("bad test payload: %v", err)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func noEnv(string) string { return "" }

func TestKinds(t *testing.T) {
	const dropped = wire.Kind("")
	tests := []struct {
		name  string
		tool  wire.Tool
		input string
		want  wire.Kind
	}{
		{"claude start", wire.Claude, `{"hook_event_name":"SessionStart","source":"startup"}`, wire.KindStart},
		{"claude resume", wire.Claude, `{"hook_event_name":"SessionStart","source":"resume"}`, wire.KindStart},
		{"claude clear", wire.Claude, `{"hook_event_name":"SessionStart","source":"clear"}`, wire.KindStart},
		{"claude start of an unknown kind", wire.Claude, `{"hook_event_name":"SessionStart","source":"later"}`, wire.KindStart},
		{"claude compaction", wire.Claude, `{"hook_event_name":"SessionStart","source":"compact"}`, dropped},
		{"claude compaction in a subagent", wire.Claude, `{"hook_event_name":"SessionStart","source":"compact","agent_id":"a1"}`, dropped},
		{"claude prompt", wire.Claude, `{"hook_event_name":"UserPromptSubmit","prompt":"hello"}`, wire.KindPrompt},
		{"claude tool", wire.Claude, `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{}}`, wire.KindWorking},
		{"claude tool done", wire.Claude, `{"hook_event_name":"PostToolUse","tool_name":"Read","tool_input":{}}`, wire.KindResolved},
		{"claude tool failed", wire.Claude, `{"hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_input":{"command":"npm test"},"error":"Exit code 1"}`, wire.KindResolved},
		{"claude classifier said no", wire.Claude, `{"hook_event_name":"PermissionDenied","tool_name":"Bash","tool_input":{"command":"npm test"}}`, wire.KindResolved},
		{"claude permission", wire.Claude, `{"hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"npm test"}}`, wire.KindAsk},
		{"claude permission prompt", wire.Claude, `{"hook_event_name":"Notification","notification_type":"permission_prompt"}`, wire.KindScreenWait},
		{"claude form", wire.Claude, `{"hook_event_name":"Notification","notification_type":"elicitation_dialog"}`, wire.KindScreenWait},
		{"claude link", wire.Claude, `{"hook_event_name":"Notification","notification_type":"elicitation_url_dialog"}`, wire.KindScreenWait},
		{"claude idle notice", wire.Claude, `{"hook_event_name":"Notification","notification_type":"idle_prompt"}`, dropped},
		{"claude agent notice", wire.Claude, `{"hook_event_name":"Notification","notification_type":"agent_needs_input"}`, dropped},
		{"claude form answered", wire.Claude, `{"hook_event_name":"ElicitationResult","action":"accept"}`, wire.KindWorking},
		{"claude subagent", wire.Claude, `{"hook_event_name":"SubagentStart","agent_id":"a1","agent_type":"Explore"}`, wire.KindWorking},
		{"claude helper without a type", wire.Claude, `{"hook_event_name":"SubagentStart","agent_id":"a1","agent_type":""}`, dropped},
		{"claude subagent done", wire.Claude, `{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"Explore"}`, dropped},
		{"claude stop", wire.Claude, `{"hook_event_name":"Stop","background_tasks":[],"session_crons":[]}`, wire.KindDone},
		{"claude stop without the lists", wire.Claude, `{"hook_event_name":"Stop"}`, wire.KindDone},
		{"claude stop in a subagent", wire.Claude, `{"hook_event_name":"Stop","agent_id":"a1"}`, dropped},
		{"claude stop with an agent running", wire.Claude, `{"hook_event_name":"Stop","background_tasks":[{"id":"t1","type":"subagent","status":"running","agent_type":"Explore"}]}`, wire.KindWorking},
		{"claude stop with an agent of unknown state", wire.Claude, `{"hook_event_name":"Stop","background_tasks":[{"id":"t1","type":"subagent"}]}`, wire.KindWorking},
		{"claude stop with a workflow running", wire.Claude, `{"hook_event_name":"Stop","background_tasks":[{"id":"t1","type":"workflow","status":"running"}]}`, wire.KindWorking},
		{"claude stop with a finished agent", wire.Claude, `{"hook_event_name":"Stop","background_tasks":[{"id":"t1","type":"subagent","status":"completed"}]}`, wire.KindDone},
		{"claude stop with a dev server", wire.Claude, `{"hook_event_name":"Stop","background_tasks":[{"id":"t1","type":"shell","status":"running","command":"npm run dev"}]}`, wire.KindDone},
		{"claude stop with a dev server and an agent", wire.Claude, `{"hook_event_name":"Stop","background_tasks":[{"type":"shell","status":"running"},7,{"type":"subagent","status":"running"}]}`, wire.KindWorking},
		{"claude stop with an odd list", wire.Claude, `{"hook_event_name":"Stop","background_tasks":"none"}`, wire.KindDone},
		{"claude error", wire.Claude, `{"hook_event_name":"StopFailure","error":"rate_limit"}`, wire.KindError},
		{"claude interrupt", wire.Claude, `{"hook_event_name":"Interrupt","source":"user","reason":"stop"}`, wire.KindInterrupted},
		{"claude end", wire.Claude, `{"hook_event_name":"SessionEnd","reason":"clear"}`, wire.KindEnd},
		{"claude unknown", wire.Claude, `{"hook_event_name":"MessageDisplay"}`, dropped},
		{"claude no name", wire.Claude, `{}`, dropped},
		{"claude name of the wrong type", wire.Claude, `{"hook_event_name":7}`, dropped},

		{"codex start", wire.Codex, `{"hook_event_name":"SessionStart","source":"startup"}`, wire.KindStart},
		{"codex compaction", wire.Codex, `{"hook_event_name":"SessionStart","source":"compact"}`, dropped},
		{"codex prompt", wire.Codex, `{"hook_event_name":"UserPromptSubmit","turn_id":"1","prompt":"hello"}`, wire.KindPrompt},
		{"codex prompt for a subagent", wire.Codex, `{"hook_event_name":"UserPromptSubmit","agent_id":"a1","prompt":"hello"}`, wire.KindWorking},
		{"codex tool", wire.Codex, `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}`, wire.KindWorking},
		{"codex question", wire.Codex, `{"hook_event_name":"PreToolUse","tool_name":"request_user_input","tool_input":{"questions":[]}}`, wire.KindScreenWait},
		{"codex question that does not wait", wire.Codex, `{"hook_event_name":"PreToolUse","tool_name":"request_user_input_async","tool_input":{}}`, wire.KindWorking},
		{"codex tool done", wire.Codex, `{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_response":"x"}`, wire.KindResolved},
		{"codex permission", wire.Codex, `{"hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"ls"}}`, wire.KindAsk},
		{"codex model call", wire.Codex, `{"hook_event_name":"PreModelRequest","kind":"sampling","attempt_number":1}`, wire.KindModelOK},
		{"codex model answered", wire.Codex, `{"hook_event_name":"PostModelRequest","kind":"sampling","status":"completed"}`, wire.KindModelOK},
		{"codex model failed", wire.Codex, `{"hook_event_name":"PostModelRequest","kind":"sampling","status":"failed","error":"x"}`, wire.KindModelFailed},
		{"codex model cancelled", wire.Codex, `{"hook_event_name":"PostModelRequest","kind":"sampling","status":"cancelled"}`, dropped},
		{"codex model failed in a subagent", wire.Codex, `{"hook_event_name":"PostModelRequest","agent_id":"a1","status":"failed"}`, dropped},
		{"codex model call of a subagent", wire.Codex, `{"hook_event_name":"PreModelRequest","agent_id":"a1"}`, dropped},
		{"codex background compaction failed", wire.Codex, `{"hook_event_name":"PostModelRequest","kind":"background_compaction","status":"failed"}`, dropped},
		{"codex subagent", wire.Codex, `{"hook_event_name":"SubagentStart","agent_id":"a1","agent_type":"worker"}`, wire.KindWorking},
		{"codex subagent done", wire.Codex, `{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"worker"}`, dropped},
		{"codex stop", wire.Codex, `{"hook_event_name":"Stop","stop_hook_active":false}`, wire.KindDone},
		{"codex interrupt", wire.Codex, `{"hook_event_name":"Interrupt"}`, wire.KindInterrupted},
		{"codex end", wire.Codex, `{"hook_event_name":"SessionEnd","reason":"other"}`, wire.KindEnd},
		{"codex compaction event", wire.Codex, `{"hook_event_name":"PreCompact","trigger":"auto"}`, dropped},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			event, ok := newEvent(test.tool, hookInput(t, test.input), testTime, noEnv)
			if ok != (test.want != dropped) || event.Kind != test.want {
				t.Fatalf("got kind %q, sent %v, want %q", event.Kind, ok, test.want)
			}
			if !ok {
				return
			}
			if err := event.Validate(); err != nil {
				t.Errorf("the event is not valid: %v", err)
			}
			if event.Session != sessionID || event.Tool != test.tool || !event.At.Equal(testTime) || event.Cwd != "/home/you/web-shop" {
				t.Errorf("wrong common fields: %+v", event)
			}
		})
	}
}

func TestPayloadsThatAreDropped(t *testing.T) {
	inputs := map[string]string{
		"empty":                "",
		"not JSON":             "hello",
		"half a payload":       `{"session_id":"` + sessionID + `","hook_event_name":"St`,
		"two payloads":         `{"session_id":"x","hook_event_name":"Stop"}{}`,
		"list":                 `[1]`,
		"null":                 `null`,
		"no session":           `{"hook_event_name":"Stop"}`,
		"session is a number":  `{"session_id":7,"hook_event_name":"Stop"}`,
		"session in tool only": `{"hook_event_name":"PermissionRequest","tool_name":"write_stdin","tool_input":{"session_id":"00000000-9"}}`,
		"session too long":     `{"session_id":"` + strings.Repeat("0", 129) + `","hook_event_name":"Stop"}`,
		"name in other case":   `{"SESSION_ID":"x","hook_event_name":"Stop"}`,
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			if event, ok := newEvent(wire.Claude, []byte(input), testTime, noEnv); ok {
				t.Errorf("sent %+v", event)
			}
		})
	}
	if _, ok := newEvent("other", hookInput(t, `{"hook_event_name":"Stop"}`), testTime, noEnv); ok {
		t.Error("an unknown tool was accepted")
	}
}

func TestOnlyTheTopLevelSessionCounts(t *testing.T) {
	event, ok := newEvent(wire.Codex, hookInput(t,
		`{"hook_event_name":"PermissionRequest","tool_name":"write_stdin","tool_input":{"session_id":4242,"chars":"y\n"}}`), testTime, noEnv)
	if !ok || event.Session != sessionID {
		t.Fatalf("session %q, sent %v", event.Session, ok)
	}
}

func TestProcessID(t *testing.T) {
	tests := []struct {
		tool  wire.Tool
		value string
		want  int
	}{
		{wire.Claude, "4321", 4321},
		{wire.Claude, "", 0},
		{wire.Claude, "-3", 0},
		{wire.Claude, "abc", 0},
		{wire.Codex, "4321", 0},
	}
	for _, test := range tests {
		env := func(name string) string {
			if name == "CLAUDE_PID" {
				return test.value
			}
			return ""
		}
		event, ok := newEvent(test.tool, hookInput(t, `{"hook_event_name":"Stop"}`), testTime, env)
		if !ok || event.PID != test.want {
			t.Errorf("%s with CLAUDE_PID=%q gave %d, want %d", test.tool, test.value, event.PID, test.want)
		}
	}
}

func TestSubagentKeepsTheParentSession(t *testing.T) {
	event, ok := newEvent(wire.Claude, hookInput(t,
		`{"hook_event_name":"PermissionRequest","agent_id":"a1","agent_type":"Explore","tool_name":"Bash","tool_input":{"command":"ls"}}`), testTime, noEnv)
	if !ok || event.Session != sessionID || event.Agent != "a1" {
		t.Fatalf("got %+v", event)
	}
}

func TestFingerprintIsTheSameForOneCall(t *testing.T) {
	groups := []struct {
		name   string
		tool   string
		inputs []string
	}{
		{"codex command", "Bash", []string{
			`{"command":"npm test"}`,
			`{"command":"npm test","description":"needs the network"}`,
			`{"sandbox_permissions":"require_escalated","command":"npm test"}`,
			`{ "command" : "npm\u0020test" }`,
		}},
		{"claude command", "Bash", []string{
			`{"command":"npm test","description":"Run tests","timeout":120000}`,
			`{"command":"npm test"}`,
		}},
		{"edit", "Edit", []string{
			`{"file_path":"/home/you/web-shop/a.js","old_string":"a","new_string":"b"}`,
			`{"file_path":"/home/you/web-shop/a.js","old_string":"a","new_string":"b","replace_all":false}`,
		}},
		{"question", "AskUserQuestion", []string{
			`{"questions":[{"question":"Which one?"}]}`,
			`{"questions":[{"question":"Which one?"}],"answers":{"Which one?":"A"}}`,
		}},
		{"other tool", "mcp__tracker__add", []string{
			`{"title":"x","description":"y","n":1.50}`,
			`{"n":1.50,"description":"y","title":"x"}`,
		}},
	}
	seen := map[string]string{}
	for _, group := range groups {
		first := fingerprint(group.tool, json.RawMessage(group.inputs[0]))
		if len(first) != 32 {
			t.Errorf("%s: %d characters, want 32", group.name, len(first))
		}
		for _, input := range group.inputs[1:] {
			if got := fingerprint(group.tool, json.RawMessage(input)); got != first {
				t.Errorf("%s: %s has another fingerprint", group.name, input)
			}
		}
		if other, ok := seen[first]; ok && group.name != "claude command" {
			t.Errorf("%s and %s share a fingerprint", group.name, other)
		}
		seen[first] = group.name
	}
}

func TestFingerprintTellsCallsApart(t *testing.T) {
	calls := [][2]string{
		{"Bash", `{"command":"ls"}`},
		{"Bash", `{"command":"ls "}`},
		{"PowerShell", `{"command":"ls"}`},
		{"Bash", `{}`},
		{"Monitor", `{"ws":"wss://example.com/a"}`},
		{"Monitor", `{"ws":"wss://example.com/b"}`},
		{"mcp__tracker__add", `{"n":1}`},
		{"mcp__tracker__add", `{"n":1.0}`},
		{"mcp__tracker__add", `{"n":10000000000000001}`},
		{"mcp__tracker__add", `{"n":10000000000000002}`},
		{"mcp__tracker__add", ``},
		{"mcp__tracker__add", `"text"`},
	}
	seen := map[string][2]string{}
	for _, call := range calls {
		got := fingerprint(call[0], json.RawMessage(call[1]))
		if other, ok := seen[got]; ok {
			t.Errorf("%v and %v share a fingerprint", call, other)
		}
		seen[got] = call
	}
}

func TestEventsOfOneCallCarryOneFingerprint(t *testing.T) {
	call := `"tool_name":"Bash","tool_input":{"command":"npm test"}`
	var all []string
	for _, name := range []string{"PreToolUse", "PermissionRequest", "PostToolUse", "PostToolUseFailure"} {
		event, ok := newEvent(wire.Claude, hookInput(t, `{"hook_event_name":"`+name+`",`+call+`}`), testTime, noEnv)
		if !ok {
			t.Fatalf("%s was dropped", name)
		}
		all = append(all, event.Fingerprint)
	}
	for _, fp := range all {
		if fp == "" || fp != all[0] {
			t.Fatalf("fingerprints differ: %v", all)
		}
	}
}
