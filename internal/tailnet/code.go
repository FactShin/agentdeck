package tailnet

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"strings"
	"time"
	"unicode"
)

const (
	codeVersion  = 1
	codeChecksum = 3
	codeFixed    = 1 + sha256.Size + secretSize + 2 // before the address
)

// Letters and digits only, so that a double click selects the whole code and
// upper and lower case mean the same.
var codeText = base32.StdEncoding.WithPadding(base32.NoPadding)

// pairingCode is what the user carries from the hub to the other computer.
type pairingCode struct {
	addr        netip.AddrPort
	fingerprint string
	secret      []byte
}

func (c pairingCode) String() string {
	fp, _ := hex.DecodeString(c.fingerprint)
	b := append([]byte{codeVersion}, fp...)
	b = append(b, c.secret...)
	b = binary.BigEndian.AppendUint16(b, c.addr.Port())
	b = append(b, c.addr.Addr().AsSlice()...)
	return codeText.EncodeToString(append(b, checksum(b)...))
}

func parseCode(s string) (pairingCode, error) {
	s = strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, s)
	b, err := codeText.DecodeString(s)
	if err != nil || len(b) < codeFixed+4+codeChecksum {
		return pairingCode{}, errors.New("the code is incomplete, copy all of it")
	}
	b, sum := b[:len(b)-codeChecksum], b[len(b)-codeChecksum:]
	if !bytes.Equal(sum, checksum(b)) {
		return pairingCode{}, errors.New("the code has a mistake in it, copy it again")
	}
	if b[0] != codeVersion {
		return pairingCode{}, errors.New("the code comes from a different version of agentdeck, update both computers")
	}
	addr, ok := netip.AddrFromSlice(b[codeFixed:])
	if !ok {
		return pairingCode{}, errors.New("the code has a mistake in it, copy it again")
	}
	return pairingCode{
		fingerprint: hex.EncodeToString(b[1 : 1+sha256.Size]),
		secret:      b[1+sha256.Size : codeFixed-2],
		addr:        netip.AddrPortFrom(addr, binary.BigEndian.Uint16(b[codeFixed-2:codeFixed])),
	}, nil
}

func checksum(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:codeChecksum]
}

// PairingOptions describe the computer that is about to be paired.
type PairingOptions struct {
	Store    *Store
	Identity Identity // of this hub
	Port     int      // the hub listens on
	// Name is what the hub will call the computer. If it is empty the name is
	// made from the computer's certificate.
	Name string
	// MayApprove lets the pad answer requests from that computer.
	MayApprove bool

	Addr func(context.Context) (netip.Addr, error) // nil means LocalAddr
	// LocalOK is for tests only. Nil means the real check, see HubOptions.
	LocalOK func(netip.Addr) error
}

// NewPairing makes a code that pairs one computer within PairingTTL. It
// replaces an earlier code that was not used.
func NewPairing(ctx context.Context, o PairingOptions) (code string, err error) {
	if o.Name != "" {
		if err := checkName(o.Name); err != nil {
			return "", err
		}
	}
	if err := checkPort(o.Port); err != nil {
		return "", err
	}
	addr, err := localAddr(ctx, o.Addr, o.LocalOK)
	if err != nil {
		return "", err
	}
	secret := make([]byte, secretSize)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	err = o.Store.offer(pending{
		V:          1,
		SecretHash: hashKey(secretKey(secret)),
		Name:       o.Name,
		MayApprove: o.MayApprove,
		Expires:    o.Store.now().Add(PairingTTL).UTC().Truncate(time.Second),
	})
	if err != nil {
		return "", err
	}
	return pairingCode{
		addr:        netip.AddrPortFrom(addr, uint16(o.Port)),
		fingerprint: o.Identity.Fingerprint(),
		secret:      secret,
	}.String(), nil
}

func checkPort(port int) error {
	if port < 1 || port > 65535 {
		return errors.New("the port has to be between 1 and 65535")
	}
	return nil
}
