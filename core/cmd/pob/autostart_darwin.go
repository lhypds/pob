//go:build darwin

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const autostartLabel = "com.pob.autostart"

// autostartPlist is ~/Library/LaunchAgents/com.pob.autostart.plist: launchd
// runs every agent there with RunAtLoad when the user logs in. It is not
// loaded now — that would start the instances on the spot — only left where
// the next login finds it.
func autostartPlist() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", autostartLabel+".plist"), nil
}

func installAutostartEntry(exe, root string) error {
	path, err := autostartPlist()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	logPath := filepath.Join(root, "autostart.log")
	// AbandonProcessGroup: pob exits once the apps are up, and launchd would
	// otherwise take everything in its process group down with it.
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>autostart</string>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>AbandonProcessGroup</key>
	<true/>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, autostartLabel, xmlEscape(exe), autostartBootFlag, xmlEscape(logPath), xmlEscape(logPath))
	return os.WriteFile(path, []byte(plist), 0o644)
}

func removeAutostartEntry() error {
	path, err := autostartPlist()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
