package hookclient

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"io"
	"time"
)

const (
	maxInput     = 16 << 20
	inputTimeout = 2 * time.Second
)

// readInput reads all of stdin, without a byte order mark. It gives up on input that is too large or takes
// too long.
func readInput(stdin io.Reader) ([]byte, bool) {
	done := make(chan []byte, 1)
	go func() {
		defer close(done)
		defer ignorePanic()
		input, err := io.ReadAll(io.LimitReader(stdin, maxInput+1))
		if err == nil && len(input) <= maxInput {
			done <- bytes.TrimPrefix(input, []byte("\ufeff"))
		}
	}()
	timeout := time.NewTimer(inputTimeout)
	defer timeout.Stop()
	select {
	case input, ok := <-done:
		return input, ok
	case <-timeout.C:
		return nil, false
	}
}

// fields is a JSON object whose values are read one by one, so that a field of
// an unexpected type spoils only itself. Names match exactly and only at the
// top level: Codex puts another session_id inside the tool_input of write_stdin.
type fields map[string]json.RawMessage

func parseFields(raw []byte) (fields, bool) {
	var f fields
	if json.Unmarshal(raw, &f) != nil || f == nil {
		return nil, false
	}
	return f, true
}

// readsOneWay reports whether every program finds the same content in raw. That
// is not certain if an object has a key twice or a text is not valid Unicode: Go
// keeps the last value and replaces the broken characters, others may not.
func readsOneWay(raw []byte) bool {
	return jsontext.Value(raw).IsValid()
}

// text returns a string field, or "" if it is missing or not a string.
func (f fields) text(name string) string {
	s, _ := f.lookupText(name)
	return s
}

func (f fields) lookupText(name string) (string, bool) {
	var s *string
	if json.Unmarshal(f[name], &s) != nil || s == nil {
		return "", false
	}
	return *s, true
}

func (f fields) isNumber(name string) bool {
	var n *float64
	return json.Unmarshal(f[name], &n) == nil && n != nil
}
