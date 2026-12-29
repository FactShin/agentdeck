package app

import (
	"context"
	"errors"
	"log/slog"

	"agentdeck/internal/config"
	"agentdeck/internal/desktop"
	"agentdeck/internal/local"
	"agentdeck/internal/tailnet"
	"agentdeck/internal/wire"
)

// RunSatellite passes this computer's sessions to the paired hub until ctx
// ends.
func RunSatellite(ctx context.Context, home string, c config.Config, log *slog.Logger) error {
	if err := local.EnsurePrivate(home); err != nil {
		return err
	}
	if _, err := tailnet.LoadHub(home); errors.Is(err, tailnet.ErrNotJoined) {
		log.Warn("this computer is not paired yet: run \"agentdeck pair NAME\" on the computer with the pad")
	}
	id, err := tailnet.LoadIdentity(home, local.WritePrivate)
	if err != nil {
		return err
	}
	link, err := tailnet.NewSatellite(tailnet.SatelliteOptions{
		Identity:    id,
		Hub:         func() (tailnet.HubInfo, error) { return tailnet.LoadHub(home) },
		ForgetAfter: c.ForgetAfter,
		Alive:       desktop.Alive,
		Log:         log,
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	linkDone := make(chan struct{})
	go func() {
		defer close(linkDone)
		link.Run(ctx)
	}()
	err = local.Serve(ctx, home, satelliteHandler{link, cancel})
	cancel()
	<-linkDone
	return err
}

type satelliteHandler struct {
	link *tailnet.Satellite
	stop func()
}

func (s satelliteHandler) Stop() { s.stop() }

func (s satelliteHandler) Event(ev wire.Event) { s.link.Event(ev) }

func (s satelliteHandler) Ask(ev wire.Event, answer func(wire.Decision)) func() {
	return s.link.Ask(ev, answer)
}

func (s satelliteHandler) Status() any {
	return Status{Role: string(config.Satellite), Linked: s.link.Connected(), Network: s.link.Problem()}
}
