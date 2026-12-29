package desktop

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// The tests start this test program again as a child. With helperEnv set it
// writes a childReport to that file and ends.
const (
	helperEnv     = "AGENTDECK_TEST_REPORT"
	helperWaitEnv = "AGENTDECK_TEST_WAIT" // how long the child stays, for tests that look at it
)

type childReport struct {
	Args           []string
	Dir            string
	PID            int
	ConsoleVisible bool
}

func TestMain(m *testing.M) {
	if path := os.Getenv(helperEnv); path != "" {
		reportAndExit(path)
	}
	os.Exit(m.Run())
}

func reportAndExit(path string) {
	dir, _ := os.Getwd()
	b, err := json.Marshal(childReport{os.Args[1:], dir, os.Getpid(), consoleVisible()})
	if err == nil {
		err = os.WriteFile(path+".tmp", b, 0o600)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if wait, _ := time.ParseDuration(os.Getenv(helperWaitEnv)); wait > 0 {
		time.Sleep(wait)
	}
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func readReport(t *testing.T, path string) childReport {
	t.Helper()
	var r childReport
	waitFor(t, "the child's report", func() bool {
		b, err := os.ReadFile(path)
		return err == nil && json.Unmarshal(b, &r) == nil
	})
	return r
}

// waitFor is generous, because Windows checks a new program for viruses before
// its first start.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}
