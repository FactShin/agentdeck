package hookclient

import (
	"fmt"
	"strings"
)

// fileChange is one file named in a Codex patch.
type fileChange struct {
	path    string
	kind    string // "add", "update" or "delete"
	moveTo  string
	added   int
	removed int
}

// describePatch lists every file a Codex patch touches. A patch it does not
// fully understand gives an empty description, and is then shown as it is.
func describePatch(args fields) description {
	changes, ok := parsePatch(args.text("command"))
	if !ok {
		return description{}
	}
	more := others(args, "command") + notShown
	if len(changes) == 1 {
		return description{summary: changes[0].path, detail: changes[0].String() + "\n" + more}
	}
	d := description{summary: fmt.Sprintf("Changes %d files", len(changes))}
	for _, change := range changes {
		d.detail += change.path + ": " + change.String() + "\n"
	}
	d.detail += more
	return d
}

func (c fileChange) String() string {
	switch c.kind {
	case "add":
		return "New file, " + lines(c.added) + "."
	case "delete":
		return "Deletes the file."
	}
	what := fmt.Sprintf("Edits the file, %s added and %d removed.", lines(c.added), c.removed)
	if c.moveTo != "" {
		what += " Moves it to " + c.moveTo
	}
	return what
}

// parsePatch finds the files in a patch. Codex accepts white space around its
// "***" lines in most places, so every such line counts here, wherever it is.
// That can name a file too many, and never one too few. Text that belongs to no
// file makes the patch one that is not understood.
func parsePatch(patch string) ([]fileChange, bool) {
	var changes []fileChange
	for _, line := range strings.Split(patch, "\n") {
		marker, isMarker := strings.CutPrefix(strings.TrimSpace(line), "*** ")
		if !isMarker {
			switch {
			case strings.TrimSpace(line) == "":
			case len(changes) == 0:
				return nil, false
			case line[0] == '+':
				changes[len(changes)-1].added++
			case line[0] == '-':
				changes[len(changes)-1].removed++
			case line[0] != ' ' && !strings.HasPrefix(line, "@@"):
				return nil, false
			}
			continue
		}
		name, path, _ := strings.Cut(marker, ": ")
		switch name {
		case "Begin Patch", "End Patch", "End of File":
		case "Add File":
			changes = append(changes, fileChange{kind: "add", path: path})
		case "Update File":
			changes = append(changes, fileChange{kind: "update", path: path})
		case "Delete File":
			changes = append(changes, fileChange{kind: "delete", path: path})
		case "Move to":
			if len(changes) == 0 || changes[len(changes)-1].moveTo != "" {
				return nil, false
			}
			changes[len(changes)-1].moveTo = path
		default:
			return nil, false
		}
	}
	return changes, len(changes) > 0
}
