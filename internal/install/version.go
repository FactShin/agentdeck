package install

import (
	"regexp"
	"strconv"
)

var (
	execFormVersion  = []int{2, 1, 139} // hooks with "args"
	interruptVersion = []int{2, 1, 335}

	versionPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)
)

// parseVersion reads the first version number in text such as
// "2.1.335 (Claude Code)".
func parseVersion(text string) ([]int, bool) {
	match := versionPattern.FindString(text)
	if match == "" {
		return nil, false
	}
	var version []int
	for _, part := range regexp.MustCompile(`\d+`).FindAllString(match, -1) {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		version = append(version, n)
	}
	return version, true
}
