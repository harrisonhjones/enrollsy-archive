//go:build windows

package main

import (
	"time"

	"golang.org/x/sys/windows"
)

// waitForExit waits up to d for process pid to end.
func waitForExit(pid int, d time.Duration) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return // already gone
	}
	defer windows.CloseHandle(h)
	_, _ = windows.WaitForSingleObject(h, uint32(d.Milliseconds()))
}
