//go:build !windows

package install

import (
	"os"
	"testing"
)

func lockForSaving(t *testing.T, _ string) (*os.File, func()) {
	t.Helper()
	t.Skip("an open file can be replaced here")
	return nil, nil
}
