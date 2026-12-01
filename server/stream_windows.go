//go:build windows

package server

import (
	"os/exec"
	"syscall"
)

// hideConsole keeps ffmpeg, a console program, from opening a console window
// of its own on the desktop it is streaming.
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
