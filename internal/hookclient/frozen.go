package hookclient

import (
	"context"
	"net"
	"time"
)

// While a request waits, the companion has to show every few seconds that it
// still works. A frozen one keeps its connections open, and would hold up the
// agent for the hook's whole time: up to ten minutes, during which some agents
// show no prompt of their own.
const (
	checkEvery  = 5 * time.Second
	checkTime   = 2 * time.Second
	missesToEnd = 2
)

// statusQuestion is what "agentdeck status" sends. The answer passes through
// the same loop as a decision, so it does not come if that loop is stuck.
const statusQuestion = `{"v":1,"op":"status"}` + "\n"

// watchForFreeze makes a read on conn fail once the companion no longer answers.
func watchForFreeze(conn net.Conn, dial func(context.Context) (net.Conn, error), every, limit time.Duration) (stop func()) {
	stopped := make(chan struct{})
	go func() {
		defer ignorePanic()
		for misses := 0; misses < missesToEnd; {
			select {
			case <-stopped:
				return
			case <-time.After(every):
			}
			if answers(dial, limit) {
				misses = 0
			} else {
				misses++
			}
		}
		_ = conn.SetReadDeadline(time.Now())
	}()
	return func() { close(stopped) }
}

func answers(dial func(context.Context) (net.Conn, error), limit time.Duration) bool {
	conn := connect(dial, limit)
	if conn == nil {
		return false
	}
	defer conn.Close()
	if conn.SetDeadline(time.Now().Add(limit)) != nil {
		return false
	}
	if _, err := conn.Write([]byte(statusQuestion)); err != nil {
		return false
	}
	_, err := conn.Read(make([]byte, 1))
	return err == nil
}
