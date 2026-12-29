package main

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// physical is the number of the header pin for every GP number.
var physical = map[int]int{
	0: 1, 1: 2, 2: 4, 3: 5, 4: 6, 5: 7, 6: 9, 7: 10, 8: 11, 9: 12, 10: 14, 11: 15, 12: 16, 13: 17, 14: 19, 15: 20,
	16: 21, 17: 22, 18: 24, 19: 25, 20: 26, 21: 27, 22: 29, 26: 31, 27: 32, 28: 34,
}

// power is the name of every other header pin.
var power = map[int]string{
	3: "GND", 8: "GND", 13: "GND", 18: "GND", 23: "GND", 28: "GND", 33: "GND", 38: "GND",
	30: "RUN", 35: "VREF", 36: "3V3", 37: "EN", 39: "VSYS", 40: "VBUS",
}

// pinNames are the settings in config.py, and what the pictures call them.
var pinNames = map[string][]string{
	"AGENT_KEYS":       {"A1", "A2", "A3", "A4", "A5", "A6"},
	"COMMAND_KEYS":     {"C1", "C2", "C3", "C4", "C5", "C6"},
	"KNOB_A":           {"knob A"},
	"KNOB_B":           {"knob B"},
	"KNOB_CLICK":       {"knob click"},
	"STICK_CLICK":      {"stick click"},
	"STICK_X":          {"stick X"},
	"STICK_Y":          {"stick Y"},
	"LED_DATA":         {"LED data"},
	"SCREEN_CLOCK":     {"screen CLK"},
	"SCREEN_DATA":      {"screen DIN"},
	"SCREEN_SELECT":    {"screen CS"},
	"SCREEN_COMMAND":   {"screen DC"},
	"SCREEN_RESET":     {"screen RST"},
	"SCREEN_BACKLIGHT": {"screen BL"},
}

// gp is the pin map from firmware/config.py.
var gp map[string]int

func readPins(file string) (map[string]int, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	number := regexp.MustCompile(`board\.GP(\d+)`)
	for _, line := range strings.Split(string(b), "\n") {
		name, value, ok := strings.Cut(line, " = ")
		if !ok || pinNames[name] == nil {
			continue
		}
		value, _, _ = strings.Cut(value, "#")
		found := number.FindAllStringSubmatch(value, -1)
		if len(found) != len(pinNames[name]) {
			return nil, fmt.Errorf("%s: %s has %d pins, want %d", file, name, len(found), len(pinNames[name]))
		}
		for i, f := range found {
			n, _ := strconv.Atoi(f[1])
			if physical[n] == 0 {
				return nil, fmt.Errorf("%s: GP%d is not on the header", file, n)
			}
			out[pinNames[name][i]] = n
		}
	}
	for name, parts := range pinNames {
		for _, p := range parts {
			if _, ok := out[p]; !ok {
				return nil, fmt.Errorf("%s: %s is missing", file, name)
			}
		}
	}
	return out, nil
}

// pin returns what is printed at a pin, such as "GP2", and its number.
func pin(part string) (string, int) {
	n, ok := gp[part]
	if !ok {
		panic("no pin for " + part)
	}
	return fmt.Sprintf("GP%d", n), physical[n]
}

// pinText is a pin the way every label writes it.
func pinText(part string) string {
	name, n := pin(part)
	return fmt.Sprintf("%s · pin %d", name, n)
}
