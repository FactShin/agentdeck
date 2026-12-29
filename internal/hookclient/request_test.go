package hookclient

import (
	"strings"
	"testing"

	"agentdeck/internal/wire"
)

func requestFor(t *testing.T, tool wire.Tool, name, input string) *wire.Request {
	t.Helper()
	event, ok := newEvent(tool, hookInput(t,
		`{"hook_event_name":"PermissionRequest","tool_name":"`+name+`","tool_input":`+input+`}`), testTime, noEnv)
	if !ok || event.Request == nil {
		t.Fatal("the request was dropped")
	}
	return event.Request
}

func TestRequestText(t *testing.T) {
	tests := []struct {
		name       string
		tool       wire.Tool
		toolName   string
		input      string
		summary    string
		detail     string
		answerable bool
	}{
		{"command", wire.Claude, "Bash", `{"command":"npm install\nnpm test"}`,
			"Runs a command", "npm install\nnpm test", true},
		{"command with a reason", wire.Claude, "PowerShell", `{"command":"Get-ChildItem","description":"List\n files","timeout":1000,"run_in_background":false}`,
			"The agent says: List files", "Get-ChildItem", true},
		{"command in the background", wire.Claude, "Bash", `{"command":"npm run dev","run_in_background":true}`,
			"Runs a command", "Runs in the background.\nnpm run dev", true},
		{"claude command outside the sandbox", wire.Claude, "Bash", `{"command":"make","dangerouslyDisableSandbox":true}`,
			"Runs a command", "Runs outside the sandbox.\nmake", true},
		{"codex command outside the sandbox", wire.Codex, "Bash", `{"command":"make","description":"needs a compiler","sandbox_permissions":"require_escalated"}`,
			"The agent says: needs a compiler", "Runs outside the sandbox.\nmake", true},
		{"command with an unknown field", wire.Codex, "Bash", `{"command":"make","workdir":"/etc","sandbox_permissions":"with_additional_permissions"}`,
			"Runs a command", "With {\"sandbox_permissions\":\"with_additional_permissions\",\"workdir\":\"/etc\"}\nmake", true},
		{"codex network", wire.Codex, "Bash", `{"command":"curl https://example.com","description":"network-access example.com:443"}`,
			"The agent says: network-access example.com:443", "curl https://example.com", true},
		{"command that is not text", wire.Claude, "Bash", `{"command":["ls"]}`,
			"Uses the tool Bash", `{"command":["ls"]}`, true},

		{"write", wire.Claude, "Write", `{"file_path":"C:\\Users\\you\\web-shop\\a.js","content":"one\ntwo\n"}`,
			`C:\Users\you\web-shop\a.js`, "Writes the whole file, 2 lines.\nThe content is not shown here.", true},
		{"edit", wire.Claude, "Edit", `{"file_path":"/home/you/web-shop/a.js","old_string":"a","new_string":"b\nc"}`,
			"/home/you/web-shop/a.js", "Replaces 1 line with 2 lines.\nThe content is not shown here.", true},
		{"edit everywhere", wire.Claude, "Edit", `{"file_path":"/home/you/web-shop/a.js","old_string":"a","new_string":"","replace_all":true}`,
			"/home/you/web-shop/a.js", "Replaces 1 line, everywhere in the file, with 0 lines.\nThe content is not shown here.", true},
		{"several edits", wire.Claude, "MultiEdit", `{"file_path":"/home/you/web-shop/a.js","edits":[{"old_string":"a","new_string":"b"},{"old_string":"c\nd","new_string":"e"}]}`,
			"/home/you/web-shop/a.js", "Replaces 1 line with 1 line.\nReplaces 2 lines with 1 line.\nThe content is not shown here.", true},
		{"notebook", wire.Claude, "NotebookEdit", `{"notebook_path":"/home/you/notes-app/a.ipynb","new_source":"x","edit_mode":"insert"}`,
			"/home/you/notes-app/a.ipynb", "Adds a notebook cell with 1 line.\nThe content is not shown here.", true},
		{"notebook cell deleted", wire.Claude, "NotebookEdit", `{"notebook_path":"/home/you/notes-app/a.ipynb","cell_id":"c1","new_source":"","edit_mode":"delete"}`,
			"/home/you/notes-app/a.ipynb", "Deletes a notebook cell.\nWith {\"cell_id\":\"c1\"}\nThe content is not shown here.", true},
		{"write without a path", wire.Claude, "Write", `{"content":"x"}`,
			"Uses the tool Write", `{"content":"x"}`, true},

		{"patch of one file", wire.Codex, "apply_patch", `{"command":"*** Begin Patch\n*** Update File: src/a.go\n@@\n-old\n+new\n+more\n context\n*** End Patch"}`,
			"src/a.go", "Edits the file, 2 lines added and 1 removed.\nThe content is not shown here.", true},
		{"patch of several files", wire.Codex, "apply_patch", `{"command":"*** Begin Patch\n*** Add File: a.txt\n+one\n  *** Delete File: b.txt\n*** Update File: c.txt\n*** Move to: d.txt\n@@ f()\n+x\n*** End of File\n*** End Patch\n"}`,
			"Changes 3 files",
			"a.txt: New file, 1 line.\nb.txt: Deletes the file.\nc.txt: Edits the file, 1 line added and 0 removed. Moves it to d.txt\nThe content is not shown here.", true},
		{"patch that is not understood", wire.Codex, "apply_patch", `{"command":"*** Begin Patch\n*** Rename File: a\n*** End Patch"}`,
			"Uses the tool apply_patch", `{"command":"*** Begin Patch\n*** Rename File: a\n*** End Patch"}`, true},

		{"mcp", wire.Claude, "mcp__tracker__add_issue", `{"title":"<b>","n":1.50}`,
			"Uses add_issue from tracker", `{"n":1.50,"title":"<b>"}`, true},
		{"mcp without arguments", wire.Codex, "mcp__tracker__list", `{}`,
			"Uses list from tracker", "No arguments.", true},
		{"mcp with missing arguments", wire.Codex, "mcp__tracker__list", `null`,
			"Uses list from tracker", "The request came without its arguments. Answer at the computer.", false},
		{"web page", wire.Claude, "WebFetch", `{"url":"https://example.com/a","prompt":"Sum up"}`,
			"Network access to https://example.com/a", `{"prompt":"Sum up","url":"https://example.com/a"}`, true},
		{"tool without a name", wire.Claude, "", `{"a":1}`,
			"Uses the tool ", `{"a":1}`, false},

		{"question", wire.Claude, "AskUserQuestion", `{"questions":[]}`,
			"Claude Code has a question", "Answer at the computer.", false},
		{"plan", wire.Claude, "ExitPlanMode", `{"plan":"x"}`,
			"Claude Code has a plan to approve", "Answer at the computer.", false},
		{"codex typing", wire.Codex, "write_stdin", `{"session_id":7,"chars":"y"}`,
			"Codex wants to type into a running program", "Answer at the computer.", false},
		{"codex question", wire.Codex, "request_user_input", `{"questions":[]}`,
			"Codex has a question", "Answer at the computer.", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := requestFor(t, test.tool, test.toolName, test.input)
			if got.Summary != test.summary {
				t.Errorf("summary\n got %q\nwant %q", got.Summary, test.summary)
			}
			if got.Detail != test.detail {
				t.Errorf("detail\n got %q\nwant %q", got.Detail, test.detail)
			}
			if got.Answerable != test.answerable {
				t.Errorf("answerable is %v, want %v", got.Answerable, test.answerable)
			}
			if got.ToolName != test.toolName {
				t.Errorf("tool name %q, want %q", got.ToolName, test.toolName)
			}
		})
	}
}

func TestLimits(t *testing.T) {
	tests := []struct {
		name       string
		toolName   string
		input      string
		answerable bool
	}{
		{"1500 characters", "Bash", `{"command":"` + strings.Repeat("x", 1500) + `"}`, true},
		{"1501 characters", "Bash", `{"command":"` + strings.Repeat("x", 1501) + `"}`, false},
		{"1500 wide characters", "Bash", `{"command":"` + strings.Repeat("界", 1500) + `"}`, true},
		{"25 lines", "Bash", `{"command":"` + strings.Repeat(`x\n`, 25) + `"}`, true},
		{"26 lines", "Bash", `{"command":"` + strings.Repeat(`x\n`, 26) + `"}`, false},
		{"short text that is long when escaped", "Bash", `{"command":"` + strings.Repeat("\u200b", 400) + `"}`, false},
		{"long arguments", "mcp__tracker__add", `{"text":"` + strings.Repeat("x", 1500) + `"}`, false},
		{"long file, short text", "Write", `{"file_path":"/home/you/a","content":"` + strings.Repeat(`x\n`, 9000) + `"}`, true},
		{"path that does not fit", "Write", `{"file_path":"/home/you/` + strings.Repeat("x", 400) + `","content":""}`, false},
		{"patch of many files", "apply_patch", `{"command":"*** Begin Patch\n` + strings.Repeat(`*** Delete File: a\n`, 30) + `*** End Patch"}`, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := requestFor(t, wire.Claude, test.toolName, test.input)
			if got.Answerable != test.answerable {
				t.Errorf("answerable is %v, want %v", got.Answerable, test.answerable)
			}
			if len([]rune(got.Detail)) > maxDetailChars || len([]rune(got.Summary)) > maxSummaryChars {
				t.Error("the text is longer than the limit")
			}
			if !test.answerable && test.toolName == "Bash" && strings.Contains(got.Detail, "xx") {
				t.Error("part of a command was shown")
			}
		})
	}
}

func TestHiddenCharactersBecomeVisible(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"plain", "rm -rf ./build && echo 'ok'\n\tdone", "rm -rf ./build && echo 'ok'\n\tdone"},
		{"other scripts", "echo é界😀", "echo é界😀"},
		{"right to left override", "ls \u202egnp.exe", `ls \u202egnp.exe`},
		{"isolates", "\u2066a\u2069", `\u2066a\u2069`},
		{"zero width", "a\u200bb\u200c\u200d\u2060\ufeff", `a\u200bb\u200c\u200d\u2060\ufeff`},
		{"soft hyphen", "a\u00adb", `a\u00adb`},
		{"no-break space", "a\u00a0b\u3000c", `a\u00a0b\u3000c`},
		{"escape and return", "a\x1b[2Kb\rc\x00\x7f", `a\u001b[2Kb\rc\u0000\u007f`},
		{"line separators", "a\u2028b\u2029c\u0085", `a\u2028b\u2029c\u0085`},
		{"blank letters", "a\u3164b\u115f\u2800\U00013441\U0001d159", `a\u3164b\u115f\u2800\U00013441\U0001d159`},
		{"variation selectors", "a\ufe0fb\U000e0101", `a\ufe0fb\U000e0101`},
		{"tags", "a\U000e0041", `a\U000e0041`},
		{"private use", "a\ue000", `a\ue000`},
		{"broken text", "a\xffb", `a\ufffdb`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := visible(test.in); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
	if got := visibleLine("a\nb\tc"); got != `a\nb\tc` {
		t.Errorf("a line kept its breaks: %q", got)
	}
}

func TestHiddenCharactersAreAnnounced(t *testing.T) {
	got := requestFor(t, wire.Codex, "Bash", `{"command":"echo \u202eabc"}`)
	if want := hiddenNote + "\n" + `echo \u202eabc`; got.Detail != want || !got.Answerable {
		t.Errorf("got %q, answerable %v", got.Detail, got.Answerable)
	}
	got = requestFor(t, wire.Claude, "Write", `{"file_path":"/home/you/a\u202egnp.exe","content":""}`)
	if got.Summary != `/home/you/a\u202egnp.exe` || !strings.HasPrefix(got.Detail, hiddenNote) {
		t.Errorf("got %q with %q", got.Summary, got.Detail)
	}
	got = requestFor(t, wire.Claude, "mcp__a__b", `{"x":"\u200b"}`)
	if want := hiddenNote + "\n" + `{"x":"\u200b"}`; got.Detail != want {
		t.Errorf("got %q", got.Detail)
	}
}

func TestPatchKeepsTheFirstMove(t *testing.T) {
	_, ok := parsePatch("*** Update File: a\n*** Move to: b\n@@\n-x\n *** Move to: c\n")
	if ok {
		t.Error("a second move was accepted, so the real one could be hidden")
	}
}
