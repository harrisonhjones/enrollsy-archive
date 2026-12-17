package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/updater"
)

// whatsNewFor is how long the footer offers "What's new" after an update.
const whatsNewFor = 7 * 24 * time.Hour

// errNoChange tells updateConfig there is nothing to save.
var errNoChange = errors.New("no change")

// recordRunVersion notes that current is running. When it is newer than the
// release that ran before, it remembers where the user came from, for the
// "What's new" link. The first run (no earlier version known) and dev builds
// record nothing to show. It reports whether c changed.
func recordRunVersion(c *config.Config, current string, now time.Time) bool {
	if !updater.IsRelease(current) {
		return false
	}
	cur := strings.TrimPrefix(current, "v")
	last := c.LastRunVersion
	if last == cur {
		return false
	}
	c.LastRunVersion = cur
	if last != "" && updater.Newer(cur, last) {
		c.UpdatedFrom, c.UpdatedAt = last, now.UTC().Format(time.RFC3339)
	} else {
		c.UpdatedFrom, c.UpdatedAt = "", "" // first run, or went back to an older version
	}
	return true
}

// WhatsNew says whether the footer offers the notes of a recent update.
type WhatsNew struct {
	Show    bool   `json:"show"`
	From    string `json:"from,omitempty"`    // the version updated from
	Version string `json:"version,omitempty"` // the version running now
}

// whatsNewState is what the footer should show for c while current runs.
func whatsNewState(c *config.Config, current string, now time.Time) WhatsNew {
	cur := strings.TrimPrefix(current, "v")
	if !updater.IsRelease(current) || c.UpdatedFrom == "" || c.LastRunVersion != cur {
		return WhatsNew{}
	}
	at, err := time.Parse(time.RFC3339, c.UpdatedAt)
	if err != nil || now.Sub(at) > whatsNewFor {
		return WhatsNew{}
	}
	return WhatsNew{Show: true, From: c.UpdatedFrom, Version: cur}
}

// noteRunVersion records the running version in the settings, if set up.
func noteRunVersion() {
	_ = updateConfig(func(c *config.Config) error {
		if !recordRunVersion(c, version, time.Now()) {
			return errNoChange
		}
		return nil
	})
}

// GetWhatsNew says whether to offer the notes of the update just installed.
func (s *ArchiveService) GetWhatsNew() WhatsNew {
	cfg, _, err := loadConfig()
	if err != nil {
		return WhatsNew{}
	}
	return whatsNewState(cfg, version, time.Now())
}

// DismissWhatsNew stops offering the notes of the last update.
func (s *ArchiveService) DismissWhatsNew() error {
	err := updateConfig(func(c *config.Config) error {
		if c.UpdatedFrom == "" && c.UpdatedAt == "" {
			return errNoChange
		}
		c.UpdatedFrom, c.UpdatedAt = "", ""
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

// GetReleaseNotes returns recent releases, newest first, with their notes.
// GitHub is asked at most every few minutes.
func (s *ArchiveService) GetReleaseNotes() ([]updater.Release, error) {
	if updateRepo == "" {
		return nil, errors.New("release notes aren't available in this build")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.history.Get(ctx)
}
