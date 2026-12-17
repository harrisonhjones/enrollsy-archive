//go:build windows

package telemetry

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func osVersion() string {
	v := windows.RtlGetVersion()
	name := fmt.Sprintf("%d", v.MajorVersion)
	if v.MajorVersion == 10 && v.BuildNumber >= 22000 {
		name = "11" // Windows 11 still reports 10.0
	}
	return fmt.Sprintf("Windows %s (build %d)", name, v.BuildNumber)
}

func language() string {
	if l, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME); err == nil && len(l) > 0 {
		return l[0]
	}
	return ""
}
