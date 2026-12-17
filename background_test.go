package main

import (
	"testing"
	"time"
)

func TestRetryDelayBacksOff(t *testing.T) {
	every := 6 * time.Hour
	want := []time.Duration{30 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 6 * time.Hour, 6 * time.Hour}
	for streak, w := range want {
		if got := retryDelay(streak, every); got != w {
			t.Errorf("streak %d: got %v want %v", streak, got, w)
		}
	}
	if got := retryDelay(5, 2*time.Hour); got != 2*time.Hour {
		t.Errorf("capped at the interval: got %v", got)
	}
}
