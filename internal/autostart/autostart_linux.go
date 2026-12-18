//go:build linux

package autostart

import (
	"fmt"
	"os"
	"path/filepath"
)

func desktopFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "autostart", "enrollsy-archive.desktop")
}

// enabled reports whether the app starts at sign-in.
func enabled() bool {
	_, err := os.Stat(desktopFile())
	return err == nil
}

// set turns starting at sign-in on or off.
func set(on bool) error {
	if !on {
		if err := os.Remove(desktopFile()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	p, err := exe()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(desktopFile()), 0o755); err != nil {
		return err
	}
	body := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=Enrollsy Archive\nExec=\"%s\" %s\nX-GNOME-Autostart-enabled=true\n", p, Flag)
	return os.WriteFile(desktopFile(), []byte(body), 0o644)
}
