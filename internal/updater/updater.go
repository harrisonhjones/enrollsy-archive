// Package updater checks GitHub releases for a newer version of the app and
// replaces the running executable with it. Release assets are named
// enrollsy-archive_<os>_<arch>.zip and listed with their SHA-256 sums in
// checksums.txt, which every download is checked against.
package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"

	"github.com/creativeprojects/go-selfupdate"
)

func init() {
	// The library logs its search; keep that out of the app's output.
	selfupdate.SetLogger(log.New(io.Discard, "", 0))
}

// ErrNotConfigured means this build has no release repository to check.
var ErrNotConfigured = errors.New("this build isn't set up to check for updates")

// Info describes the newest release.
type Info struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"` // Latest is newer than Current
	Notes     string `json:"notes"`
	URL       string `json:"url"` // release page
}

// Checker checks one repository ("owner/name"). It is safe for concurrent use.
type Checker struct {
	Repo    string
	Current string // this build's version, e.g. "0.3.0"; "dev" builds never update; guarded by mu

	mu      sync.Mutex // guards release and Current
	release *selfupdate.Release
}

func (c *Checker) updater() (*selfupdate.Updater, error) {
	if c.Repo == "" {
		return nil, ErrNotConfigured
	}
	src, err := selfupdate.NewGitHubSource(selfupdate.GitHubConfig{})
	if err != nil {
		return nil, err
	}
	return selfupdate.NewUpdater(selfupdate.Config{
		Source:    src,
		Validator: &selfupdate.ChecksumValidator{UniqueFilename: "checksums.txt"},
	})
}

// Check looks up the latest release.
func (c *Checker) Check(ctx context.Context) (*Info, error) {
	up, err := c.updater()
	if err != nil {
		return nil, err
	}
	rel, found, err := up.DetectLatest(ctx, selfupdate.ParseSlug(c.Repo))
	if err != nil {
		return nil, fmt.Errorf("checking for updates: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	info := &Info{Current: c.Current}
	if !found {
		return info, nil
	}
	c.release = rel
	info.Latest, info.Notes, info.URL = rel.Version(), rel.ReleaseNotes, rel.URL
	info.Available = IsRelease(c.Current) && rel.GreaterThan(strings.TrimPrefix(c.Current, "v"))
	return info, nil
}

// Install downloads the release found by Check, verifies its checksum and
// replaces the executable. The running copy keeps running; the new version
// starts on the next launch.
func (c *Checker) Install(ctx context.Context) error {
	c.mu.Lock()
	rel := c.release
	c.mu.Unlock()
	if rel == nil {
		return errors.New("check for updates first")
	}
	up, err := c.updater()
	if err != nil {
		return err
	}
	exe, err := selfupdate.ExecutablePath()
	if err != nil {
		return err
	}
	if err := up.UpdateTo(ctx, rel, exe); err != nil {
		return fmt.Errorf("installing the update: %w", err)
	}
	c.mu.Lock()
	c.Current = rel.Version()
	c.mu.Unlock()
	return nil
}

// IsRelease reports whether v is a real version rather than a dev build.
func IsRelease(v string) bool {
	v = strings.TrimPrefix(v, "v")
	return v != "" && v != "dev" && v[0] >= '0' && v[0] <= '9'
}
