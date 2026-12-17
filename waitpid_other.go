//go:build !windows

package main

import (
	"syscall"
	"time"
)

// waitForExit waits up to d for process pid to end.
func waitForExit(pid int, d time.Duration) {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
