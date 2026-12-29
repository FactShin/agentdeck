package hookclient

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	"agentdeck/internal/wire"
)

// A longer request is not answerable on the pad, because nobody can check it on
// a small card.
const (
	maxDetailChars = 1500
	maxDetailLines = 25
)

const (
	maxNameChars    = 120
	maxSummaryChars = 300
)

const (
	atComputer = "Answer at the computer."
	notShown   = "The content is not shown here."
)

// screenOnly holds the tools for which a plain yes is not a valid answer, or
// approves something the payload does not describe.
var screenOnly = map[string]string{
	"AskUserQuestion":     "Claude Code has a question",
	"ExitPlanMode":        "Claude Code has a plan to approve",
	"request_user_input":  "Codex has a question",
	"request_permissions": "Codex asks for more permissions",
	"write_stdin":         "Codex wants to type into a running program",
}

// description is what the user gets to read about a request.
type description struct {
	summary string // one line
	detail  string
	// partial is set when something the user has to see is missing.
	partial bool
}

// newRequest describes a permission request. With readsOneWay false, what is
// shown might not be what the agent is about to do, so the pad may not answer.
func newRequest(payload fields, readsOneWay bool) (*wire.Request, error) {
	id, err := newRequestID()
	if err != nil {
		return nil, err
	}
	name := payload.text("tool_name")
	visibleName := visibleLine(name)
	request := &wire.Request{ID: id, ToolName: shorten(visibleName, maxNameChars)}

	if summary, ok := screenOnly[name]; ok {
		request.Summary, request.Detail = summary, atComputer
		return request, nil
	}
	if !readsOneWay {
		request.Summary, request.Detail = "This request can be read in two ways", atComputer
		return request, nil
	}
	d := describe(name, payload["tool_input"])
	request.Summary, request.Detail = d.summary, d.detail
	request.Answerable = name != "" && request.ToolName == visibleName && !d.partial
	return request, nil
}

func describe(name string, input json.RawMessage) description {
	var d description
	args, _ := parseFields(input)
	switch name {
	case "Bash", "PowerShell", "Monitor":
		d = describeShell(args)
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		d = describeEdit(name, args)
	case "apply_patch":
		d = describePatch(args)
	}
	if d.detail == "" {
		d = describeOther(name, input, args)
	}
	return d.checked()
}

// checked makes hidden characters visible and refuses what cannot be shown in
// full, or not so that it is seen.
func (d description) checked() description {
	summary, detail := visibleLine(d.summary), visible(d.detail)
	if summary != d.summary || detail != d.detail {
		detail = hiddenNote + "\n" + detail
	}
	size := utf8.RuneCountInString(detail)
	switch {
	case size > maxDetailChars || countLines(detail) > maxDetailLines:
		detail = fmt.Sprintf("Too long to show here (%s, %d characters). %s", lines(countLines(detail)), size, atComputer)
		d.partial = true
	case emptyStretch.MatchString(d.summary) || emptyStretch.MatchString(d.detail):
		detail = "A long gap in it could hide a part. " + atComputer
		d.partial = true
	}
	if utf8.RuneCountInString(summary) > maxSummaryChars {
		d.partial = true
	}
	d.summary, d.detail = shorten(summary, maxSummaryChars), detail
	return d
}

// others spells out the fields that are not among the known ones, so that
// nothing in the input goes unmentioned.
func others(args fields, known ...string) string {
	rest := maps.Clone(args)
	for _, name := range known {
		delete(rest, name)
	}
	if len(rest) == 0 {
		return ""
	}
	return "With " + compact(rest) + "\n"
}

// shellOptions says what the options of a command mean. Any other value is
// shown as it is.
var shellOptions = []struct{ name, value, meaning string }{
	{"run_in_background", "false", ""},
	{"run_in_background", "true", "Runs in the background.\n"},
	{"dangerouslyDisableSandbox", "false", ""},
	{"dangerouslyDisableSandbox", "true", "Runs outside the sandbox.\n"},
	{"sandbox_permissions", `"require_escalated"`, "Runs outside the sandbox.\n"},
}

// describeShell shows the whole command. Anything else in the input that
// changes what a yes means goes in front of it.
func describeShell(args fields) description {
	command := args.text("command")
	if command == "" {
		return description{}
	}
	d := description{summary: "Runs a command"}
	known := []string{"command"}
	// The agent writes this text, so it may be wrong. Codex uses the same field
	// for "network-access HOST", which looks no different from an agent's claim.
	if claim, ok := args.lookupText("description"); ok {
		known = append(known, "description")
		if claim = strings.Join(strings.Fields(claim), " "); claim != "" {
			d.summary = "The agent says: " + shorten(claim, maxSummaryChars/2)
		}
	}
	if args.isNumber("timeout") {
		known = append(known, "timeout")
	}
	for _, option := range shellOptions {
		if string(args[option.name]) == option.value {
			known = append(known, option.name)
			d.detail += option.meaning
		}
	}
	d.detail += others(args, known...) + command
	return d
}

func describeEdit(name string, args fields) description {
	path := args.text("file_path")
	var what string
	switch name {
	case "Write":
		if content, ok := args.lookupText("content"); ok {
			what = "Writes the whole file, " + lines(countLines(content)) + ".\n" + others(args, "file_path", "content")
		}
	case "Edit":
		what = describeReplacement(args, "file_path")
	case "MultiEdit":
		var edits []fields
		if json.Unmarshal(args["edits"], &edits) != nil {
			return description{}
		}
		for _, edit := range edits {
			one := describeReplacement(edit)
			if one == "" {
				return description{}
			}
			what += one
		}
		what += others(args, "file_path", "edits")
	case "NotebookEdit":
		path, what = args.text("notebook_path"), describeCell(args)
	}
	if path == "" || what == "" {
		return description{}
	}
	return description{summary: path, detail: what + notShown}
}

// describeReplacement describes one edit. Known names a field that the caller
// shows.
func describeReplacement(args fields, known ...string) string {
	before, okBefore := args.lookupText("old_string")
	after, okAfter := args.lookupText("new_string")
	if !okBefore || !okAfter {
		return ""
	}
	known = append(known, "old_string", "new_string")
	what := "Replaces " + lines(countLines(before))
	switch string(args["replace_all"]) {
	case "true":
		what += ", everywhere in the file,"
		known = append(known, "replace_all")
	case "false":
		known = append(known, "replace_all")
	}
	return what + " with " + lines(countLines(after)) + ".\n" + others(args, known...)
}

func describeCell(args fields) string {
	known := []string{"notebook_path", "edit_mode"}
	source, ok := args.lookupText("new_source")
	if ok {
		known = append(known, "new_source")
	}
	size := lines(countLines(source))
	var what string
	switch mode := string(args["edit_mode"]); {
	case mode == `"delete"`:
		what = "Deletes a notebook cell.\n"
	case !ok:
		return ""
	case mode == "", mode == `"replace"`:
		what = "Replaces a notebook cell with " + size + ".\n"
	case mode == `"insert"`:
		what = "Adds a notebook cell with " + size + ".\n"
	default:
		return ""
	}
	return what + others(args, known...)
}

// describeOther shows the arguments of any other tool as JSON.
func describeOther(name string, input json.RawMessage, args fields) description {
	d := description{summary: "Uses the tool " + name}
	if server, tool, ok := strings.Cut(strings.TrimPrefix(name, "mcp__"), "__"); ok && strings.HasPrefix(name, "mcp__") {
		d.summary = "Uses " + tool + " from " + server
	}
	if url := args.text("url"); name == "WebFetch" && url != "" {
		d.summary = "Network access to " + url
	}
	switch text := string(canonical(input)); text {
	case "", "null":
		d.detail = "The request came without its arguments. " + atComputer
		d.partial = true
	case "{}":
		d.detail = "No arguments."
	default:
		d.detail = text
	}
	return d
}

func compact(f fields) string {
	raw, err := json.Marshal(f)
	if err != nil {
		return "something that cannot be shown"
	}
	return string(canonical(raw))
}
