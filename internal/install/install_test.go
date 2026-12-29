package install

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"agentdeck/internal/wire"
)

const newClaude = "2.1.358 (Claude Code)"

var tools = []wire.Tool{wire.Claude, wire.Codex}

// exeIn returns a path for the hook program that suits this system.
func exeIn(folder string) string {
	if runtime.GOOS == "windows" {
		return `C:\Users\you\` + folder + `\agentdeck-hook.exe`
	}
	return "/home/you/" + folder + "/agentdeck-hook"
}

func target(t *testing.T, tool wire.Tool) Target {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	return Target{Tool: tool, ClaudeVersion: newClaude}
}

func write(t *testing.T, target Target, content string) string {
	t.Helper()
	path, err := target.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func files(t *testing.T, path string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// edit runs a change on text alone. The disk is slow, so only apply_test.go and
// the tests about whole files use it.
func edit(t *testing.T, tool wire.Tool, content string, do func(*Change, *document) error) Change {
	t.Helper()
	change := Change{Tool: tool, exists: true, before: []byte(content), after: []byte(content)}
	doc, err := load(change.before)
	if err != nil {
		t.Fatal(err)
	}
	if err := do(&change, doc); err != nil {
		t.Fatal(err)
	}
	return change
}

func install(t *testing.T, tool wire.Tool, content, exe string) Change {
	t.Helper()
	return installFor(t, tool, newClaude, content, exe)
}

func installFor(t *testing.T, tool wire.Tool, version, content, exe string) Change {
	t.Helper()
	return edit(t, tool, content, func(c *Change, doc *document) error { return c.install(doc, exe, version) })
}

func uninstall(t *testing.T, tool wire.Tool, content string) Change {
	t.Helper()
	return edit(t, tool, content, func(c *Change, doc *document) error { c.uninstall(doc); return nil })
}

func parsed(t *testing.T, content string) any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(strings.TrimPrefix(content, "\ufeff")))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, content)
	}
	return value
}

// Files that are unusual and valid. Each must survive an install followed by a
// removal without a single changed byte.
var oddFiles = map[string]string{
	"plain": `{
  "model": "opus",
  "permissions": {
    "allow": ["Bash(npm test)"]
  }
}
`,
	"no newline at the end": "{\n  \"model\": \"opus\"\n}",
	"strange numbers":       "{\n  \"a\": 1.50,\n  \"b\": 1e3,\n  \"c\": 12345678901234567890,\n  \"d\": -0.0\n}\n",
	"escapes":               "{\n  \"a\\u0062\": \"\\u00e9\\/\\ud83d\\ude00 <&>\",\n  \"é\": \"\\\\\\\"\"\n}\n",
	"tabs":                  "{\n\t\"model\": \"opus\",\n\t\"hooks\": {\n\t\t\"Stop\": [\n\t\t\t{\n\t\t\t\t\"hooks\": [\n\t\t\t\t\t{ \"type\": \"command\", \"command\": \"beep\" }\n\t\t\t\t]\n\t\t\t}\n\t\t]\n\t}\n}\n",
	"CRLF":                  "{\r\n    \"model\": \"opus\",\r\n    \"env\": {}\r\n}\r\n",
	"BOM":                   "\ufeff{\n  \"model\": \"opus\"\n}\n",
	"minified":              `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"beep"}]}]}}`,
	"one line with spaces":  `{ "model": "opus", "hooks": { "Stop": [ { "hooks": [ { "type": "command", "command": "beep" } ] } ] } }` + "\n",
	"odd layout":            "\n\n  {\"a\":1,\n\"b\"  :  [ 1,2 ,3 ]\n   ,\"hooks\":{\"PreToolUse\":[{\"matcher\":\"Bash\",\"hooks\":[]}\n]}}  \n\n",
	"unknown fields": `{
  "hooks": {
    "FutureEvent": [
      {"matcher": "x", "later": [1, {"deep": null}], "hooks": [{"type": "later", "x": 1.0}]}
    ],
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {"type": "command", "command": "guard.sh", "later": true}
        ]
      }
    ]
  },
  "zeta": 1,
  "alpha": 2
}
`,
	"equal groups": `{
  "hooks": {
    "PostToolUse": [
      {"hooks": [{"type": "command", "command": "fmt.sh"}]},
      {"hooks": [{"type": "command", "command": "fmt.sh"}]}
    ]
  }
}
`,
	"names like ours": `{
  "hooks": {
    "Stop": [
      {"hooks": [
        {"type": "command", "command": "echo agentdeck-hook"},
        {"type": "command", "command": "/opt/agentdeck-hook-extra/run.sh"},
        {"type": "command", "command": "my-agentdeck-hook claude"},
        {"type": "http", "url": "http://localhost:9/agentdeck-hook"}
      ]}
    ]
  }
}
`,
}

func TestRoundTrip(t *testing.T) {
	for _, tool := range tools {
		for name, content := range oddFiles {
			t.Run(string(tool)+" "+name, func(t *testing.T) {
				change := install(t, tool, content, exeIn("bin"))
				installed := string(change.After())
				if len(change.Added) == 0 || installed == content {
					t.Fatal("nothing was added")
				}
				if got := withoutOurs(parsed(t, installed)); !reflect.DeepEqual(got, withoutOurs(parsed(t, content))) {
					t.Errorf("something else changed:\n%s", installed)
				}
				checkNewlines(t, content, installed)

				if got := string(uninstall(t, tool, installed).After()); got != content {
					t.Errorf("after removing, got\n%q\nwant\n%q", got, content)
				}
			})
		}
	}
}

func checkNewlines(t *testing.T, before, after string) {
	t.Helper()
	switch {
	case !strings.Contains(strings.TrimSpace(before), "\n"):
		if strings.Contains(strings.TrimSpace(after), "\n") {
			t.Error("a file on one line got line breaks")
		}
	case strings.Contains(before, "\r\n"):
		if strings.Count(after, "\n") != strings.Count(after, "\r\n") {
			t.Error("line endings are mixed")
		}
	default:
		if strings.Contains(after, "\r") {
			t.Error("the file got Windows line endings")
		}
	}
	if strings.HasPrefix(before, "\ufeff") != strings.HasPrefix(after, "\ufeff") {
		t.Error("the byte order mark changed")
	}
}

// withoutOurs drops our handlers from a decoded file, and what is empty after
// that. It shares no code with the package on purpose.
func withoutOurs(value any) any {
	root := value.(map[string]any)
	hooks, ok := root["hooks"].(map[string]any)
	if !ok {
		return root
	}
	for event, list := range hooks {
		var kept []any
		for _, group := range list.([]any) {
			group := group.(map[string]any)
			before, _ := group["hooks"].([]any)
			after := []any{}
			for _, handler := range before {
				raw, _ := json.Marshal(handler)
				if !bytes.Contains(raw, []byte("agentdeck-hook.exe")) && !bytes.Contains(raw, []byte("/you/bin/agentdeck-hook")) {
					after = append(after, handler)
				}
			}
			if len(before) > 0 {
				group["hooks"] = after
			}
			if len(before) == 0 || len(after) > 0 {
				kept = append(kept, group)
			}
		}
		if hooks[event] = kept; len(kept) == 0 {
			delete(hooks, event)
		}
	}
	if len(hooks) == 0 {
		delete(root, "hooks")
	}
	return root
}

func TestSecondInstallChangesNothing(t *testing.T) {
	for _, tool := range tools {
		for name, content := range oddFiles {
			t.Run(string(tool)+" "+name, func(t *testing.T) {
				first := install(t, tool, content, exeIn("bin"))
				again := install(t, tool, string(first.After()), exeIn("bin"))
				if !again.Empty() || len(again.Added)+len(again.Updated)+len(again.Removed) > 0 || again.NeedsApproval {
					t.Errorf("the second plan is not empty: %+v", again)
				}
			})
		}
	}
}

func TestNewProgramPathUpdatesOnlyOurEntries(t *testing.T) {
	for _, tool := range tools {
		for name, content := range oddFiles {
			t.Run(string(tool)+" "+name, func(t *testing.T) {
				before := string(install(t, tool, content, exeIn("old")).After())
				change := install(t, tool, before, exeIn("new"))
				if len(change.Added)+len(change.Removed) > 0 || len(change.Updated) == 0 {
					t.Errorf("added %v, removed %v, updated %v", change.Added, change.Removed, change.Updated)
				}
				folder := func(name string) string { return strings.Trim(quoted(filepath.Dir(exeIn(name))), `"`) }
				if want := strings.ReplaceAll(before, folder("old"), folder("new")); string(change.After()) != want {
					t.Errorf("got\n%s\nwant\n%s", change.After(), want)
				}
			})
		}
	}
}

func TestEmptyFiles(t *testing.T) {
	for _, tool := range tools {
		for name, content := range map[string]string{"empty": "", "blank": " \r\n\t", "empty object": "{}", "only a BOM": "\ufeff"} {
			t.Run(string(tool)+" "+name, func(t *testing.T) {
				installed := string(install(t, tool, content, exeIn("bin")).After())
				parsed(t, installed)
				left := string(uninstall(t, tool, installed).After())
				if left = strings.TrimSpace(strings.TrimPrefix(left, "\ufeff")); left != "{}" {
					t.Errorf("left %q", left)
				}
			})
		}
	}
}

func TestRefusedFiles(t *testing.T) {
	refused := map[string]string{
		"comment":              "{\n  // my settings\n  \"model\": \"opus\"\n}\n",
		"block comment":        `{"model": /* x */ "opus"}`,
		"trailing comma":       "{\n  \"model\": \"opus\",\n}\n",
		"cut off":              `{"model": "opus"`,
		"two objects":          `{}{}`,
		"list":                 `[]`,
		"text":                 `"x"`,
		"null":                 `null`,
		"hooks list":           `{"hooks": []}`,
		"hooks null":           `{"hooks": null}`,
		"hooks twice":          `{"hooks": {}, "hooks": {"Stop": []}}`,
		"event object":         `{"hooks": {"Stop": {"hooks": []}}}`,
		"event twice":          `{"hooks": {"Stop": [], "Stop": []}}`,
		"group text":           `{"hooks": {"Stop": ["beep"]}}`,
		"group hooks object":   `{"hooks": {"Stop": [{"hooks": {"type": "command"}}]}}`,
		"handler text":         `{"hooks": {"Stop": [{"hooks": ["beep"]}]}}`,
		"handler with a twin":  `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "a", "command": "b"}]}]}}`,
		"bad event we ignore":  `{"hooks": {"FutureEvent": 7}}`,
		"UTF-16":               "\xff\xfe{\x00}\x00",
		"BOM and broken":       "\ufeff{",
		"number with a zero":   `{"a": 01}`,
		"single quotes":        `{'a': 1}`,
		"control character":    "{\"a\": \"\x01\"}",
		"group with two lists": `{"hooks": {"Stop": [{"hooks": [], "hooks": []}]}}`,
	}
	for name, content := range refused {
		if _, err := load([]byte(content)); err == nil {
			t.Errorf("%s: the file was accepted", name)
		}
	}
}

func TestRefusedFileIsLeftAlone(t *testing.T) {
	const content = "{\n  \"a\": 1,\n  // no\n  \"b\": 2\n}\n"
	for _, tool := range tools {
		target := target(t, tool)
		path := write(t, target, content)
		_, planErr := Plan(target, exeIn("bin"))
		_, removeErr := Remove(target)
		for _, err := range []error{planErr, removeErr} {
			if err == nil {
				t.Fatal("the file was accepted")
			}
			for _, part := range []string{path, "line 3", "Nothing was changed"} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("the message does not say %q: %v", part, err)
				}
			}
		}
		if read(t, path) != content || len(files(t, path)) != 1 {
			t.Error("something was written")
		}
	}
}

func TestRemoveWithoutAFile(t *testing.T) {
	target := target(t, wire.Codex)
	change, err := Remove(target)
	if err != nil || !change.Empty() {
		t.Fatalf("got %+v, %v", change, err)
	}
	if err := Apply(change); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(change.Path); err == nil {
		t.Error("a file was created")
	}
}

func TestOurCopiesAreMerged(t *testing.T) {
	old := `{"type": "command", "command": ` + quoted(exeIn("old")) + `, "args": ["claude"], "statusMessage": "mine"}`
	change := install(t, wire.Claude, `{
  "hooks": {
    "Stop": [
      {"matcher": "x", "hooks": [{"type": "command", "command": "beep"}, `+old+`]},
      {"hooks": [`+old+`]},
      {"hooks": [`+old+`, `+old+`]}
    ],
    "SubagentStop": [
      {"hooks": [`+old+`]}
    ]
  }
}
`, exeIn("bin"))
	if !slices.Contains(change.Updated, "Stop") || !slices.Equal(change.Removed, []string{"SubagentStop"}) {
		t.Errorf("updated %v, removed %v", change.Updated, change.Removed)
	}
	hooks := parsed(t, string(change.After())).(map[string]any)["hooks"].(map[string]any)
	if _, ok := hooks["SubagentStop"]; ok {
		t.Error("an event we no longer use is still there")
	}
	stop := hooks["Stop"].([]any)
	if len(stop) != 1 {
		t.Fatalf("%d groups are left, want 1", len(stop))
	}
	group := stop[0].(map[string]any)
	if group["matcher"] != "x" {
		t.Error("the matcher of a shared group changed")
	}
	handlers := group["hooks"].([]any)
	if len(handlers) != 2 {
		t.Fatalf("%d handlers are left, want 2", len(handlers))
	}
	ours := handlers[1].(map[string]any)
	if ours["command"] != exeIn("bin") || ours["statusMessage"] != "mine" || ours["onFailure"] != "continue" {
		t.Errorf("our handler is %v", ours)
	}
}

func TestRemoveKeepsTheRestOfASharedGroup(t *testing.T) {
	change := uninstall(t, wire.Codex, `{"hooks": {"Stop": [{"hooks": [
  {"type": "command", "command": "'/opt/a b/agentdeck-hook' codex"},
  {"type": "command", "command": "beep"}
]}, {"hooks": [{"type": "command", "command": "x"}]}]}}`)
	want := `{"hooks": {"Stop": [{"hooks": [
  {"type": "command", "command": "beep"}
]}, {"hooks": [{"type": "command", "command": "x"}]}]}}`
	if got := string(change.After()); got != want {
		t.Errorf("got\n%s", got)
	}
	if len(change.Notes) != 1 || !strings.Contains(change.Notes[0], "approve your other Stop hooks again") {
		t.Errorf("notes: %q", change.Notes)
	}
}

func TestCodexGroupsGoLastAndStay(t *testing.T) {
	change := install(t, wire.Codex, `{"hooks": {"PermissionRequest": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "guard.sh"}]}]}}`, exeIn("bin"))
	if !change.NeedsApproval {
		t.Error("the user is not told to approve the hooks")
	}
	commands := func(content []byte) []string {
		root := parsed(t, string(content)).(map[string]any)
		for key := range root {
			if key != "hooks" {
				t.Errorf("%q was added at the top, which stops Codex from reading the file", key)
			}
		}
		var all []string
		for _, group := range root["hooks"].(map[string]any)["PermissionRequest"].([]any) {
			all = append(all, group.(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string))
		}
		return all
	}
	if got := commands(change.After()); len(got) != 2 || got[0] != "guard.sh" || !strings.Contains(got[1], programName) {
		t.Fatalf("order after install: %q", got)
	}

	// The user adds a hook behind ours. An update must leave ours in between.
	doc, err := load(change.After())
	if err != nil {
		t.Fatal(err)
	}
	doc.add(doc.groups("PermissionRequest"), "", object{{"hooks", []object{{{"type", "command"}, {"command", "late.sh"}}}}})
	change = install(t, wire.Codex, string(doc.bytes()), exeIn("new"))
	if got := commands(change.After()); len(got) != 3 || !strings.Contains(got[1], programName) || got[2] != "late.sh" {
		t.Errorf("order after update: %q", got)
	}
}

func TestInterruptDependsOnTheVersion(t *testing.T) {
	for version, want := range map[string]bool{
		"": false, "unknown": false, "2.1.334": false, "2.1.335": true,
		"2.1.335 (Claude Code)": true, "v2.2.0": true, "3.0.0": true,
	} {
		change := installFor(t, wire.Claude, version, "{}", exeIn("bin"))
		if got := slices.Contains(change.Added, "Interrupt"); got != want {
			t.Errorf("version %q: Interrupt added is %v", version, got)
		}
	}

	// Not knowing the version must not take away what is there.
	installed := string(install(t, wire.Claude, "{}", exeIn("old")).After())
	if change := installFor(t, wire.Claude, "", installed, exeIn("new")); !slices.Contains(change.Updated, "Interrupt") {
		t.Errorf("updated %v", change.Updated)
	}
	if change := installFor(t, wire.Claude, "2.1.300", installed, exeIn("old")); !slices.Equal(change.Removed, []string{"Interrupt"}) {
		t.Errorf("removed %v", change.Removed)
	}
}

func TestOldClaudeIsRefused(t *testing.T) {
	target := target(t, wire.Claude)
	target.ClaudeVersion = "2.1.138"
	if _, err := Plan(target, exeIn("bin")); err == nil {
		t.Error("a version without args was accepted")
	}
}

func TestOtherPermissionHooksAreReported(t *testing.T) {
	change := install(t, wire.Claude, `{"disableAllHooks": true, "hooks": {"PermissionRequest": [{"hooks": [
  {"type": "command", "command": "/opt/tools/guard.sh --token abc"},
  {"type": "http", "url": "https://example.com/hook?key=abc"},
  {"type": "prompt", "prompt": "Is this fine?"}
]}]}}`, exeIn("bin"))
	if want := []string{"guard.sh", "example.com", "prompt hook"}; !slices.Equal(change.OtherPermissionHooks, want) {
		t.Errorf("got %q, want %q", change.OtherPermissionHooks, want)
	}
	if len(change.Notes) != 1 || !strings.Contains(change.Notes[0], "disableAllHooks") {
		t.Errorf("notes: %q", change.Notes)
	}
}

func TestCodexConfigIsReadToo(t *testing.T) {
	target := target(t, wire.Codex)
	path := write(t, target, "\ufeff"+`{"version": 1}`)
	config := "[[hooks.PermissionRequest]]\n[[hooks.PermissionRequest.hooks]]\ntype = \"command\"\ncommand = \"python guard.py\"\n\n[hooks.state.x]\ntrusted_hash = \"y\"\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	change, err := Plan(target, exeIn("bin"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"python"}; !slices.Equal(change.OtherPermissionHooks, want) {
		t.Errorf("got %q, want %q", change.OtherPermissionHooks, want)
	}
	if len(change.Notes) != 2 || !strings.Contains(change.Notes[0], "byte order mark") || !strings.Contains(change.Notes[1], `"version"`) {
		t.Errorf("notes: %q", change.Notes)
	}
}

func TestBadProgramPaths(t *testing.T) {
	target := target(t, wire.Claude)
	bad := []string{"", "agentdeck-hook.exe", filepath.Join(filepath.Dir(exeIn("bin")), "hook.exe"), exeIn("a\nb")}
	if runtime.GOOS == "windows" {
		bad = append(bad, `C:\Users\you\bin\agentdeck-hook`, `C:\Users\you\bin\agentdeck-hook.cmd`)
	}
	for _, path := range bad {
		if _, err := Plan(target, path); err == nil {
			t.Errorf("%q was accepted", path)
		}
	}
}

func TestPlanWritesNothing(t *testing.T) {
	target := target(t, wire.Claude)
	path := write(t, target, `{"a": 1}`)
	change, err := Plan(target, exeIn("bin"))
	if err != nil {
		t.Fatal(err)
	}
	if read(t, path) != `{"a": 1}` || len(files(t, path)) != 1 {
		t.Error("something was written")
	}
	if !json.Valid(change.After()) || change.Path != path || !strings.HasPrefix(change.Backup, path+".agentdeck-") {
		t.Errorf("the plan is incomplete: %+v", change)
	}
}

func TestDefaultPaths(t *testing.T) {
	claude, codex := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	check := func(tool wire.Tool, want string) {
		t.Helper()
		if got, err := (Target{Tool: tool}).Path(); err != nil || got != want {
			t.Errorf("got %q, %v, want %q", got, err, want)
		}
	}
	check(wire.Claude, filepath.Join(claude, "settings.json"))
	check(wire.Codex, filepath.Join(codex, "hooks.json"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	check(wire.Claude, filepath.Join(home, ".claude", "settings.json"))
	check(wire.Codex, filepath.Join(home, ".codex", "hooks.json"))
	if _, err := (Target{Tool: "other"}).Path(); err == nil {
		t.Error("an unknown tool was accepted")
	}
}
