package desktop

import "strings"

// processInfo is what is needed to follow a process to its parents.
type processInfo struct {
	parent  uint32
	started int64
	name    string // file name of the program
}

const maxAncestors = 32

// ancestors returns pid and the processes that started it, nearest first. It
// stops where it cannot be sure. Windows reuses process ids, so a parent that
// started after its child is a stranger with the same number. It also stops
// at Explorer, whose windows never belong to a session.
func ancestors(pid uint32, look func(uint32) (processInfo, bool)) []uint32 {
	var chain []uint32
	p, ok := look(pid)
	for ok && len(chain) < maxAncestors && !strings.EqualFold(p.name, "explorer.exe") {
		chain = append(chain, pid)
		child := p
		pid = child.parent
		p, ok = look(pid)
		ok = ok && p.started <= child.started
	}
	return chain
}
