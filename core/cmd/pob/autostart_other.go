//go:build !darwin && !linux && !windows

package main

import "errors"

var errAutostartUnsupported = errors.New("autostart is supported on macOS, Linux and Windows only")

func installAutostartEntry(string, string) error { return errAutostartUnsupported }

func removeAutostartEntry() error { return nil }
