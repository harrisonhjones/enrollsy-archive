package updater

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const sampleReleases = `[
  {"tag_name":"v0.6.0-rc.1","body":"rc","html_url":"https://github.com/o/r/releases/tag/v0.6.0-rc.1","draft":false,"prerelease":true,"published_at":"2026-12-10T00:00:00Z"},
  {"tag_name":"v0.6.0","body":"draft","html_url":"","draft":true,"prerelease":false,"published_at":null},
  {"tag_name":"v0.4.1","body":"fix","html_url":"https://github.com/o/r/releases/tag/v0.4.1","draft":false,"prerelease":false,"published_at":"2026-12-09T00:00:00Z"},
  {"tag_name":"v0.5.0","body":"## Features\n- new","html_url":"https://github.com/o/r/releases/tag/v0.5.0","draft":false,"prerelease":false,"published_at":"2026-12-08T00:00:00Z"},
  {"tag_name":"nightly","body":"x","html_url":"","draft":false,"prerelease":false,"published_at":"2026-12-01T00:00:00Z"},
  {"tag_name":"v0.4.0","body":"","html_url":"https://github.com/o/r/releases/tag/v0.4.0","draft":false,"prerelease":false,"published_at":"2026-12-01T00:00:00Z"}
]`

func TestHistoryFetchesAndFilters(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/repos/o/r/releases" || r.URL.Query().Get("per_page") != "10" {
			t.Errorf("unexpected request %s", r.URL)
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("request carries a token")
		}
		_, _ = w.Write([]byte(sampleReleases))
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	h := &History{Repo: "o/r", APIBase: srv.URL, now: func() time.Time { return now }}
	got, err := h.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"0.5.0", "0.4.1", "0.4.0"}
	if len(got) != len(want) {
		t.Fatalf("got %d releases %+v, want %v", len(got), got, want)
	}
	for i, v := range want {
		if got[i].Version != v {
			t.Errorf("release %d is %s, want %s", i, got[i].Version, v)
		}
	}
	if got[0].Notes != "## Features\n- new" || got[0].Date != "2026-12-08T00:00:00Z" || got[0].URL == "" {
		t.Errorf("fields not copied: %+v", got[0])
	}

	// A second call within the cache time doesn't ask GitHub again.
	now = now.Add(5 * time.Minute)
	if _, err := h.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Errorf("GitHub asked %d times, want 1 (cached)", calls.Load())
	}
	// After it expires, it does.
	now = now.Add(HistoryCacheFor)
	if _, err := h.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("GitHub asked %d times, want 2 (cache expired)", calls.Load())
	}
}

func TestHistoryErrors(t *testing.T) {
	if _, err := (&History{}).Get(context.Background()); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("no repo: got %v, want ErrNotConfigured", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusForbidden)
	}))
	defer srv.Close()
	h := &History{Repo: "o/r", APIBase: srv.URL}
	if _, err := h.Get(context.Background()); err == nil {
		t.Error("a 403 should be an error")
	}
	if h.cache != nil {
		t.Error("errors must not be cached")
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.5.0", "0.4.2", true},
		{"v0.10.0", "0.9.9", true},
		{"0.4.2", "0.5.0", false},
		{"0.5.0", "0.5.0", false},
		{"dev", "0.5.0", false},
		{"0.5.0", "dev", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
