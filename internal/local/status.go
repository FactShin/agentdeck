package local

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"agentdeck/internal/wire"
)

// ErrNotRunning means that no companion is using the folder.
var ErrNotRunning = errors.New("agentdeck is not running")

const statusTime = 3 * time.Second

// Status asks the companion that uses home for its status.
func Status(ctx context.Context, home string) (json.RawMessage, error) {
	return control(ctx, home, statusOp)
}

// Stop ends the companion that uses home, the way Ctrl+C does, and waits until
// it is gone.
func Stop(ctx context.Context, home string) error {
	if _, err := control(ctx, home, stopOp); err != nil {
		return err
	}
	for {
		if _, err := Status(ctx, home); errors.Is(err, ErrNotRunning) {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("agentdeck was told to stop but is still running")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func control(ctx context.Context, home, op string) (json.RawMessage, error) {
	path, err := SocketPath(home)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, statusTime)
	defer cancel()

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", path)
	if notListening(err) {
		return nil, ErrNotRunning
	}
	if err != nil {
		return nil, fmt.Errorf("connect to agentdeck: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	defer stop()

	line, err := wire.Encode(statusLine{V: wire.Version, Op: op})
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(line); err != nil {
		return nil, fmt.Errorf("talk to agentdeck: %w", err)
	}
	reply, err := bufio.NewReader(io.LimitReader(conn, wire.MaxLine)).ReadBytes('\n')
	if err != nil || !json.Valid(reply) {
		return nil, errors.New("agentdeck is running but does not answer. Stop the program and start it again")
	}
	return json.RawMessage(reply[:len(reply)-1]), nil
}
