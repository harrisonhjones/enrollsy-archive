package demo

import (
	"testing"
	"time"
)

// A demo started tomorrow serves today's posts unchanged, with the same IDs,
// so an existing demo archive keeps syncing normally.
func TestPostsStableAcrossDays(t *testing.T) {
	now := time.Date(2026, 3, 11, 18, 0, 0, 0, time.UTC)
	a, b := newStore(now), newStore(now.Add(24*time.Hour))
	ids := map[string]time.Time{}
	for _, p := range b.posts[kids[0].EnrollmentID] {
		ids[p.ID] = p.At
	}
	checked := 0
	for _, p := range a.posts[kids[0].EnrollmentID] {
		if now.Sub(p.At) > 85*24*time.Hour {
			continue // may have dropped out of tomorrow's 90-day window
		}
		if at, ok := ids[p.ID]; !ok || !at.Equal(p.At) {
			t.Fatalf("post %s (%v) changed or missing tomorrow", p.ID, p.At)
		}
		checked++
	}
	if checked < 100 {
		t.Errorf("only %d posts compared", checked)
	}
}
