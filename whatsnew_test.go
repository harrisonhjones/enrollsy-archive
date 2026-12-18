package main

import (
	"testing"
	"time"

	"enrollsy-archive/internal/config"
)

func TestRecordRunVersion(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)

	// First run with no version known: recorded, nothing to show.
	c := &config.Config{}
	if !recordRunVersion(c, "0.4.2", now) {
		t.Fatal("first run should record the version")
	}
	if c.LastRunVersion != "0.4.2" || c.UpdatedFrom != "" {
		t.Fatalf("first run: %+v", c)
	}
	if w := whatsNewState(c, "0.4.2", now); w.Show {
		t.Error("first run must not offer What's new")
	}

	// Same version again: no change.
	if recordRunVersion(c, "0.4.2", now) {
		t.Error("same version should not change the config")
	}

	// An update: remembers where it came from.
	if !recordRunVersion(c, "v0.5.0", now) {
		t.Fatal("update should change the config")
	}
	if c.LastRunVersion != "0.5.0" || c.UpdatedFrom != "0.4.2" || c.UpdatedAt != now.Format(time.RFC3339) {
		t.Fatalf("after update: %+v", c)
	}
	w := whatsNewState(c, "0.5.0", now.Add(time.Hour))
	if !w.Show || w.From != "0.4.2" || w.Version != "0.5.0" {
		t.Errorf("after update: %+v", w)
	}

	// Gone after 7 days.
	if w := whatsNewState(c, "0.5.0", now.Add(whatsNewFor+time.Minute)); w.Show {
		t.Error("should stop after 7 days")
	}
	// Not shown for another version than the one recorded.
	if w := whatsNewState(c, "0.5.1", now); w.Show {
		t.Error("should only show for the recorded version")
	}

	// Going back to an older version clears it.
	if !recordRunVersion(c, "0.4.2", now) || c.UpdatedFrom != "" || c.UpdatedAt != "" {
		t.Errorf("downgrade: %+v", c)
	}
}

func TestRecordRunVersionDevBuild(t *testing.T) {
	now := time.Now()
	c := &config.Config{LastRunVersion: "0.4.2"}
	if recordRunVersion(c, "dev", now) {
		t.Error("dev builds must not record a version")
	}
	if c.LastRunVersion != "0.4.2" {
		t.Errorf("dev build changed LastRunVersion to %q", c.LastRunVersion)
	}
	c = &config.Config{LastRunVersion: "0.5.0", UpdatedFrom: "0.4.2", UpdatedAt: now.Format(time.RFC3339)}
	if w := whatsNewState(c, "dev", now); w.Show {
		t.Error("dev builds must never show What's new")
	}
}
