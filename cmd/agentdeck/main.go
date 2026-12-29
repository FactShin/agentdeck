// Command agentdeck is the companion for the agentdeck pad.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

// version is set when a release is built.
var version = "dev"

const usage = `agentdeck shows your Claude Code and Codex sessions on the pad.

  agentdeck run                 start the companion
  agentdeck run --sim           show your real sessions on a simulated pad (view only)
  agentdeck sim                 try a simulated pad with made-up sessions
  agentdeck status              show what a running companion is doing
  agentdeck stop                stop a running companion, also one that started at login

  agentdeck install             copy the programs to ~/.agentdeck and add the hooks
  agentdeck uninstall           remove the hooks and the login start again
  agentdeck autostart on|off    start the companion when you log in

  agentdeck pair NAME           on the computer with the pad: let another computer in
  agentdeck join CODE           on the other computer: use the code from "pair"
  agentdeck computers           list the paired computers
  agentdeck approve NAME on|off choose whether the pad may answer for a computer
  agentdeck unpair NAME         remove a computer

  agentdeck version

Add --help to a command to see its options.
`

type command func(args []string) error

var commands = map[string]command{
	"run":       cmdRun,
	"sim":       cmdSim,
	"status":    cmdStatus,
	"stop":      cmdStop,
	"install":   cmdInstall,
	"uninstall": cmdUninstall,
	"autostart": cmdAutostart,
	"pair":      cmdPair,
	"join":      cmdJoin,
	"computers": cmdComputers,
	"approve":   cmdApprove,
	"unpair":    cmdUnpair,
	"version": func([]string) error {
		fmt.Println("agentdeck", version)
		return nil
	},
}

func main() {
	if len(os.Args) < 2 || os.Args[1] == "help" || os.Args[1] == "-h" || os.Args[1] == "--help" {
		fmt.Print(usage)
		return
	}
	run, ok := commands[os.Args[1]]
	if !ok {
		fmt.Fprintf(os.Stderr, "agentdeck has no command %q. Run \"agentdeck help\" for the list.\n", os.Args[1])
		os.Exit(2)
	}
	switch err := run(os.Args[2:]); {
	case errors.Is(err, flag.ErrHelp):
	case err != nil:
		fmt.Fprintln(os.Stderr, "agentdeck:", err)
		os.Exit(1)
	}
}

// parse reads the options and checks the number of other arguments, which may
// come before or after them.
func parse(f *flag.FlagSet, args []string, names ...string) ([]string, error) {
	f.SetOutput(os.Stderr)
	f.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: agentdeck %s", f.Name())
		for _, n := range names {
			fmt.Fprint(os.Stderr, " ", n)
		}
		fmt.Fprintln(os.Stderr)
		f.PrintDefaults()
	}
	var rest []string
	for {
		if err := f.Parse(args); err != nil {
			return nil, err
		}
		if f.NArg() == 0 {
			break
		}
		rest = append(rest, f.Arg(0))
		args = f.Args()[1:]
	}
	if len(rest) != len(names) {
		f.Usage()
		return nil, fmt.Errorf("%q needs %d argument(s), got %d", f.Name(), len(names), len(rest))
	}
	return rest, nil
}
