package pad

import (
	"time"

	"agentdeck/internal/engine"
)

// Event is something the pad did. It is one of Connected, Disconnected, Input,
// InputLost and Shown.
type Event interface{ padEvent() }

// Connected is reported once the pad has answered, so messages are known to
// travel both ways. Each one is followed by exactly one Disconnected.
type Connected struct {
	HasScreen bool
	Locked    bool // the pad hides its drive and its console
	Firmware  string
	// Simulated is true when no real pad is behind the port. Requests from
	// real sessions must never be held for it.
	Simulated bool
}

// Disconnected means the pad was unplugged, went quiet or restarted, or that
// Run is ending.
type Disconnected struct{}

// Input is a physical event. Its Age was right at the moment At, so whoever
// handles it later has to add the time since then.
//
// Age is the age the pad reported plus the time since the line was read. The
// time a line spent in USB buffers cannot be measured and is not included.
type Input struct {
	engine.Input
	At time.Time
}

// InputLost means that at least one physical event never arrived. A control that
// seems to be down may have been released.
type InputLost struct{}

// Shown means the pad's own screen shows the whole request with this tag. It is
// never reported for a request that was cut off to fit.
type Shown struct{ Tag string }

func (Connected) padEvent()    {}
func (Disconnected) padEvent() {}
func (Input) padEvent()        {}
func (InputLost) padEvent()    {}
func (Shown) padEvent()        {}
