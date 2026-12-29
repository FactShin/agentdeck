package hookclient

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

// processes returns a function that looks up one process at a time. A list of
// all of them takes about 40 ms.
func processes() func(pid int) (parent int, name string, ok bool) {
	// Windows gives the id of a finished process to a new one. A real parent
	// is never younger than its child.
	born := int64(math.MaxInt64)
	return func(pid int) (int, string, bool) {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			return 0, "", false
		}
		defer windows.CloseHandle(h)

		var created, exited, kernel, user windows.Filetime
		if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil || created.Nanoseconds() > born {
			return 0, "", false
		}
		born = created.Nanoseconds()

		var basic windows.PROCESS_BASIC_INFORMATION
		if windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation,
			unsafe.Pointer(&basic), uint32(unsafe.Sizeof(basic)), nil) != nil {
			return 0, "", false
		}
		path := make([]uint16, windows.MAX_LONG_PATH)
		size := uint32(len(path))
		if windows.QueryFullProcessImageName(h, 0, &path[0], &size) != nil {
			return 0, "", false
		}
		return int(basic.InheritedFromUniqueProcessId), windows.UTF16ToString(path[:size]), true
	}
}
