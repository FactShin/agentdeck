package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const cwdMark = "{cwd}"

// folderTimeout limits the wait for a folder on a network that is gone.
const folderTimeout = 3 * time.Second

// OpenTerminal starts the program argv[0] with the other arguments, apart from
// the companion and without a shell in between. {cwd} in an argument becomes
// the folder. Without {cwd} the program is started in that folder instead.
//
// The folder name comes from an agent's session, so it is treated as hostile:
// it has to be an existing folder, and it is refused wherever a shell or
// another command line would read it. It can take a few seconds if the folder
// is on a network that does not answer.
func OpenTerminal(argv []string, cwd string) error {
	program, args, dir, err := terminalCommand(argv, cwd)
	if err != nil {
		return fmt.Errorf("can't open a terminal: %w", err)
	}
	if err := startDetached(program, args, dir); err != nil {
		return fmt.Errorf("can't open a terminal: start %s: %w", argv[0], err)
	}
	return nil
}

// terminalCommand returns the program's full path, all arguments starting with
// the program as it was written, and the folder to start in.
func terminalCommand(argv []string, cwd string) (program string, args []string, dir string, err error) {
	if len(argv) == 0 || argv[0] == "" {
		return "", nil, "", errors.New("no program is set, fill in [new_session] in agentdeck.toml")
	}
	if cwd, err = cleanFolder(cwd); err != nil {
		return "", nil, "", err
	}
	if program, err = findProgram(argv[0]); err != nil {
		return "", nil, "", err
	}
	if args, err = putFolder(argv, cwd); err != nil {
		return "", nil, "", err
	}
	if !strings.Contains(strings.Join(argv, " "), cwdMark) {
		dir = cwd
	}
	return program, args, dir, nil
}

// cleanFolder checks that cwd is the full path of an existing folder.
func cleanFolder(cwd string) (string, error) {
	if cwd == "" {
		return "", errors.New("the session has no folder")
	}
	cwd = plainPath(cwd)
	if !filepath.IsAbs(cwd) || strings.HasPrefix(cwd, `\\.\`) || strings.HasPrefix(cwd, `\\?\`) {
		return "", errors.New("the session's folder is not a full path")
	}
	cwd = filepath.Clean(cwd)

	type result struct {
		info os.FileInfo
		err  error
	}
	answer := make(chan result, 1)
	go func() {
		info, err := os.Stat(cwd)
		answer <- result{info, err}
	}()
	select {
	case r := <-answer:
		if r.err != nil {
			return "", errors.New("the session's folder is gone or can't be opened")
		}
		if !r.info.IsDir() {
			return "", errors.New("the session's folder is not a folder")
		}
		return cwd, nil
	case <-time.After(folderTimeout):
		return "", errors.New("the session's folder does not answer, check the network")
	}
}

// putFolder replaces {cwd} in the arguments. No shell runs here, so the text
// always stays inside its argument. What is left is a program that reads an
// argument as a command line of its own, and those cases are refused.
func putFolder(argv []string, cwd string) ([]string, error) {
	args := append([]string(nil), argv...)
	for i, arg := range args {
		if !strings.Contains(arg, cwdMark) {
			continue
		}
		if i == 0 {
			return nil, errors.New("{cwd} can't be part of the program's name")
		}
		if strings.ContainsAny(strings.ReplaceAll(arg, cwdMark, ""), " \t\r\n\"'`") {
			return nil, errors.New("{cwd} has to be an argument of its own in [new_session]")
		}
		folder := cwd
		for j, before := range argv[:i] {
			switch name := programName(before); {
			case shells[name]:
				return nil, fmt.Errorf("{cwd} can't be used after %s, because a folder name could then run commands. "+
					"Leave {cwd} out, and the program starts in the session's folder", name)
			case terminals[name] && j == 0:
				if !isFolderOption(argv[i-1], arg) {
					return nil, errors.New("for Windows Terminal {cwd} has to come right after -d")
				}
				folder = escapeForTerminal(cwd)
			}
		}
		args[i] = strings.ReplaceAll(arg, cwdMark, folder)
	}
	return args, nil
}

// shells are the programs that run text from their arguments.
var shells = map[string]bool{
	"cmd": true, "powershell": true, "pwsh": true, "wsl": true, "nu": true,
	"sh": true, "bash": true, "dash": true, "zsh": true, "fish": true, "ksh": true, "csh": true, "tcsh": true,
	"busybox": true, "env": true, "ssh": true, "osascript": true,
	"python": true, "python3": true, "py": true, "perl": true, "ruby": true, "node": true,
	"cscript": true, "wscript": true, "mshta": true, "rundll32": true,
}

// terminals are the names of Windows Terminal.
var terminals = map[string]bool{"wt": true, "wtd": true, "windowsterminal": true}

// programName is the file name in lower case without ".exe". It accepts both
// kinds of slashes on every system.
func programName(arg string) string {
	if i := strings.LastIndexAny(arg, `/\`); i >= 0 {
		arg = arg[i+1:]
	}
	return strings.TrimSuffix(strings.ToLower(arg), ".exe")
}

func isFolderOption(before, arg string) bool {
	if arg == cwdMark {
		return before == "-d" || before == "--startingDirectory"
	}
	return arg == "--startingDirectory="+cwdMark
}

// escapeForTerminal keeps Windows Terminal from starting a second command at
// a semicolon. Terminal splits at ";" but not at "\;", and then turns "\;"
// back into ";". A backslash that was there before stays.
func escapeForTerminal(folder string) string {
	return strings.ReplaceAll(folder, ";", `\;`)
}
