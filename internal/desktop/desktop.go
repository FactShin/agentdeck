// Package desktop is the part of the companion that touches the computer's
// own desktop: the pop-up card, bringing a session's window to the front,
// opening a terminal and starting at login.
//
// The card and window focus exist only on Windows. On macOS and Linux those
// functions return an error that wraps ErrNotAvailable.
package desktop

import "errors"

// ErrNotAvailable says that this system has no version of a feature.
var ErrNotAvailable = errors.New("not available on this system")
