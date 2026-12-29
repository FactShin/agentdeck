package local

import (
	"errors"

	"golang.org/x/sys/windows"
)

// notListening reports whether a failed dial means that nobody has the socket
// open. Windows says "refused" for a socket left by a crash, and "network is
// down" when there is no socket file.
func notListening(err error) bool {
	return errors.Is(err, windows.WSAECONNREFUSED) || errors.Is(err, windows.WSAENETDOWN)
}
