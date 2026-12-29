package hookclient

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"runtime"

	"agentdeck/internal/local"
)

// companionDialer connects to the companion's private socket. Whoever can write
// to its folder could put a socket of their own there and answer "allow", so
// the folder has to belong to this user alone.
func companionDialer(env func(string) string) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		path, err := socketPath(env)
		if err != nil {
			return nil, err
		}
		if err := local.CheckPrivate(filepath.Dir(filepath.Dir(path))); err != nil {
			return nil, err
		}
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", path)
	}
}

func socketPath(env func(string) string) (string, error) {
	home := env("AGENTDECK_HOME")
	if home == "" {
		variable := "HOME"
		if runtime.GOOS == "windows" {
			variable = "USERPROFILE"
		}
		if home = env(variable); home != "" {
			home = filepath.Join(home, ".agentdeck")
		}
	}
	// A hook starts in the project folder. A relative path would let a project
	// put its own socket there and answer its own requests.
	if !filepath.IsAbs(home) {
		return "", errors.New("the agentdeck folder is not an absolute path")
	}
	return filepath.Join(home, "run", "hook.sock"), nil
}
