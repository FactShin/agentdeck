package hookclient

import (
	"bytes"
	"os"
	"strconv"
)

func processes() func(pid int) (parent int, name string, ok bool) {
	return func(pid int) (int, string, bool) {
		// "PID (name) state parent ...". The name may hold spaces and brackets.
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return 0, "", false
		}
		from, to := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
		if from < 0 || to < from {
			return 0, "", false
		}
		rest := bytes.Fields(stat[to+1:])
		if len(rest) < 2 {
			return 0, "", false
		}
		parent, err := strconv.Atoi(string(rest[1]))
		return parent, string(stat[from+1 : to]), err == nil
	}
}
