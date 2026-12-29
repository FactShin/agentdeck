package tailnet

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const (
	// PairingTTL is how long a pairing code is valid.
	PairingTTL = 10 * time.Minute

	maxFailures = 5 // wrong tries on one code, from all computers together
	secretSize  = 16
)

var (
	errBadCode   = errors.New("wrong, expired or used pairing code")
	errNameTaken = errors.New("another computer already has that name, unpair it first")
)

// pending is the one pairing code that can be used right now. The secret
// itself is only in the code. What is stored here can check a proof but not
// make one, see prove.
type pending struct {
	V          int       `json:"v"`
	SecretHash []byte    `json:"secret_hash"`
	Name       string    `json:"name,omitempty"`
	MayApprove bool      `json:"may_approve"`
	Expires    time.Time `json:"expires"`
	Failures   int       `json:"failures"`
}

// offer makes p the pending code. It replaces an older one.
func (s *Store) offer(p pending) error {
	return s.locked(func() error {
		if p.Name != "" {
			peers, err := s.readPeers()
			if err != nil {
				return err
			}
			if i := indexByName(peers, p.Name); i >= 0 {
				return fmt.Errorf("%s: %w", peers[i].Name, errNameTaken)
			}
		}
		return s.writePending(p)
	})
}

// redeem uses up the pending code and pairs the computer with this
// fingerprint. Whatever is wrong with the code, the caller learns only
// errBadCode.
func (s *Store) redeem(proof, binding []byte, fingerprint string) (Peer, error) {
	var added Peer
	err := s.locked(func() error {
		p, err := s.readPending()
		if err != nil {
			return err
		}
		if left := p.Expires.Sub(s.now()); left <= 0 || left > PairingTTL {
			return errors.Join(errBadCode, s.dropPending())
		}
		if !p.proven(proof, binding) {
			if p.Failures++; p.Failures >= maxFailures {
				return errors.Join(errBadCode, s.dropPending())
			}
			return errors.Join(errBadCode, s.writePending(p))
		}
		// The code has to be gone before anything is paired with it.
		if err := s.dropPending(); err != nil {
			return err
		}
		added, err = s.addPeer(p, fingerprint)
		return err
	})
	if err != nil {
		return Peer{}, err
	}
	return added, nil
}

// addPeer pairs a computer, or replaces its entry if it was paired before.
func (s *Store) addPeer(p pending, fingerprint string) (Peer, error) {
	peers, err := s.readPeers()
	if err != nil {
		return Peer{}, err
	}
	kept := peers[:0]
	for _, q := range peers {
		if !sameFingerprint(q.Fingerprint, fingerprint) {
			kept = append(kept, q)
		}
	}
	name := p.Name
	if name == "" {
		name = "computer-" + fingerprint[:8]
	}
	if indexByName(kept, name) >= 0 {
		return Peer{}, errNameTaken
	}
	added := Peer{Name: name, Fingerprint: fingerprint, MayApprove: p.MayApprove, AddedAt: s.now().UTC().Truncate(time.Second)}
	return added, s.writePeers(append(kept, added))
}

func (s *Store) readPending() (pending, error) {
	data, err := os.ReadFile(filepath.Join(s.home, pairingFile))
	if errors.Is(err, fs.ErrNotExist) {
		return pending{}, errBadCode
	}
	if err != nil {
		return pending{}, fmt.Errorf("reading %s: %w", pairingFile, err)
	}
	var p pending
	if err := json.Unmarshal(data, &p); err != nil || p.V != 1 || len(p.SecretHash) != sha256.Size {
		return pending{}, fmt.Errorf("%s is damaged, make a new pairing code", pairingFile)
	}
	return p, nil
}

func (s *Store) writePending(p pending) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := s.write(filepath.Join(s.home, pairingFile), data); err != nil {
		return fmt.Errorf("saving %s: %w", pairingFile, err)
	}
	return nil
}

func (s *Store) dropPending() error {
	if err := os.Remove(filepath.Join(s.home, pairingFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing %s: %w", pairingFile, err)
	}
	return nil
}

// The proof works like SCRAM (RFC 5802). A key is made from the secret, and
// the hub stores only the hash of that key. The satellite sends the key masked
// with a value that depends on the hash and on this one connection. The hub
// takes the mask off and hashes the result. So reading pairing.json is not
// enough to pair, and a proof seen on one connection is worthless on another.

func secretKey(secret []byte) []byte { return mac(secret, []byte("agentdeck pairing key")) }

func hashKey(key []byte) []byte {
	sum := sha256.Sum256(key)
	return sum[:]
}

func prove(secret, binding []byte) []byte {
	key := secretKey(secret)
	subtle.XORBytes(key, key, mac(hashKey(key), binding))
	return key
}

func (p pending) proven(proof, binding []byte) bool {
	if len(proof) != sha256.Size {
		return false
	}
	key := make([]byte, sha256.Size)
	subtle.XORBytes(key, proof, mac(p.SecretHash, binding))
	return subtle.ConstantTimeCompare(hashKey(key), p.SecretHash) == 1
}

func mac(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}
