//go:build windows

package oplock

import "syscall"

// processQueryLimitedInformation is the least a handle can be opened with and
// still be asked for an exit code.
const processQueryLimitedInformation = 0x1000

// stillActive is what GetExitCodeProcess answers for a process that has not
// exited.
const stillActive = 259

// processAlive reports whether a process with this id is still running. A
// handle can outlive its process, so being able to open one is not the answer:
// the exit code is.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		// Access denied is a process that exists and belongs to someone else.
		return err == syscall.ERROR_ACCESS_DENIED
	}
	defer syscall.CloseHandle(handle)
	var code uint32
	if err := syscall.GetExitCodeProcess(handle, &code); err != nil {
		return true
	}
	return code == stillActive
}
