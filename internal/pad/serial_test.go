package pad

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type memoryPort struct {
	emptyPort
	name string
}

func (p memoryPort) Name() string              { return p.name }
func (memoryPort) Write(b []byte) (int, error) { return len(b), nil }

func TestSerialFinderLeavesQuietPortsAlone(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		names := []string{"COM5", "COM7"}
		var opened []string
		f := newSerialFinder(
			func() ([]string, error) { return names, nil },
			func(name string) (Port, error) { opened = append(opened, name); return memoryPort{name: name}, nil },
		)
		scan := func() []string {
			opened = nil
			ports, err := f.find(t.Context())
			if len(ports) > 0 && err != nil {
				t.Fatal(err)
			}
			for _, p := range ports {
				if p.Name() == "COM7" {
					p.Write([]byte("x")) // this one said hello
				}
				p.Close()
			}
			time.Sleep(time.Second)
			return opened
		}
		for range quietTries {
			if got := scan(); !slices.Equal(got, names) {
				t.Fatalf("opened %v, want %v", got, names)
			}
		}
		if got := scan(); !slices.Equal(got, []string{"COM7"}) {
			t.Errorf("opened %v, want only the one that answers", got)
		}
		time.Sleep(quietRest)
		if got := scan(); !slices.Equal(got, names) {
			t.Errorf("opened %v after a rest, want %v", got, names)
		}

		all := names
		names = nil
		scan()
		names = all
		if got := scan(); !slices.Equal(got, names) {
			t.Errorf("opened %v after plugging in again, want %v", got, names)
		}

		names = []string{"COM5"}
		for range quietTries {
			scan()
		}
		if _, err := f.find(t.Context()); !errors.Is(err, errNoHello) {
			t.Errorf("error while every port rests = %v, want %v", err, errNoHello)
		}
	})
}

func TestSerialFinderReportsWhyAPortDidNotOpen(t *testing.T) {
	busy := errors.New("COM5 is in use by another program")
	f := newSerialFinder(
		func() ([]string, error) { return []string{"COM5", "COM7"}, nil },
		func(name string) (Port, error) {
			if name == "COM5" {
				return nil, busy
			}
			return memoryPort{name: name}, nil
		},
	)
	ports, err := f.find(context.Background())
	if len(ports) != 1 || ports[0].Name() != "COM7" || !errors.Is(err, busy) {
		t.Errorf("find = %v, %v", ports, err)
	}
	f.list = func() ([]string, error) { return nil, nil }
	if ports, err := f.find(context.Background()); ports != nil || err != nil {
		t.Errorf("find without boards = %v, %v", ports, err)
	}
}
