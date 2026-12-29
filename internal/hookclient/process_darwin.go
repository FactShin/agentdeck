package hookclient

import "golang.org/x/sys/unix"

func processes() func(pid int) (parent int, name string, ok bool) {
	return func(pid int) (int, string, bool) {
		p, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
		if err != nil {
			return 0, "", false
		}
		return int(p.Eproc.Ppid), unix.ByteSliceToString(p.Proc.P_comm[:]), true
	}
}
