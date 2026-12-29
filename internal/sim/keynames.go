package sim

import (
	"fmt"
	"strings"
)

var modifiers = [8]string{"Ctrl", "Shift", "Alt", "Win", "Right Ctrl", "Right Shift", "Right Alt", "Right Win"}

var keyNames = map[int]string{
	40: "Enter", 41: "Escape", 42: "Backspace", 43: "Tab", 44: "Space", 45: "Minus", 46: "Equal",
	73: "Insert", 74: "Home", 75: "PageUp", 76: "Delete", 77: "End", 78: "PageDown",
	79: "Right", 80: "Left", 81: "Down", 82: "Up",
}

// chord names USB keyboard codes, for example "Shift+Up".
func chord(codes []int) string {
	names := make([]string, len(codes))
	for i, code := range codes {
		names[i] = keyName(code)
	}
	return strings.Join(names, "+")
}

func keyName(code int) string {
	switch {
	case code >= 4 && code <= 29:
		return string(rune('A' + code - 4))
	case code >= 30 && code <= 38:
		return string(rune('1' + code - 30))
	case code == 39:
		return "0"
	case code >= 58 && code <= 69:
		return fmt.Sprintf("F%d", code-57)
	case code >= 104 && code <= 115:
		return fmt.Sprintf("F%d", code-91)
	case code >= 224 && code <= 231:
		return modifiers[code-224]
	}
	if name, ok := keyNames[code]; ok {
		return name
	}
	return fmt.Sprintf("key %d", code)
}
