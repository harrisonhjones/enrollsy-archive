package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Masterminds/semver/v3"
)

// Release is one published release, for the release-notes history.
type Release struct {
	Version string `json:"version"` // without the leading "v"
	Date    string `json:"date"`    // RFC 3339 publish time; "" if unknown
	Notes   string `json:"notes"`   // Markdown, as written on GitHub
	URL     string `json:"url"`     // release page
}

// HistoryCacheFor is how long a fetched history is reused.
const HistoryCacheFor = 10 * time.Minute

// historyCount is how many releases are asked for.
const historyCount = 10

// History fetches recent releases of one repository ("owner/name") from
// GitHub's public API, newest first, and keeps them in memory for a while.
// It is safe for concurrent use.
type History struct {
	Repo    string
	APIBase string       // default https://api.github.com
	Client  *http.Client // default: 30 s timeout

	mu    sync.Mutex
	cache []Release
	at    time.Time
	now   func() time.Time // for tests
}

// Get returns the recent releases, from the cache when it is fresh. Drafts
// and prereleases are left out.
func (h *History) Get(ctx context.Context) ([]Release, error) {
	if h.Repo == "" {
		return nil, ErrNotConfigured
	}
	now := time.Now
	if h.now != nil {
		now = h.now
	}
	h.mu.Lock()
	if h.cache != nil && now().Sub(h.at) < HistoryCacheFor {
		out := h.cache
		h.mu.Unlock()
		return out, nil
	}
	h.mu.Unlock()

	rels, err := h.fetch(ctx)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.cache, h.at = rels, now()
	h.mu.Unlock()
	return rels, nil
}

func (h *History) fetch(ctx context.Context) ([]Release, error) {
	base := h.APIBase
	if base == "" {
		base = "https://api.github.com"
	}
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	url := fmt.Sprintf("%s/repos/%s/releases?per_page=%d", strings.TrimSuffix(base, "/"), h.Repo, historyCount)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "enrollsy-archive")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("getting release notes: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("getting release notes: GitHub answered %s", resp.Status)
	}
	return parseReleases(io.LimitReader(resp.Body, 4<<20))
}

// parseReleases reads GitHub's release list, skipping drafts, prereleases
// and tags that aren't versions, newest version first.
func parseReleases(r io.Reader) ([]Release, error) {
	var raw []struct {
		TagName     string `json:"tag_name"`
		Body        string `json:"body"`
		HTMLURL     string `json:"html_url"`
		Draft       bool   `json:"draft"`
		Prerelease  bool   `json:"prerelease"`
		PublishedAt string `json:"published_at"`
	}
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return nil, fmt.Errorf("reading release notes: %w", err)
	}
	type item struct {
		rel Release
		v   *semver.Version
	}
	var items []item
	for _, x := range raw {
		if x.Draft || x.Prerelease {
			continue
		}
		v, err := semver.NewVersion(x.TagName)
		if err != nil || v.Prerelease() != "" {
			continue
		}
		items = append(items, item{Release{Version: v.String(), Date: x.PublishedAt, Notes: x.Body, URL: x.HTMLURL}, v})
	}
	// GitHub lists by creation time; sort by version so the order is right
	// even when an older line gets a fix release later.
	sort.SliceStable(items, func(i, j int) bool { return items[i].v.GreaterThan(items[j].v) })
	out := make([]Release, 0, len(items))
	for _, it := range items {
		out = append(out, it.rel)
	}
	return out, nil
}

// Newer reports whether version a is newer than version b. Versions that
// aren't valid (such as "dev") are never newer, and nothing is newer than them.
func Newer(a, b string) bool {
	va, err := semver.NewVersion(a)
	if err != nil {
		return false
	}
	vb, err := semver.NewVersion(b)
	if err != nil {
		return false
	}
	return va.GreaterThan(vb)
}
