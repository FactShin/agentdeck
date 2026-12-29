//go:build unix

package local

import (
	"errors"

	"golang.org/x/sys/unix"
)

// notListening reports whether a failed dial means that nobody has the socket
// open: it is missing, or was left by a crash.
func notListening(err error) bool {
	return errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ECONNREFUSED)
}
