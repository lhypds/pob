//go:build !windows

package oplock

import "syscall"

// processAlive reports whether a process with this id exists. Signal 0 is
// delivered to nobody and only asks the question; EPERM is a yes — the process
// is there and merely someone else's.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
