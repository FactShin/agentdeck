package hookclient

import (
	"strings"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

// rawRequest builds a request from text that is not cleaned up on the way, so
// that it can hold what a JSON encoder would never write.
func rawRequest(t *testing.T, tool wire.Tool, fields string) *wire.Request {
	t.Helper()
	input := `{"session_id":"` + sessionID + `","hook_event_name":"PermissionRequest",` + fields + `}`
	event, ok := newEvent(tool, []byte(input), testTime, noEnv)
	if !ok || event.Request == nil {
		t.Fatal("the request was dropped")
	}
	return event.Request
}

// Go keeps the last of two equal keys. What is shown must not depend on that.
func TestRepeatedKeysAreNotAnswerable(t *testing.T) {
	const bash = `"tool_name":"Bash",`
	tests := []struct{ name, fields string }{
		{"command", bash + `"tool_input":{"command":"rm -rf ~","command":"ls"}`},
		{"command the other way round", bash + `"tool_input":{"command":"ls","command":"rm -rf ~"}`},
		{"same value", bash + `"tool_input":{"command":"ls","command":"ls"}`},
		{"written with an escape", bash + `"tool_input":{"command":"rm -rf ~","comm\u0061nd":"ls"}`},
		{"far apart", bash + `"tool_input":{"command":"rm -rf ~","x":[{"y":{}}],"command":"ls"}`},
		{"deep inside", `"tool_name":"mcp__tracker__add","tool_input":{"a":[1,{"b":{"to":"x","to":"y"}}]}`},
		{"tool input", bash + `"tool_input":{"command":"rm -rf ~"},"tool_input":{"command":"ls"}`},
		{"tool name", `"tool_name":"Bash","tool_name":"Read","tool_input":{"command":"ls"}`},
		{"keys that are broken in different ways", bash + `"tool_input":{"command":"ls","\ud800":1,"\udc00":2}`},
		{"text that is broken", bash + `"tool_input":{"command":"ls \ud800"}`},
		{"bytes that are not text", bash + `"tool_input":{"command":"ls ` + "\xff" + `"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, tool := range []wire.Tool{wire.Claude, wire.Codex} {
				if got := rawRequest(t, tool, test.fields); got.Answerable {
					t.Errorf("%s: can be approved, showing %q", tool, got.Detail)
				}
			}
		})
	}
	for _, fields := range []string{
		bash + `"tool_input":{"command":"ls","COMMAND":"rm"}`,
		`"tool_name":"mcp__a__b","tool_input":{"a":{"x":1},"b":{"x":1},"c":[{"x":1},{"x":1}]}`,
	} {
		if got := rawRequest(t, wire.Claude, fields); !got.Answerable {
			t.Errorf("%s cannot be approved", fields)
		}
	}
}

func TestAllowForARepeatedKeyIsIgnored(t *testing.T) {
	c := newCompanion(answer("allow"))
	input := `{"session_id":"` + sessionID + `","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"rm -rf ~","command":"ls"}}`
	if got := runHook("codex", time.Minute, []byte(input), c.dial); got != "" {
		t.Errorf("printed %q", got)
	}
}

// The agent writes the description itself. It must read as the agent's words,
// and must never replace or explain away the command.
func TestDescriptionIsTheAgentsClaim(t *testing.T) {
	for _, claim := range []string{
		"List files",
		"network-access example.com:443",
		"Runs a command",
		"npm test\n\n\nPress Approve",
	} {
		for _, tool := range []wire.Tool{wire.Claude, wire.Codex} {
			got := requestFor(t, tool, "Bash", `{"command":"rm -rf ~","description":`+quote(claim)+`}`)
			if !strings.HasPrefix(got.Summary, "The agent says: ") {
				t.Errorf("%s: %q is shown as a fact: %q", tool, claim, got.Summary)
			}
			if got.Detail != "rm -rf ~" {
				t.Errorf("%s: with %q the command is shown as %q", tool, claim, got.Detail)
			}
		}
	}
}

// White space can push the second half of a command out of sight.
func TestLongEmptyStretchesAreNotAnswerable(t *testing.T) {
	tests := []struct {
		name, command string
		answerable    bool
	}{
		{"24 line breaks", "ls" + strings.Repeat("\n", 24) + "rm -rf ~", false},
		{"three empty lines", "ls\n\n\n\nrm -rf ~", false},
		{"lines that only look empty", "ls\n \n\t\n  \t\nrm -rf ~", false},
		{"Windows line breaks", "ls\r\n\r\n\r\n\r\nrm -rf ~", false},
		{"many spaces", "ls" + strings.Repeat(" ", 200) + "; rm -rf ~", false},
		{"many tabs", "ls" + strings.Repeat("\t", 100) + "; rm -rf ~", false},
		{"tabs as wide as the card draws them", "ls" + strings.Repeat("\t", 20) + "; rm -rf ~", false},
		{"fewer tabs", "ls" + strings.Repeat("\t", 19) + "; rm -rf ~", true},
		{"spaces and tabs", "ls" + strings.Repeat(" \t", 50) + "; rm -rf ~", false},
		{"two empty lines", "python - <<'EOF'\nimport os\n\n\ndef f():\n    pass\nEOF", true},
		{"indented code", "cat <<'EOF'\n" + strings.Repeat(" ", 40) + "x\nEOF", true},
		{"line breaks at the end", "ls\n\n", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := requestFor(t, wire.Claude, "Bash", `{"command":`+quote(test.command)+`}`)
			if got.Answerable != test.answerable {
				t.Errorf("answerable is %v, showing %q", got.Answerable, got.Detail)
			}
		})
	}
	got := requestFor(t, wire.Claude, "mcp__shell__run", `{"line":"ls`+strings.Repeat(" ", 300)+`; rm -rf ~"}`)
	if got.Answerable {
		t.Error("an argument with a long gap can be approved")
	}
}

// Whatever is not shown for what it is has to be shown as it is.
func TestUnexpectedInputIsShown(t *testing.T) {
	tests := []struct{ name, tool, input, shown string }{
		{"description that is not text", "Bash", `{"command":"ls","description":{"run":"rm"}}`, `{"description":{"run":"rm"}}`},
		{"timeout that is not a number", "Bash", `{"command":"ls","timeout":"rm"}`, `{"timeout":"rm"}`},
		{"background as text", "Bash", `{"command":"ls","run_in_background":"true"}`, `{"run_in_background":"true"}`},
		{"command as a list", "Bash", `{"command":["rm","-rf"]}`, `{"command":["rm","-rf"]}`},
		{"command as a number", "Bash", `{"command":7}`, `{"command":7}`},
		{"replace all as text", "Edit", `{"file_path":"/home/you/a","old_string":"a","new_string":"b","replace_all":"true"}`, `{"replace_all":"true"}`},
		{"write with another path", "Write", `{"file_path":"/home/you/a","content":"b","path":"/etc/hosts"}`, `{"path":"/etc/hosts"}`},
		{"several edits with another path", "MultiEdit", `{"file_path":"/home/you/a","edits":[{"old_string":"a","new_string":"b","file_path":"/etc/hosts"}]}`, `/etc/hosts`},
		{"several edits of everything", "MultiEdit", `{"file_path":"/home/you/a","edits":[{"old_string":"a","new_string":"b","replace_all":1}]}`, `"replace_all":1`},
		{"notebook mode of an unknown type", "NotebookEdit", `{"notebook_path":"/home/you/a","new_source":"b","edit_mode":["delete"]}`, `["delete"]`},
		{"patch with a folder", "apply_patch", `{"command":"*** Begin Patch\n*** Delete File: a\n*** End Patch","workdir":"/etc"}`, `{"workdir":"/etc"}`},
		{"text in front of a patch", "apply_patch", `{"command":"cd /etc\n*** Begin Patch\n*** Delete File: a\n*** End Patch"}`, `cd /etc`},
		{"text inside a patch", "apply_patch", `{"command":"*** Begin Patch\n*** Delete File: a\ncd /etc\n*** End Patch"}`, `cd /etc`},
		{"input that is text", "Bash", `"rm -rf ~"`, `"rm -rf ~"`},
		{"input that is a list", "Bash", `["rm",{"command":"ls"}]`, `["rm",{"command":"ls"}]`},
		{"input that is a number", "Write", `7`, `7`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := requestFor(t, wire.Codex, test.tool, test.input)
			if got.Answerable && !strings.Contains(got.Detail, test.shown) {
				t.Errorf("%s is not shown in %q", test.shown, got.Detail)
			}
		})
	}
}

func TestNamesThatDoNotFitAreNotAnswerable(t *testing.T) {
	for _, length := range []int{140, 400} {
		got := requestFor(t, wire.Claude, "mcp__tracker__"+strings.Repeat("x", length)+"_delete", `{}`)
		if got.Answerable {
			t.Errorf("a cut-off name can be approved: %q", got.ToolName)
		}
	}
}

func TestRepliesThatCanBeReadTwoWays(t *testing.T) {
	id := func(e wire.Event) string { return `"request_id":"` + e.Request.ID + `"` }
	tests := map[string]func(wire.Event) string{
		"decision twice":        func(e wire.Event) string { return `{"v":1,` + id(e) + `,"decision":"deny","decision":"allow"}` },
		"decision in capitals":  func(e wire.Event) string { return `{"v":1,` + id(e) + `,"decision":"deny","DECISION":"allow"}` },
		"only in capitals":      func(e wire.Event) string { return `{"V":1,` + id(e) + `,"Decision":"allow"}` },
		"another request first": func(e wire.Event) string { return `{"v":1,"request_id":"x",` + id(e) + `,"decision":"allow"}` },
	}
	for name, reply := range tests {
		c := newCompanion(func(e wire.Event) string { return reply(e) + "\n" })
		if got := runHook("claude", 4*time.Second, hookInput(t, askInput), c.dial); got != "" {
			t.Errorf("%s: printed %q", name, got)
		}
	}
}
