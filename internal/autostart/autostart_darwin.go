//go:build darwin

package autostart

import (
	"fmt"
	"os"
	"path/filepath"
)

func plist() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", "io.github.enrollsy-archive.plist")
}

// Enabled reports whether the app starts at sign-in.
func Enabled() bool {
	_, err := os.Stat(plist())
	return err == nil
}

// Set turns starting at sign-in on or off.
func Set(on bool) error {
	if !on {
		if err := os.Remove(plist()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	p, err := exe()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(plist()), 0o755); err != nil {
		return err
	}
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>io.github.enrollsy-archive</string>
  <key>ProgramArguments</key><array><string>%s</string><string>%s</string></array>
  <key>RunAtLoad</key><true/>
</dict></plist>
`, p, Flag)
	return os.WriteFile(plist(), []byte(body), 0o644)
}
