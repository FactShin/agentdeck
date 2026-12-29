package tailnet

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The ranges Tailscale gives out addresses from, as in its net/tsaddr package.
var (
	tailnet4 = netip.MustParsePrefix("100.64.0.0/10")
	tailnet6 = netip.PrefixFrom(netip.AddrFrom16([16]byte{0xfd, 0x7a, 0x11, 0x5c, 0xa1, 0xe0}), 48)
	// Part of the first range, but used by ChromeOS and never by Tailscale.
	chromeOS = netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 115, 92, 0}), 23)
)

var (
	// ErrNoTailscale means the tailscale command is not on this computer.
	ErrNoTailscale = errors.New("Tailscale was not found: install it and sign in, then try again")
	// ErrNoAddress means Tailscale is there but not connected.
	ErrNoAddress = errors.New("Tailscale has no address yet: open it, sign in and connect")

	errNotTailnet  = errors.New("this is not a Tailscale address")
	errNotAssigned = errors.New("Tailscale is not connected on this computer: open it and connect")
)

const cliTimeout = 10 * time.Second

// IsTailnet reports whether a computer on a tailnet could have this address.
// Some mobile and home networks use the same IPv4 range, so this alone does
// not prove that a computer is on the tailnet.
func IsTailnet(a netip.Addr) bool {
	a = a.Unmap()
	return tailnet4.Contains(a) && !chromeOS.Contains(a) || tailnet6.Contains(a)
}

// LocalAddr asks the tailscale command for this computer's address. It prefers
// IPv4. Looking for an interface with a fitting address instead would be wrong
// on networks that use the same range.
func LocalAddr(ctx context.Context) (netip.Addr, error) {
	return askTailscale(ctx, cliPaths(runtime.GOOS), runCLI)
}

func askTailscale(ctx context.Context, paths []string, run func(ctx context.Context, path string) ([]byte, error)) (netip.Addr, error) {
	failed := ErrNoTailscale
	for _, path := range paths {
		out, err := run(ctx, path)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			continue
		}
		if err == nil {
			if a, ok := firstAddr(string(out)); ok {
				return a, nil
			}
		}
		failed = ErrNoAddress
	}
	return netip.Addr{}, failed
}

// firstAddr reads the output of "tailscale ip", one address per line.
func firstAddr(out string) (netip.Addr, bool) {
	var found netip.Addr
	for _, line := range strings.Fields(out) {
		a, err := netip.ParseAddr(line)
		if err != nil || !IsTailnet(a) {
			continue
		}
		if a.Is4() {
			return a, true
		}
		if !found.IsValid() {
			found = a
		}
	}
	return found, found.IsValid()
}

// cliPaths lists where the tailscale command can be. Fixed places come first,
// because a program started at sign-in often has a short PATH.
func cliPaths(system string) []string {
	const onPath = "tailscale"
	switch system {
	case "windows":
		if dir := os.Getenv("ProgramFiles"); dir != "" {
			return []string{filepath.Join(dir, "Tailscale", "tailscale.exe"), onPath}
		}
		return []string{onPath}
	case "darwin":
		return []string{
			"/usr/local/bin/tailscale",                             // installed by the standalone app
			"/opt/homebrew/bin/tailscale",                          // Homebrew
			"/Applications/Tailscale.app/Contents/MacOS/Tailscale", // App Store
			onPath,
		}
	default:
		return []string{
			"/usr/bin/tailscale", "/usr/local/bin/tailscale",
			"/run/current-system/sw/bin/tailscale", // NixOS
			"/snap/bin/tailscale", onPath,
		}
	}
}

func runCLI(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "ip")
	// On a Mac the app and the command are one program. This makes it act as
	// the command even without a terminal.
	cmd.Env = append(os.Environ(), "TAILSCALE_BE_CLI=1")
	cmd.WaitDelay = time.Second
	hideWindow(cmd)
	return cmd.Output()
}

// localAddr finds the address to listen on and refuses any other than this
// computer's own Tailscale address.
func localAddr(ctx context.Context, find func(context.Context) (netip.Addr, error), ok func(netip.Addr) error) (netip.Addr, error) {
	if find == nil {
		find = LocalAddr
	}
	a, err := find(ctx)
	if err != nil {
		return netip.Addr{}, err
	}
	a = a.Unmap()
	if ok == nil {
		ok = isLocalTailnet
	}
	if err := ok(a); err != nil {
		return netip.Addr{}, err
	}
	return a, nil
}

// isLocalTailnet fails unless a is a tailnet address that one of this
// computer's network interfaces has right now. The tailscale command also
// reports an address while Tailscale is disconnected.
func isLocalTailnet(a netip.Addr) error {
	if !IsTailnet(a) {
		return errNotTailnet
	}
	have, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	for _, h := range have {
		if n, ok := h.(*net.IPNet); ok {
			if b, ok := netip.AddrFromSlice(n.IP); ok && b.Unmap() == a {
				return nil
			}
		}
	}
	return errNotAssigned
}
