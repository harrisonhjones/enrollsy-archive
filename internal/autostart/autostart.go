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
