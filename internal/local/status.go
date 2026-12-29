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

	line, err := wire.Encode(statusLine{V: wire.Version, Op: statusOp})
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(line); err != nil {
		return nil, fmt.Errorf("ask agentdeck for its status: %w", err)
	}
	reply, err := bufio.NewReader(io.LimitReader(conn, wire.MaxLine)).ReadBytes('\n')
	if err != nil || !json.Valid(reply) {
		return nil, errors.New("agentdeck is running but did not give its status. Restart it and try again")
	}
	return json.RawMessage(reply[:len(reply)-1]), nil
}
