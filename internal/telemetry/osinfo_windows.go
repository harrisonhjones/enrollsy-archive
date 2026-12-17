//go:build windows

package telemetry

import (
	"fmt"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// deviceTimezone is Windows' name for the computer's time zone, e.g.
// "Eastern Standard Time" (Windows doesn't use IANA names).
func deviceTimezone() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\TimeZoneInformation`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	name, _, err := k.GetStringValue("TimeZoneKeyName")
	if err != nil {
		return ""
	}
	return name
}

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
