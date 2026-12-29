package local

import (
	"errors"
	"fmt"
	"os"
)

// ErrAlreadyRunning means that another companion uses the same folder.
var ErrAlreadyRunning = errors.New("agentdeck is already running")

var errLocked = errors.New("locked by another process")

// takeLock holds the file until it is closed or the process ends. The file
// itself stays, because removing it could let two companions in.
func takeLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the lock file: %w", err)
	}
	if err := lockFile(f); err != nil {
		f.Close()
		if errors.Is(err, errLocked) {
			return nil, ErrAlreadyRunning
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return f, nil
}
