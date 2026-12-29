package hookclient

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// stableFields lists, for known tools, the input fields that say what the call
// does and are the same in every event about it. The other fields may come and
// go: Codex adds description and sandbox_permissions to the permission request
// only, and Claude Code adds the answers to a question once it has them. A tool
// that is not listed counts with its whole input, which both tools repeat as is.
var stableFields = map[string][]string{
	"Bash":            {"command"},
	"PowerShell":      {"command"},
	"Monitor":         {"command"},
	"apply_patch":     {"command"},
	"Write":           {"file_path", "content"},
	"Edit":            {"file_path", "old_string", "new_string"},
	"NotebookEdit":    {"notebook_path", "cell_id", "new_source"},
	"WebFetch":        {"url"},
	"WebSearch":       {"query"},
	"AskUserQuestion": {"questions"},
}

// fingerprint names a tool call without revealing it. PreToolUse,
// PermissionRequest and PostToolUse of one call give the same value.
func fingerprint(toolName string, input json.RawMessage) string {
	hash := sha256.New()
	hash.Write([]byte(toolName))
	hash.Write([]byte{0})
	hash.Write(canonical(stablePart(toolName, input)))
	return hex.EncodeToString(hash.Sum(nil)[:16])
}

func stablePart(toolName string, input json.RawMessage) json.RawMessage {
	all, ok := parseFields(input)
	if !ok {
		return input
	}
	part := fields{}
	for _, name := range stableFields[toolName] {
		if value, ok := all[name]; ok {
			part[name] = value
		}
	}
	if len(part) == 0 {
		return input
	}
	raw, err := json.Marshal(part)
	if err != nil {
		return input
	}
	return raw
}

// canonical rewrites JSON on one line with sorted keys and unchanged numbers.
// Input that is not JSON comes back as it is.
func canonical(raw json.RawMessage) []byte {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return raw
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(value) != nil {
		return raw
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}
