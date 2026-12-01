//go:build !darwin && !linux && !windows

package main

import "os"

// rawMode is implemented where the standard library alone can put a terminal
// into it — term_unix.go and term_windows.go. Everywhere else the chooser falls
// back to typing a number, which needs nothing from the terminal at all.
func rawMode(*os.File) (func(), bool) { return nil, false }
