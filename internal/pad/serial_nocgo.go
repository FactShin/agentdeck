//go:build darwin && !cgo

package pad

import (
	"context"
	"errors"
)

var errNoSerial = errors.New("this copy of agentdeck was built without USB support for the Mac. Build it on a Mac with CGO_ENABLED=1 to use a pad there")

// SerialFinder always fails here: finding USB ports on a Mac needs cgo.
func SerialFinder() Finder {
	return func(context.Context) ([]Port, error) { return nil, errNoSerial }
}
