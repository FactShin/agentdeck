package tailnet

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const identityFile = "identity.json"

// Identity is this computer's key and the self-signed certificate made from
// it. The other side recognises this computer by that exact certificate.
type Identity struct {
	key  ed25519.PrivateKey
	cert []byte // DER
}

type identityJSON struct {
	V    int    `json:"v"`
	Key  []byte `json:"key"`  // PKCS #8
	Cert []byte `json:"cert"` // DER
}

// LoadIdentity returns the identity stored in home and makes one the first
// time. A damaged file is an error: replacing it would silently break every
// pairing.
func LoadIdentity(home string, write WriteFunc) (Identity, error) {
	path := filepath.Join(home, identityFile)
	var id Identity
	err := withLock(home, func() error {
		data, err := os.ReadFile(path)
		if err == nil {
			if id, err = parseIdentity(data); err != nil {
				return fmt.Errorf("%s is damaged, delete it and pair your computers again: %w", identityFile, err)
			}
			return nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("reading %s: %w", identityFile, err)
		}
		if id, err = newIdentity(); err != nil {
			return err
		}
		key, err := x509.MarshalPKCS8PrivateKey(id.key)
		if err != nil {
			return fmt.Errorf("encoding the key: %w", err)
		}
		if data, err = json.Marshal(identityJSON{V: 1, Key: key, Cert: id.cert}); err != nil {
			return err
		}
		if err := write(path, data); err != nil {
			return fmt.Errorf("saving %s: %w", identityFile, err)
		}
		return nil
	})
	if err != nil {
		return Identity{}, err
	}
	return id, nil
}

func newIdentity() (Identity, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Identity{}, fmt.Errorf("making a key: %w", err)
	}
	// Anyone on the tailnet can read the hub's certificate, so it says nothing
	// about the computer or when it was made. It never expires because the
	// other side checks for this exact certificate and not for its dates.
	about := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "agentdeck"},
		NotBefore: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:  time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
		KeyUsage:  x509.KeyUsageDigitalSignature,
	}
	cert, err := x509.CreateCertificate(rand.Reader, about, about, pub, key)
	if err != nil {
		return Identity{}, fmt.Errorf("making a certificate: %w", err)
	}
	return Identity{key: key, cert: cert}, nil
}

func parseIdentity(data []byte) (Identity, error) {
	var f identityJSON
	if err := json.Unmarshal(data, &f); err != nil {
		return Identity{}, errors.New("not readable")
	}
	if f.V != 1 {
		return Identity{}, fmt.Errorf("unknown version %d", f.V)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(f.Key)
	if err != nil {
		return Identity{}, errors.New("bad key")
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return Identity{}, errors.New("wrong kind of key")
	}
	cert, err := x509.ParseCertificate(f.Cert)
	if err != nil {
		return Identity{}, errors.New("bad certificate")
	}
	pub, ok := cert.PublicKey.(ed25519.PublicKey)
	if !ok || !pub.Equal(key.Public()) {
		return Identity{}, errors.New("the certificate does not belong to the key")
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		return Identity{}, errors.New("bad certificate signature")
	}
	return Identity{key: key, cert: f.Cert}, nil
}

// Fingerprint identifies this computer.
func (id Identity) Fingerprint() string { return Fingerprint(id.cert) }

// Fingerprint is the SHA-256 of a whole certificate in DER form, in hex.
func Fingerprint(cert []byte) string {
	sum := sha256.Sum256(cert)
	return hex.EncodeToString(sum[:])
}

func sameFingerprint(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func validFingerprint(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size && hex.EncodeToString(b) == s
}
