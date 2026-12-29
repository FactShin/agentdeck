package tailnet

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	peersFile   = "peers.json"
	pairingFile = "pairing.json"
)

// ErrUnknownPeer means no paired computer has that name.
var ErrUnknownPeer = errors.New("no paired computer has that name")

// Peer is a computer that may connect to this hub.
type Peer struct {
	Name        string    `json:"name"` // chosen on the hub, never by the peer
	Fingerprint string    `json:"fingerprint"`
	MayApprove  bool      `json:"may_approve"`
	AddedAt     time.Time `json:"added_at"`
}

type peersJSON struct {
	V     int    `json:"v"`
	Peers []Peer `json:"peers"`
}

// Store holds the paired computers and the pending pairing code. It keeps
// nothing in memory: every question reads the files, so a change made by
// another agentdeck command counts from that moment on.
type Store struct {
	home  string
	write WriteFunc
	now   func() time.Time
}

// NewStore uses the files in home, which has to exist.
func NewStore(home string, write WriteFunc) *Store {
	return &Store{home: home, write: write, now: time.Now}
}

// Peers lists the paired computers.
func (s *Store) Peers() ([]Peer, error) {
	var peers []Peer
	err := s.locked(func() (err error) {
		peers, err = s.readPeers()
		return err
	})
	return peers, err
}

// peer finds a computer by its certificate. ok is false if it is not paired.
func (s *Store) peer(fingerprint string) (p Peer, ok bool, err error) {
	peers, err := s.Peers()
	if err != nil {
		return Peer{}, false, err
	}
	for _, q := range peers {
		if sameFingerprint(q.Fingerprint, fingerprint) {
			p, ok = q, true
		}
	}
	return p, ok, nil
}

// Unpair forgets a computer. A running hub closes its connection within two
// seconds.
func (s *Store) Unpair(name string) error {
	return s.locked(func() error {
		peers, err := s.readPeers()
		if err != nil {
			return err
		}
		i := indexByName(peers, name)
		if i < 0 {
			return ErrUnknownPeer
		}
		return s.writePeers(append(peers[:i], peers[i+1:]...))
	})
}

// SetMayApprove changes whether requests from a computer may be approved on
// the pad. It also applies to requests that are already waiting.
func (s *Store) SetMayApprove(name string, may bool) error {
	return s.locked(func() error {
		peers, err := s.readPeers()
		if err != nil {
			return err
		}
		i := indexByName(peers, name)
		if i < 0 {
			return ErrUnknownPeer
		}
		peers[i].MayApprove = may
		return s.writePeers(peers)
	})
}

func (s *Store) locked(fn func() error) error { return withLock(s.home, fn) }

// The rest expects the lock to be held.

func (s *Store) readPeers() ([]Peer, error) {
	data, err := os.ReadFile(filepath.Join(s.home, peersFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", peersFile, err)
	}
	var f peersJSON
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s is damaged, delete it and pair your computers again", peersFile)
	}
	if f.V != 1 {
		return nil, fmt.Errorf("%s has unknown version %d", peersFile, f.V)
	}
	for i, p := range f.Peers {
		// An empty name would make a peer look like the hub itself.
		if err := checkName(p.Name); err != nil {
			return nil, fmt.Errorf("%s: %w", peersFile, err)
		}
		if !validFingerprint(p.Fingerprint) {
			return nil, fmt.Errorf("%s: bad fingerprint for %s", peersFile, p.Name)
		}
		for _, q := range f.Peers[:i] {
			if strings.EqualFold(p.Name, q.Name) || p.Fingerprint == q.Fingerprint {
				return nil, fmt.Errorf("%s: %s is listed twice", peersFile, p.Name)
			}
		}
	}
	return f.Peers, nil
}

func (s *Store) writePeers(peers []Peer) error {
	data, err := json.MarshalIndent(peersJSON{V: 1, Peers: peers}, "", "  ")
	if err != nil {
		return err
	}
	if err := s.write(filepath.Join(s.home, peersFile), data); err != nil {
		return fmt.Errorf("saving %s: %w", peersFile, err)
	}
	return nil
}

func indexByName(peers []Peer, name string) int {
	for i, p := range peers {
		if strings.EqualFold(p.Name, name) {
			return i
		}
	}
	return -1
}

var goodName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

func checkName(name string) error {
	if !goodName.MatchString(name) {
		return errors.New("a computer's name is 1 to 32 letters, digits, dots, dashes or underscores, and starts with a letter or digit")
	}
	return nil
}
