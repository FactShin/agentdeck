//go:build !darwin || cgo

package pad

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

// Never 1200: a CircuitPython board restarts into its bootloader when a port
// set to that speed is closed.
const baudRate = 115200

const drainWait = 200 * time.Millisecond

// SerialFinder looks for the pad among the USB serial ports.
func SerialFinder() Finder { return newSerialFinder(listBoards, openSerial).find }

func listBoards() ([]string, error) {
	ports, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil, fmt.Errorf("could not list the USB ports: %w", err)
	}
	var names []string
	for _, p := range ports {
		if p.IsUSB && strings.EqualFold(p.VID, usbVendor) && strings.EqualFold(p.PID, usbProduct) {
			names = append(names, p.Name)
		}
	}
	return names, nil
}

type serialPort struct {
	serial.Port
	name string
}

func openSerial(name string) (Port, error) {
	port, err := serial.Open(name, &serial.Mode{
		BaudRate: baudRate,
		DataBits: 8,
		// The pad sends nothing until it sees DTR.
		InitialStatusBits: &serial.ModemOutputBits{DTR: true, RTS: true},
	})
	if err != nil {
		return nil, openError(name, err)
	}
	return &serialPort{port, name}, nil
}

func openError(name string, err error) error {
	var portErr *serial.PortError
	if errors.As(err, &portErr) {
		switch portErr.Code() {
		case serial.PortBusy:
			return fmt.Errorf("%s is in use by another program. Close that program, for example a serial monitor or a second agentdeck", name)
		case serial.PermissionDenied:
			return fmt.Errorf("no permission to open %s. On Linux, add yourself to the group that owns it, usually dialout or uucp, and log in again", name)
		}
	}
	return fmt.Errorf("could not open %s: %w", name, err)
}

func (p *serialPort) Name() string { return p.name }

// Close gives the last message a moment to leave, then throws away the rest.
// Otherwise closing can hang while the pad is not reading.
func (p *serialPort) Close() error {
	drained := make(chan struct{})
	go func() {
		p.Port.Drain()
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(drainWait):
	}
	p.Port.ResetOutputBuffer()
	return p.Port.Close()
}
