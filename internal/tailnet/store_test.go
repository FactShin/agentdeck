package tailnet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

var testBinding = []byte("one connection")

// testStore has a pending code and returns its secret.
func testStore(t *testing.T, name string) (*Store, []byte) {
	t.Helper()
	s := NewStore(t.TempDir(), writeFile)
	return s, newSecret(t, s, name)
}

func newSecret(t *testing.T, s *Store, name string) []byte {
	t.Helper()
	code, err := NewPairing(t.Context(), PairingOptions{
		Store: s, Identity: mustIdentity(t), Port: 47615, Name: name, Addr: loopbackAddr, LocalOK: loopbackOnly,
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseCode(code)
	if err != nil {
		t.Fatal(err)
	}
	return c.secret
}

func TestCodeWorksOnce(t *testing.T) {
	s, secret := testStore(t, "laptop")
	fp := mustIdentity(t).Fingerprint()
	p, err := s.redeem(prove(secret, testBinding), testBinding, fp)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "laptop" || p.MayApprove || p.Fingerprint != fp || p.AddedAt.IsZero() {
		t.Fatalf("paired %+v", p)
	}
	if _, err := s.redeem(prove(secret, testBinding), testBinding, mustIdentity(t).Fingerprint()); !errors.Is(err, errBadCode) {
		t.Fatalf("second use gave %v", err)
	}
	if peers, _ := s.Peers(); len(peers) != 1 {
		t.Fatalf("%d computers are paired", len(peers))
	}
}

func TestCodeExpires(t *testing.T) {
	for name, shift := range map[string]time.Duration{
		"too late":       PairingTTL + time.Second,
		"clock set back": -time.Hour,
	} {
		t.Run(name, func(t *testing.T) {
			s, secret := testStore(t, "laptop")
			s.now = func() time.Time { return time.Now().Add(shift) }
			if _, err := s.redeem(prove(secret, testBinding), testBinding, mustIdentity(t).Fingerprint()); !errors.Is(err, errBadCode) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestFiveWrongTriesLockPairing(t *testing.T) {
	s, secret := testStore(t, "laptop")
	fp := mustIdentity(t).Fingerprint()
	for i := range maxFailures {
		// A second Store stands for a hub that was restarted in between.
		again := NewStore(s.home, writeFile)
		if _, err := again.redeem([]byte("nonsense"), testBinding, fp); !errors.Is(err, errBadCode) {
			t.Fatalf("try %d gave %v", i, err)
		}
	}
	if _, err := s.redeem(prove(secret, testBinding), testBinding, fp); !errors.Is(err, errBadCode) {
		t.Fatalf("the right code after %d wrong ones gave %v", maxFailures, err)
	}
	secret = newSecret(t, s, "laptop")
	if _, err := s.redeem(prove(secret, testBinding), testBinding, fp); err != nil {
		t.Fatalf("a new code did not unlock pairing: %v", err)
	}
}

func TestFourWrongTriesDoNot(t *testing.T) {
	s, secret := testStore(t, "laptop")
	for range maxFailures - 1 {
		_, _ = s.redeem(prove([]byte("another secret"), testBinding), testBinding, mustIdentity(t).Fingerprint())
	}
	if _, err := s.redeem(prove(secret, testBinding), testBinding, mustIdentity(t).Fingerprint()); err != nil {
		t.Fatal(err)
	}
}

func TestProofIsForOneConnection(t *testing.T) {
	s, secret := testStore(t, "laptop")
	if _, err := s.redeem(prove(secret, []byte("another connection")), testBinding, mustIdentity(t).Fingerprint()); !errors.Is(err, errBadCode) {
		t.Fatalf("got %v", err)
	}
}

func TestPairingFileIsNotEnoughToPair(t *testing.T) {
	s, secret := testStore(t, "laptop")
	data, err := os.ReadFile(homeFile(s, pairingFile))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, secret) || bytes.Contains(data, secretKey(secret)) {
		t.Fatal("the file holds the secret")
	}
	p, err := s.readPending()
	if err != nil {
		t.Fatal(err)
	}
	stolen := mac(p.SecretHash, testBinding) // everything the file allows
	if _, err := s.redeem(stolen, testBinding, mustIdentity(t).Fingerprint()); !errors.Is(err, errBadCode) {
		t.Fatalf("got %v", err)
	}
}

func TestNames(t *testing.T) {
	s, secret := testStore(t, "")
	fp := mustIdentity(t).Fingerprint()
	p, err := s.redeem(prove(secret, testBinding), testBinding, fp)
	if err != nil || p.Name != "computer-"+fp[:8] {
		t.Fatalf("without a name got %q, %v", p.Name, err)
	}

	// The same computer again replaces its entry, also under a new name.
	secret = newSecret(t, s, "Laptop")
	if _, err := s.redeem(prove(secret, testBinding), testBinding, fp); err != nil {
		t.Fatal(err)
	}
	if peers, _ := s.Peers(); len(peers) != 1 || peers[0].Name != "Laptop" {
		t.Fatalf("got %+v", peers)
	}

	try := func(name string) error {
		_, err := NewPairing(t.Context(), PairingOptions{
			Store: s, Identity: mustIdentity(t), Port: 1, Name: name, Addr: loopbackAddr, LocalOK: loopbackOnly,
		})
		return err
	}
	if err := try("laptop"); !errors.Is(err, errNameTaken) {
		t.Errorf("a taken name gave %v", err)
	}
	for _, bad := range []string{" ", "a b", "-x", "a\nb", "a/b", strings.Repeat("x", 33)} {
		if try(bad) == nil {
			t.Errorf("name %q was accepted", bad)
		}
	}
}

func TestTakenNameWhilePairing(t *testing.T) {
	s, secret := testStore(t, "laptop")
	other := Peer{Name: "laptop", Fingerprint: mustIdentity(t).Fingerprint()}
	if err := s.writePeers([]Peer{other}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.redeem(prove(secret, testBinding), testBinding, mustIdentity(t).Fingerprint()); !errors.Is(err, errNameTaken) {
		t.Fatalf("got %v", err)
	}
	if peers, _ := s.Peers(); len(peers) != 1 || peers[0] != other {
		t.Fatalf("the list changed: %+v", peers)
	}
}

func TestDamagedPeersFileIsRefused(t *testing.T) {
	fp, fp2 := mustIdentity(t).Fingerprint(), mustIdentity(t).Fingerprint()
	entry := func(name, fp string) string {
		return fmt.Sprintf(`{"name":%q,"fingerprint":%q,"may_approve":true}`, name, fp)
	}
	for name, list := range map[string]string{
		"looks like the hub": entry("", fp),
		"same name":          entry("a", fp) + "," + entry("A", fp2),
		"same certificate":   entry("a", fp) + "," + entry("b", fp),
		"short fingerprint":  entry("a", fp[:20]),
		"not json":           "{",
	} {
		t.Run(name, func(t *testing.T) {
			s := NewStore(t.TempDir(), writeFile)
			if err := os.WriteFile(homeFile(s, peersFile), []byte(`{"v":1,"peers":[`+list+`]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Peers(); err == nil {
				t.Fatal("the file was accepted")
			}
			if _, ok, _ := s.peer(fp); ok {
				t.Fatal("a computer was found in a damaged file")
			}
		})
	}
}

// Two processes that change the list at once must not undo each other.
func TestChangesFromTwoProcesses(t *testing.T) {
	home := t.TempDir()
	const n = 5
	var list []Peer
	for i := range 2 * n {
		list = append(list, Peer{Name: fmt.Sprintf("c%d", i), Fingerprint: mustIdentity(t).Fingerprint()})
	}
	if err := NewStore(home, writeFile).writePeers(list); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for part := range 2 {
		wg.Go(func() {
			s := NewStore(home, writeFile)
			for i := range n {
				if err := s.Unpair(fmt.Sprintf("c%d", part*n+i)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if peers, err := NewStore(home, writeFile).Peers(); err != nil || len(peers) != 0 {
		t.Fatalf("%d computers left, %v", len(peers), err)
	}
}

func TestUnknownName(t *testing.T) {
	s := NewStore(t.TempDir(), writeFile)
	if err := s.Unpair("laptop"); !errors.Is(err, ErrUnknownPeer) {
		t.Errorf("Unpair gave %v", err)
	}
	if err := s.SetMayApprove("laptop", true); !errors.Is(err, ErrUnknownPeer) {
		t.Errorf("SetMayApprove gave %v", err)
	}
}

func TestCodeText(t *testing.T) {
	fp := mustIdentity(t).Fingerprint()
	for _, addr := range []netip.Addr{netip.MustParseAddr("192.0.2.7"), netip.MustParseAddr("2001:db8::7")} {
		want := pairingCode{addr: netip.AddrPortFrom(addr, 47615), fingerprint: fp, secret: bytes.Repeat([]byte{7}, secretSize)}
		text := want.String()
		for _, typed := range []string{text, strings.ToLower(text), "  " + text[:20] + "-" + text[20:40] + "\r\n" + text[40:] + "\n"} {
			got, err := parseCode(typed)
			if err != nil {
				t.Fatal(err)
			}
			if got.addr != want.addr || got.fingerprint != want.fingerprint || !bytes.Equal(got.secret, want.secret) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		}
		for i := range text {
			swap := byte('A')
			if text[i] == swap {
				swap = 'B'
			}
			if _, err := parseCode(text[:i] + string(swap) + text[i+1:]); err == nil {
				// The last letter can hold bits that mean nothing.
				if i != len(text)-1 {
					t.Fatalf("a mistake at letter %d was not noticed", i)
				}
			}
			if _, err := parseCode(text[:i]); err == nil {
				t.Fatalf("a code cut off after %d letters was accepted", i)
			}
		}
	}
}

func TestNewPairingNeedsATailnetAddress(t *testing.T) {
	s := NewStore(t.TempDir(), writeFile)
	o := PairingOptions{Store: s, Identity: mustIdentity(t), Port: 47615, Addr: loopbackAddr}
	if _, err := NewPairing(t.Context(), o); !errors.Is(err, errNotTailnet) {
		t.Errorf("a loopback address gave %v", err)
	}
	o.Addr = func(context.Context) (netip.Addr, error) { return netip.Addr{}, ErrNoAddress }
	if _, err := NewPairing(t.Context(), o); !errors.Is(err, ErrNoAddress) {
		t.Errorf("no address gave %v", err)
	}
	if _, err := os.Stat(homeFile(s, pairingFile)); err == nil {
		t.Error("a code was stored anyway")
	}
}
