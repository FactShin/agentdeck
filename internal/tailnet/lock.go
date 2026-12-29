package tailnet

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const lockWait = 2 * time.Second

// withLock runs fn while no other agentdeck process, and nothing else in this
// one, reads or writes the files of this package. The system releases the lock
// if the process ends early.
func withLock(home string, fn func() error) error {
	f, err := os.OpenFile(filepath.Join(home, "tailnet.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("opening the lock file: %w", err)
	}
	defer f.Close()
	for end := time.Now().Add(lockWait); ; {
		ok, err := tryLock(f)
		if err != nil {
			return fmt.Errorf("locking the agentdeck folder: %w", err)
		}
		if ok {
			break
		}
		if time.Now().After(end) {
			return errors.New("another agentdeck command is using the pairing files, try again")
		}
		time.Sleep(5 * time.Millisecond)
	}
	defer unlock(f)
	return fn()
}
