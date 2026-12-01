//go:build windows

// Raw console mode, for the arrow-key chooser in `pob launch` — the Windows
// half of term_unix.go, done with the standard library alone for the same
// reason: the core module carries no dependencies.
package main

import (
	"os"
	"syscall"
)

// Console mode flags (wincon.h).
const (
	enableProcessedInput            = 0x0001
	enableLineInput                 = 0x0002
	enableEchoInput                 = 0x0004
	enableVirtualTerminalInput      = 0x0200
	enableVirtualTerminalProcessing = 0x0004 // on the output handle
)

var procSetConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

func setConsoleMode(h syscall.Handle, mode uint32) bool {
	r, _, _ := procSetConsoleMode.Call(uintptr(h), uintptr(mode))
	return r != 0
}

// rawMode hands back keys as they are pressed — nothing echoed, no waiting for
// a line, Ctrl-C as a byte — and has the console send the arrow keys as the
// same ESC [ A / ESC [ B the chooser reads on macOS and Linux. Stdout is put
// into VT processing too, so the cursor-up and bold escapes the list redraws
// with are drawn rather than printed.
//
// ok is false when stdin is not a console (a pipe, a script) or the console is
// too old for VT input — conhost before Windows 10 — which is the caller's cue
// to ask for a number instead.
func rawMode(f *os.File) (restore func(), ok bool) {
	in := syscall.Handle(f.Fd())
	var inMode uint32
	if syscall.GetConsoleMode(in, &inMode) != nil {
		return nil, false
	}
	out := syscall.Handle(os.Stdout.Fd())
	var outMode uint32
	if syscall.GetConsoleMode(out, &outMode) != nil {
		return nil, false
	}

	raw := inMode&^(enableEchoInput|enableProcessedInput|enableLineInput) | enableVirtualTerminalInput
	if !setConsoleMode(in, raw) {
		return nil, false
	}
	if !setConsoleMode(out, outMode|enableVirtualTerminalProcessing) {
		setConsoleMode(in, inMode)
		return nil, false
	}
	return func() {
		setConsoleMode(in, inMode)
		setConsoleMode(out, outMode)
	}, true
}
