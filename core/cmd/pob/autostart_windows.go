//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strings"
)

// The entry is a value under HKCU\…\Run, which Windows runs at every login of
// this user. Written with reg.exe rather than the registry API, which would
// pull in golang.org/x/sys for two calls.
const (
	autostartRunKey   = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	autostartRunValue = "Pob"
)

func installAutostartEntry(exe, _ string) error {
	command := fmt.Sprintf(`"%s" autostart %s`, exe, autostartBootFlag)
	out, err := exec.Command("reg", "add", autostartRunKey,
		"/v", autostartRunValue, "/t", "REG_SZ", "/d", command, "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg add: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func removeAutostartEntry() error {
	// Nothing to delete is not a failure: reg query says whether it is there.
	if exec.Command("reg", "query", autostartRunKey, "/v", autostartRunValue).Run() != nil {
		return nil
	}
	out, err := exec.Command("reg", "delete", autostartRunKey, "/v", autostartRunValue, "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg delete: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
