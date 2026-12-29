package hookclient

import (
	"path/filepath"
	"strings"
)

// maxParents is how far up to look. Codex starts a shell that starts the hook.
const maxParents = 6

// codexProcess returns the id of the Codex that started this hook, or 0. Codex
// does not say when a session ends, so the companion watches the process, and
// needs it to find the session's window.
func codexProcess(pid int, lookUp func(pid int) (parent int, name string, ok bool)) int {
	for range maxParents {
		parent, name, ok := lookUp(pid)
		if !ok {
			return 0
		}
		name = strings.ToLower(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
		if name == "codex" {
			return pid
		}
		if parent <= 1 || parent == pid {
			return 0
		}
		pid = parent
	}
	return 0
}
