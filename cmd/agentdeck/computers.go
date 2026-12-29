package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"agentdeck/internal/app"
	"agentdeck/internal/config"
	"agentdeck/internal/local"
	"agentdeck/internal/tailnet"
)

func cmdPair(args []string) error {
	f := flag.NewFlagSet("pair", flag.ContinueOnError)
	approve := f.Bool("approve", false, "let the pad approve requests from that computer, without asking here")
	rest, err := parse(f, args, "NAME")
	if err != nil {
		return err
	}
	home, c, err := settings()
	if err != nil {
		return err
	}
	if c.Role != config.Hub {
		return errors.New("run this on the computer the pad is plugged into")
	}
	if !c.Network.Enabled {
		return errors.New("other computers are turned off. Set enabled = true under [network] in agentdeck.toml, restart agentdeck, and try again")
	}
	running, err := runningNetwork(home)
	if err != nil {
		return err
	}
	if err := local.EnsurePrivate(home); err != nil {
		return err
	}
	name := rest[0]
	if !*approve {
		*approve = confirm(fmt.Sprintf("May the pad approve and decline requests from %s?", name))
	}
	id, err := tailnet.LoadIdentity(home, local.WritePrivate)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	code, err := tailnet.NewPairing(ctx, tailnet.PairingOptions{
		Store: tailnet.NewStore(home, local.WritePrivate), Identity: id,
		Port: c.Network.Port, Name: name, MayApprove: *approve,
	})
	if err != nil {
		return err
	}
	fmt.Printf("On %s, run this within %d minutes:\n\n  agentdeck join %s\n\n", name, int(tailnet.PairingTTL.Minutes()), code)
	fmt.Println("The code works once. Keep it to yourself.")
	if !running {
		fmt.Println("agentdeck is not running here. Start it before you use the code.")
	}
	return nil
}

// runningNetwork reports whether a companion runs here. It fails if that one
// was started before other computers were turned on.
func runningNetwork(home string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := local.Status(ctx, home)
	if errors.Is(err, local.ErrNotRunning) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var s app.Status
	if json.Unmarshal(raw, &s) == nil && s.Network == "off" {
		return false, errors.New("agentdeck was started before you turned on other computers. Run \"agentdeck stop\", start it again, and repeat this")
	}
	return true, nil
}

func cmdJoin(args []string) error {
	f := flag.NewFlagSet("join", flag.ContinueOnError)
	rest, err := parse(f, args, "CODE")
	if err != nil {
		return err
	}
	home, c, err := settings()
	if err != nil {
		return err
	}
	if c.Role != config.Satellite {
		return errors.New("set role = \"satellite\" in agentdeck.toml first: this computer has no pad")
	}
	if err := local.EnsurePrivate(home); err != nil {
		return err
	}
	id, err := tailnet.LoadIdentity(home, local.WritePrivate)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	hub, err := tailnet.Join(ctx, rest[0], id)
	if err != nil {
		return err
	}
	if err := tailnet.SaveHub(home, local.WritePrivate, hub); err != nil {
		return err
	}
	fmt.Println("Paired. The pad's computer calls this one", hub.Name+".")
	return nil
}

func store() (*tailnet.Store, error) {
	home, err := local.Home()
	if err != nil {
		return nil, err
	}
	if err := local.EnsurePrivate(home); err != nil {
		return nil, err
	}
	return tailnet.NewStore(home, local.WritePrivate), nil
}

func cmdComputers(args []string) error {
	f := flag.NewFlagSet("computers", flag.ContinueOnError)
	if _, err := parse(f, args); err != nil {
		return err
	}
	s, err := store()
	if err != nil {
		return err
	}
	peers, err := s.Peers()
	if err != nil {
		return err
	}
	if len(peers) == 0 {
		fmt.Println("No other computers are paired. Add one with \"agentdeck pair NAME\".")
		return nil
	}
	for _, p := range peers {
		may := "shows status only"
		if p.MayApprove {
			may = "the pad may approve"
		}
		fmt.Printf("%-20s %-20s paired %s\n", p.Name, may, p.AddedAt.Local().Format("2 Jan 2006"))
	}
	return nil
}

func cmdApprove(args []string) error {
	f := flag.NewFlagSet("approve", flag.ContinueOnError)
	rest, err := parse(f, args, "NAME", "on|off")
	if err != nil {
		return err
	}
	on, err := onOff(rest[1])
	if err != nil {
		return err
	}
	s, err := store()
	if err != nil {
		return err
	}
	if err := s.SetMayApprove(rest[0], on); err != nil {
		return err
	}
	if on {
		fmt.Println("The pad may now approve and decline requests from", rest[0]+".")
	} else {
		fmt.Println("The pad now only shows the status of", rest[0]+".")
	}
	return nil
}

func cmdUnpair(args []string) error {
	f := flag.NewFlagSet("unpair", flag.ContinueOnError)
	rest, err := parse(f, args, "NAME")
	if err != nil {
		return err
	}
	s, err := store()
	if err != nil {
		return err
	}
	if err := s.Unpair(rest[0]); err != nil {
		return err
	}
	fmt.Println(rest[0], "is no longer paired.")
	return nil
}

func onOff(s string) (bool, error) {
	switch s {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("say on or off, not %q", s)
}

var stdin = bufio.NewReader(os.Stdin)

// confirm is false unless the user clearly says yes.
func confirm(question string) bool {
	fmt.Print(question, " [y/N] ")
	line, _ := stdin.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}
