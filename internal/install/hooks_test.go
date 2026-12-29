package install

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const claudeStop = `{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "PROGRAM",
            "args": ["claude"],
            "timeout": 5,
            "onFailure": "continue"
          }
        ]
      }
    ]
  }
}
`

const claudePermission = `{
  "hooks": {
    "PermissionRequest": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "PROGRAM",
            "args": ["-wait", "590", "claude"],
            "timeout": 600,
            "onFailure": "continue"
          }
        ]
      }
    ]
  }
}
`

const codexPermission = `{
  "hooks": {
    "PermissionRequest": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "'PROGRAM' -wait 110 codex",
            "commandWindows": "& 'PROGRAM' -wait 110 codex",
            "timeout": 120,
            "statusMessage": "Waiting for your agentdeck pad"
          }
        ]
      }
    ]
  }
}
`

const codexStop = `{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "'PROGRAM' codex",
            "commandWindows": "& 'PROGRAM' codex",
            "timeout": 10,
            "async": true
          }
        ]
      }
    ]
  }
}
`

func TestWrittenHooks(t *testing.T) {
	program := exeIn("bin")
	tests := []struct {
		event string
		hooks []hook
		want  string
	}{
		{"Stop", claudeHooks(program, true), claudeStop},
		{"PermissionRequest", claudeHooks(program, true), claudePermission},
		{"Stop", codexHooks(program), codexStop},
		{"PermissionRequest", codexHooks(program), codexPermission},
	}
	for _, test := range tests {
		doc, err := parseDocument(nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range test.hooks {
			if h.event == test.event {
				doc.addHook(h)
			}
		}
		want := strings.ReplaceAll(test.want, "PROGRAM", strings.Trim(quoted(program), `"`))
		if got := string(doc.bytes()); got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	}
}

func value(h hook, name string) any {
	for _, f := range h.handler {
		if f.name == name {
			return f.value
		}
	}
	return nil
}

func TestEvents(t *testing.T) {
	names := func(hooks []hook) []string {
		var all []string
		for _, h := range hooks {
			all = append(all, h.event)
		}
		slices.Sort(all)
		return all
	}
	if got, want := names(claudeHooks("x", true)), []string{
		"ElicitationResult", "Interrupt", "Notification", "PermissionDenied", "PermissionRequest", "PostToolUse",
		"PostToolUseFailure", "PreToolUse", "SessionEnd", "SessionStart", "Stop", "StopFailure", "SubagentStart",
		"UserPromptSubmit",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("Claude Code events: %q", got)
	}
	if got, want := names(codexHooks("x")), []string{
		"Interrupt", "PermissionRequest", "PostModelRequest", "PostToolUse", "PreModelRequest", "PreToolUse",
		"SessionEnd", "SessionStart", "Stop", "SubagentStart", "UserPromptSubmit",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("Codex events: %q", got)
	}
}

func TestHookRules(t *testing.T) {
	for _, h := range claudeHooks("x", true) {
		if value(h, "onFailure") != "continue" || value(h, "args") == nil || value(h, "timeout").(int) <= 0 {
			t.Errorf("Claude Code %s: %v", h.event, h.handler)
		}
		if value(h, "async") != nil {
			t.Errorf("Claude Code %s runs in the background", h.event)
		}
	}
	waiting := []string{"PermissionRequest", "SessionEnd"}
	for _, h := range codexHooks("x") {
		if value(h, "onFailure") != nil {
			t.Errorf("Codex %s sets onFailure", h.event)
		}
		limit := math.MaxInt
		if h.event == "Interrupt" || h.event == "SessionEnd" {
			limit = 3
		}
		if seconds := value(h, "timeout").(int); seconds < 1 || seconds > limit {
			t.Errorf("Codex %s has a timeout of %d", h.event, seconds)
		}
		if async := value(h, "async") == true; async == slices.Contains(waiting, h.event) {
			t.Errorf("Codex %s: async is %v", h.event, async)
		}
	}
	if claudeAskWaitSeconds >= claudeAskSeconds || codexAskWaitSeconds >= codexAskSeconds {
		t.Error("the program would wait longer than the tool lets it")
	}
}

// FuzzEdit throws any JSON at the editor. Whatever it accepts must stay valid,
// settle after one install, and come back to the same meaning after removing.
func FuzzEdit(f *testing.F) {
	for _, content := range oddFiles {
		f.Add(content)
	}
	f.Add(`{"hooks":{"Stop":[],"PreToolUse":[{}]},"":{"":[[],{}]}}`)
	f.Fuzz(func(t *testing.T, content string) {
		if _, err := load([]byte(content)); err != nil || strings.Contains(content, programName) {
			t.Skip()
		}
		for _, tool := range tools {
			installed := string(install(t, tool, content, exeIn("bin")).After())
			parsed(t, installed)
			if again := install(t, tool, installed, exeIn("bin")); !again.Empty() {
				t.Fatalf("%s: a second install changes\n%s\nto\n%s", tool, installed, again.After())
			}
			removed := string(uninstall(t, tool, installed).After())
			if strings.TrimSpace(strings.TrimPrefix(content, "\ufeff")) == "" {
				content = "{}"
			}
			if got, want := withoutOurs(parsed(t, removed)), withoutOurs(parsed(t, content)); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: got\n%s\nfrom\n%s", tool, removed, content)
			}
		}
	})
}
