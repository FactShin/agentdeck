package install

import "strings"

// programName is how our own entries are recognised, whatever folder they
// point to.
const programName = "agentdeck-hook"

// shellQuote makes s one plain word for sh.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// powerShellQuote makes s one plain string for PowerShell, which ends a quoted
// string at a curly quote as well as at a straight one.
func powerShellQuote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\'', '\u2018', '\u2019', '\u201a', '\u201b':
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// cutWord splits a shell command line, for sh or for PowerShell, into the
// program it starts and the text behind that.
func cutWord(command string) (program, rest string) {
	command = strings.TrimSpace(command)
	command = strings.TrimSpace(strings.TrimPrefix(command, "&"))
	var word strings.Builder
	var quote rune
	runes := []rune(command)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote = r
		case r == '\\' && i+1 < len(runes) && (runes[i+1] == '\'' || runes[i+1] == '"'):
			i++
			word.WriteRune(runes[i])
		case r == ' ' || r == '\t' || r == '\n':
			return word.String(), string(runes[i:])
		default:
			word.WriteRune(r)
		}
	}
	return word.String(), ""
}

// baseName returns the file name of a program without ".exe". It splits at both
// kinds of slash, because a settings file may come from another system.
func baseName(path string) string {
	name := path[strings.LastIndexAny(path, `/\`)+1:]
	if len(name) > 4 && strings.EqualFold(name[len(name)-4:], ".exe") {
		name = name[:len(name)-4]
	}
	return name
}
