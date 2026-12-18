// Package autostart starts the app when the user signs in to their computer:
// a Run registry value on Windows, a LaunchAgent on macOS, and an XDG
// autostart entry on Linux. The app is started with --background so it goes
// straight to the tray.
package autostart

import (
	"os"
	"path/filepath"
)

const name = "EnrollsyArchive"

// Flag is the argument the app gets when started at sign-in.
const Flag = "--background"

func exe() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

// Disabled turns autostart off for this run: Enabled reports false and Set
// does nothing. Demo mode sets it so it never registers itself.
var Disabled bool

// Enabled reports whether the app starts at sign-in.
func Enabled() bool { return !Disabled && enabled() }

// Set turns starting at sign-in on or off.
func Set(on bool) error {
	if Disabled {
		return nil
	}
	return set(on)
}
