// Package hookclient turns one Claude Code or Codex hook call into one message
// for the companion. For a permission request it also waits for the answer and
// prints it the way that tool expects.
//
// Both tools read meaning into a failing hook: Codex takes exit code 2 with
// text on stderr as a refusal, and Claude Code takes exit code 2 on most
// events as "block this". So nothing here ever reports a failure. Whatever goes
// wrong, the result is an empty stdout, which leaves the tool's own prompt in
// charge.
package hookclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"net"
	"time"

	"agentdeck/internal/wire"
)

const (
	// Without a companion the connection fails at once, so these limits only
	// matter on a computer that is very busy. There, checking the folder and
	// connecting was seen to take over 150 ms instead of the usual 5. A lost
	// event means a wrong light, and a lost request means the pad is left out.
	dialTimeout    = 500 * time.Millisecond
	askDialTimeout = time.Second

	writeTimeout = 100 * time.Millisecond

	// defaultWait applies when a hook was set up by hand without -wait.
	defaultWait = 30 * time.Second
	maxWait     = 24 * time.Hour

	// screenOnlyWait is for requests the pad cannot answer. The companion
	// replies to those at once, so this only matters if it hangs.
	screenOnlyWait = time.Second
)

// Codex rejects a decision that has any field it does not know, so these hold
// nothing beyond what both tools document.
const (
	allowOutput = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	denyOutput  = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"The user declined this on the agentdeck pad."}}}`
)

// Main runs the hook program. The arguments are an optional "-wait SECONDS",
// which must not be longer than the timeout the tool was given for this hook,
// and then "claude" or "codex".
func Main(args []string, stdin io.Reader, stdout io.Writer, env func(string) string) {
	defer ignorePanic()
	flags := flag.NewFlagSet("agentdeck-hook", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	seconds := flags.Int("wait", int(defaultWait/time.Second), "")
	if flags.Parse(args) != nil || flags.NArg() != 1 {
		return
	}
	if *seconds < 0 || *seconds > int(maxWait/time.Second) {
		return
	}
	Run(flags.Arg(0), time.Duration(*seconds)*time.Second, stdin, stdout, companionDialer(env), time.Now, env)
}

// Run handles one hook call. Tool is "claude" or "codex", and wait is how long
// the tool lets this hook run. It reports nothing back on purpose: see the
// package comment.
func Run(
	tool string,
	wait time.Duration,
	stdin io.Reader,
	stdout io.Writer,
	dial func(context.Context) (net.Conn, error),
	now func() time.Time,
	env func(string) string,
) {
	defer ignorePanic()
	deadline := time.Now().Add(wait - margin(wait))

	input, ok := readInput(stdin)
	if !ok {
		return
	}
	event, ok := newEvent(wire.Tool(tool), input, now(), env)
	if !ok {
		return
	}
	switch deliver(event, deadline, dial) {
	case wire.Allow:
		_, _ = io.WriteString(stdout, allowOutput)
	case wire.Deny:
		_, _ = io.WriteString(stdout, denyOutput)
	}
}

// margin is the part of the tool's time limit left unused, so that this process
// has ended before the tool would stop it. The tool's clock started earlier:
// Codex on Windows starts PowerShell first.
func margin(wait time.Duration) time.Duration {
	return min(5*time.Second, wait/4)
}

// deliver sends the event and, for a permission request, waits for the answer.
func deliver(event wire.Event, deadline time.Time, dial func(context.Context) (net.Conn, error)) wire.Decision {
	request := event.Request
	limit := dialTimeout
	if request != nil {
		limit = askDialTimeout
	}
	conn := connect(dial, limit)
	if conn == nil {
		return wire.NoDecision
	}
	defer conn.Close()

	if request != nil {
		if !request.Answerable {
			deadline = earlier(deadline, time.Now().Add(screenOnlyWait))
		}
		request.WaitMS = max(0, time.Until(deadline).Milliseconds())
	}
	if !send(conn, event) || request == nil {
		return wire.NoDecision
	}
	stop := watchForFreeze(conn, dial, checkEvery, checkTime)
	defer stop()
	decision := receive(conn, request.ID, deadline)
	if !request.Answerable {
		return wire.NoDecision
	}
	return decision
}

// connect gives up after limit even if dial ignores its context.
func connect(dial func(context.Context) (net.Conn, error), limit time.Duration) net.Conn {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	dialed := make(chan net.Conn)
	go func() {
		defer ignorePanic()
		conn := dialSafely(ctx, dial)
		select {
		case dialed <- conn:
		case <-ctx.Done():
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	select {
	case conn := <-dialed:
		return conn
	case <-ctx.Done():
		return nil
	}
}

// dialSafely returns nil if dial fails in any way.
func dialSafely(ctx context.Context, dial func(context.Context) (net.Conn, error)) (conn net.Conn) {
	defer func() {
		if recover() != nil {
			conn = nil
		}
	}()
	conn, err := dial(ctx)
	if err != nil {
		return nil
	}
	return conn
}

func send(conn net.Conn, event wire.Event) bool {
	line, err := wire.Encode(event)
	if err != nil {
		return false
	}
	if conn.SetWriteDeadline(time.Now().Add(writeTimeout)) != nil {
		return false
	}
	_, err = conn.Write(line)
	return err == nil
}

// receive reads the one reply line. Anything but a complete, exact reply to
// this request is no decision.
func receive(conn net.Conn, requestID string, deadline time.Time) wire.Decision {
	if conn.SetReadDeadline(deadline) != nil {
		return wire.NoDecision
	}
	line, err := bufio.NewReader(io.LimitReader(conn, wire.MaxLine)).ReadBytes('\n')
	if err != nil {
		return wire.NoDecision
	}
	var reply wire.Reply
	if json.Unmarshal(line, &reply) != nil {
		return wire.NoDecision
	}
	// Go also accepts unknown keys, repeated keys and keys in capitals. The
	// companion writes none of them, so the line must be just what it would write.
	exact, err := wire.Encode(reply)
	if err != nil || !bytes.Equal(line, exact) {
		return wire.NoDecision
	}
	return reply.AnswerFor(requestID)
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// ignorePanic must be deferred directly in every goroutine. A panic that gets
// out ends the program with exit code 2 and a trace on stderr.
func ignorePanic() { _ = recover() }
