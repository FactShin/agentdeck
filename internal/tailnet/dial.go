package tailnet

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"

	"agentdeck/internal/wire"
)

const hubFile = "hub.json"

var (
	// ErrNotJoined means this computer was never paired with a hub.
	ErrNotJoined = errors.New("this computer is not paired yet: run \"agentdeck pair\" on the hub, then \"agentdeck join\" here")

	errWrongHub    = errors.New("the computer that answered is not the hub this computer was paired with")
	errVersion     = errors.New("the hub runs a different version of agentdeck: update both computers")
	errLinkLost    = errors.New("the connection to the hub was lost")
	errRefused     = errors.New("the hub closed the connection")
	errNotPaired   = errors.New("the hub no longer knows this computer: pair it again")
	errCodeRefused = errors.New("the code is wrong, expired or already used: run \"agentdeck pair\" on the hub to get a new one")
)

// HubInfo is what a satellite has to know about its hub.
type HubInfo struct {
	Addr        netip.AddrPort `json:"addr"`
	Fingerprint string         `json:"fingerprint"`
	Name        string         `json:"name"` // what the hub calls this computer, only for display
}

// SaveHub stores the result of Join in home. A running satellite connects to
// the new hub by itself.
func SaveHub(home string, write WriteFunc, hub HubInfo) error {
	data, err := json.MarshalIndent(hub, "", "  ")
	if err != nil {
		return err
	}
	return withLock(home, func() error {
		if err := write(filepath.Join(home, hubFile), data); err != nil {
			return fmt.Errorf("saving %s: %w", hubFile, err)
		}
		return nil
	})
}

// LoadHub returns what SaveHub stored, or ErrNotJoined.
func LoadHub(home string) (HubInfo, error) {
	var data []byte
	err := withLock(home, func() (err error) {
		data, err = os.ReadFile(filepath.Join(home, hubFile))
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return HubInfo{}, ErrNotJoined
	}
	if err != nil {
		return HubInfo{}, fmt.Errorf("reading %s: %w", hubFile, err)
	}
	var hub HubInfo
	if err := json.Unmarshal(data, &hub); err != nil || !hub.Addr.IsValid() || !validFingerprint(hub.Fingerprint) {
		return HubInfo{}, fmt.Errorf("%s is damaged: pair this computer again", hubFile)
	}
	return hub, nil
}

// Join pairs this computer with the hub that made the code. The caller stores
// the result with SaveHub.
func Join(ctx context.Context, code string, id Identity) (HubInfo, error) {
	return join(ctx, code, id, IsTailnet, timing{}.orDefault())
}

func join(ctx context.Context, code string, id Identity, remoteOK func(netip.Addr) bool, t timing) (HubInfo, error) {
	c, err := parseCode(code)
	if err != nil {
		return HubInfo{}, err
	}
	hub := HubInfo{Addr: c.addr, Fingerprint: c.fingerprint}
	l, err := dial(ctx, hub, id, remoteOK, t)
	if err != nil {
		return HubInfo{}, err
	}
	defer l.close()
	defer context.AfterFunc(ctx, l.close)()

	binding, err := l.binding(c.fingerprint, id.Fingerprint())
	if err != nil {
		return HubInfo{}, err
	}
	f, err := l.ask(frame{T: framePair, V: wire.Version, Proof: prove(c.secret, binding)}, framePaired)
	if err != nil {
		return HubInfo{}, err
	}
	if checkName(f.Name) == nil {
		hub.Name = f.Name
	}
	return hub, nil
}

// dial connects to the hub and proves that it is the hub.
func dial(ctx context.Context, hub HubInfo, id Identity, remoteOK func(netip.Addr) bool, t timing) (*link, error) {
	if !remoteOK(hub.Addr.Addr()) {
		return nil, errNotTailnet
	}
	ctx, cancel := context.WithTimeout(ctx, t.connect)
	defer cancel()
	raw, err := new(net.Dialer).DialContext(ctx, "tcp", hub.Addr.String())
	if err != nil {
		return nil, fmt.Errorf("could not reach the hub, check that Tailscale is connected on both computers and agentdeck is running on the hub: %w", withoutAddr(err))
	}
	l, err := newLink(ctx, raw, tls.Client(raw, tlsConfig(id, func(fingerprint string) error {
		if !sameFingerprint(fingerprint, hub.Fingerprint) {
			return errWrongHub
		}
		return nil
	})), t)
	if err != nil {
		raw.Close()
		return nil, fmt.Errorf("could not make a safe connection to the hub: %w", withoutAddr(err))
	}
	return l, nil
}

// ask sends the first frame and waits for the hub to accept it.
func (l *link) ask(f frame, want string) (frame, error) {
	if err := l.write(f); err != nil {
		return frame{}, fmt.Errorf("lost the connection to the hub: %w", withoutAddr(err))
	}
	f, err := l.read()
	if err != nil {
		return frame{}, fmt.Errorf("lost the connection to the hub: %w", withoutAddr(err))
	}
	if f.T == want {
		return f, nil
	}
	switch f.Reason {
	case refusedVersion:
		return frame{}, errVersion
	case refusedCode:
		return frame{}, errCodeRefused
	case refusedNotPaired:
		return frame{}, errNotPaired
	}
	return frame{}, errRefused
}
