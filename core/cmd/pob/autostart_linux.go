//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// autostartDesktop is $XDG_CONFIG_HOME/autostart/pob-autostart.desktop: the
// XDG autostart directory every desktop session (LXDE, GNOME, KDE, Xfce…)
// runs at login. Not pob.desktop, which is the name install.sh gives the
// applications-menu entry.
func autostartDesktop() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "autostart", "pob-autostart.desktop"), nil
}

func installAutostartEntry(exe, root string) error {
	path, err := autostartDesktop()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Pob
Comment=Start the Pob instances chosen with pob autostart
Exec=%s autostart %s
Terminal=false
NoDisplay=true
X-GNOME-Autostart-enabled=true
`, desktopQuote(exe), autostartBootFlag)
	return os.WriteFile(path, []byte(entry), 0o644)
}

func removeAutostartEntry() error {
	path, err := autostartDesktop()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// desktopQuote quotes an Exec= argument the way the Desktop Entry spec asks:
// in double quotes, with ", `, $ and \ escaped by a backslash. A path with
// nothing special in it goes as it is.
func desktopQuote(arg string) string {
	// % starts a field code (%f, %u…) anywhere in Exec, quoted or not.
	arg = strings.ReplaceAll(arg, "%", "%%")
	if !strings.ContainsAny(arg, " \t\"'\\$`<>|;&*?#()") {
		return arg
	}
	escaped := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", "$", `\\$`).Replace(arg)
	return `"` + escaped + `"`
}
