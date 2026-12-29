package tailnet

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const fakeCLI = "AGENTDECK_TEST_TAILSCALE" // makes this test program act as the tailscale command

func TestMain(m *testing.M) {
	if out, ok := os.LookupEnv(fakeCLI); ok {
		if !slices.Equal(os.Args[1:], []string{"ip"}) {
			os.Exit(1)
		}
		fmt.Println(out)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func v4(a, b, c, d byte) netip.Addr { return netip.AddrFrom4([4]byte{a, b, c, d}) }

// v6 is a tailnet address that ends in last.
func v6(last byte) netip.Addr {
	b := tailnet6.Addr().As16()
	b[15] = last
	return netip.AddrFrom16(b)
}

func TestIsTailnet(t *testing.T) {
	outside6 := tailnet6.Addr().As16()
	outside6[5]++
	for a, want := range map[netip.Addr]bool{
		v4(100, 64, 0, 0):                          true,
		v4(100, 127, 255, 255):                     true,
		v4(100, 63, 255, 255):                      false,
		v4(100, 128, 0, 0):                         false,
		v4(100, 115, 91, 255):                      true,
		v4(100, 115, 92, 0):                        false, // ChromeOS
		v4(100, 115, 93, 255):                      false,
		v4(100, 115, 94, 0):                        true,
		v4(127, 0, 0, 1):                           false,
		v4(192, 168, 0, 1):                         false,
		v4(0, 0, 0, 0):                             false,
		v6(7):                                      true,
		netip.AddrFrom16(outside6):                 false,
		netip.IPv6Loopback():                       false,
		netip.AddrFrom16(v4(100, 64, 0, 9).As16()): true, // the same address in IPv6 form
		netip.AddrFrom16(v4(192, 0, 2, 1).As16()):  false,
		{}: false,
	} {
		if got := IsTailnet(a); got != want {
			t.Errorf("IsTailnet(%v) = %v", a, got)
		}
	}
}

func TestAskTailscale(t *testing.T) {
	four, six := v4(100, 64, 0, 9), v6(9)
	outputs := map[string]string{
		"both": six.String() + "\r\n" + four.String() + "\r\n", "only6": six.String() + "\n",
		"wrong": "192.0.2.1\n", "text": "Tailscale is starting\n", "empty": "",
	}
	run := func(_ context.Context, path string) ([]byte, error) {
		switch path {
		case "missing":
			return nil, fmt.Errorf("start: %w", fs.ErrNotExist)
		case "notonpath":
			return nil, exec.ErrNotFound
		case "stopped":
			return nil, errors.New("exit status 1")
		}
		return []byte(outputs[path]), nil
	}
	for _, c := range []struct {
		paths string
		want  netip.Addr
		err   error
	}{
		{paths: "missing both", want: four},
		{paths: "stopped both", want: four}, // two installs, only one in use
		{paths: "only6", want: six},
		{paths: "missing notonpath", err: ErrNoTailscale},
		{paths: "stopped missing", err: ErrNoAddress},
		{paths: "wrong", err: ErrNoAddress},
		{paths: "text", err: ErrNoAddress},
		{paths: "empty", err: ErrNoAddress},
	} {
		got, err := askTailscale(t.Context(), strings.Fields(c.paths), run)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: got %v, %v", c.paths, got, err)
		}
	}
}

func TestRunCLI(t *testing.T) {
	me, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want := v4(100, 64, 0, 9)
	t.Setenv(fakeCLI, want.String())
	// Windows checks a new program for viruses before its first start, which can
	// take longer than runCLI waits.
	if err := exec.Command(me, "ip").Run(); err != nil {
		t.Fatal(err)
	}
	if got, err := askTailscale(t.Context(), []string{me + "-missing", me}, runCLI); err != nil || got != want {
		t.Errorf("got %v, %v", got, err)
	}
	if _, err := askTailscale(t.Context(), []string{me + "-missing", "agentdeck-no-such-command"}, runCLI); !errors.Is(err, ErrNoTailscale) {
		t.Errorf("no Tailscale gave %v", err)
	}
}

func TestCLIPaths(t *testing.T) {
	t.Setenv("ProgramFiles", `C:\Program Files`)
	for system, want := range map[string]string{
		"darwin": "/Applications/Tailscale.app/Contents/MacOS/Tailscale",
		"linux":  "/usr/bin/tailscale",
	} {
		if got := cliPaths(system); !slices.Contains(got, want) || !slices.Contains(got, "tailscale") {
			t.Errorf("%s: got %q", system, got)
		}
	}
	if got := cliPaths("windows"); len(got) != 2 || !strings.HasPrefix(got[0], `C:\Program Files`) {
		t.Errorf("windows: got %q", got)
	}
	t.Setenv("ProgramFiles", "")
	if got := cliPaths("windows"); !slices.Equal(got, []string{"tailscale"}) {
		t.Errorf("windows without ProgramFiles: got %q", got)
	}
}

// Only addresses that pass the range check reach the list of interfaces, and a
// made-up one is not on it.
func TestLocalCheck(t *testing.T) {
	for _, a := range []netip.Addr{v4(127, 0, 0, 1), v4(0, 0, 0, 0), netip.IPv6Unspecified(), v4(192, 0, 2, 1)} {
		if err := isLocalTailnet(a); !errors.Is(err, errNotTailnet) {
			t.Errorf("%v gave %v", a, err)
		}
	}
	if err := isLocalTailnet(v6(0xff)); !errors.Is(err, errNotAssigned) {
		t.Errorf("an address of another computer gave %v", err)
	}
}
