package tailnet

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestIdentityIsMadeOnce(t *testing.T) {
	home := t.TempDir()
	var wg sync.WaitGroup
	got := make([]string, 8)
	for i := range got {
		wg.Go(func() {
			id, err := LoadIdentity(home, writeFile)
			if err != nil {
				t.Error(err)
			}
			got[i] = id.Fingerprint()
		})
	}
	wg.Wait()
	for _, fp := range got {
		if fp != got[0] || !validFingerprint(fp) {
			t.Fatalf("two loads at once gave different or bad identities: %q", got)
		}
	}
}

func TestCertificateSaysNothingAboutTheComputer(t *testing.T) {
	cert, err := x509.ParseCertificate(mustIdentity(t).cert)
	if err != nil {
		t.Fatal(err)
	}
	if got := cert.Subject.String(); got != "CN=agentdeck" {
		t.Errorf("subject is %q", got)
	}
	if n := len(cert.DNSNames) + len(cert.IPAddresses) + len(cert.EmailAddresses); n != 0 {
		t.Errorf("the certificate holds %d names", n)
	}
	if cert.NotBefore.Year() != 2020 {
		t.Error("the certificate tells when it was made")
	}
}

func TestDamagedIdentityIsRefusedAndKept(t *testing.T) {
	good := func(id Identity) identityJSON {
		key, err := x509.MarshalPKCS8PrivateKey(id.key)
		if err != nil {
			t.Fatal(err)
		}
		return identityJSON{V: 1, Key: key, Cert: id.cert}
	}
	a, b := good(mustIdentity(t)), good(mustIdentity(t))
	swapped := a
	swapped.Cert = b.Cert
	changed := a
	changed.Cert = bytes.Clone(a.Cert)
	changed.Cert[len(changed.Cert)-1] ^= 1 // inside the signature
	later := a
	later.V = 2
	for name, f := range map[string]any{
		"not json": "x", "empty": identityJSON{}, "other key": swapped, "changed certificate": changed, "newer version": later,
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, identityFile)
			data, _ := json.Marshal(f)
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadIdentity(home, writeFile); err == nil {
				t.Fatal("loaded a damaged identity")
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(after, data) {
				t.Fatal("the damaged file was replaced")
			}
		})
	}
}
