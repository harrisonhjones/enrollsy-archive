// Package telemetry sends one anonymous usage report a day to PostHog, when
// the user leaves "Share anonymous usage data" on (Settings). The report never
// contains names, the account email, enrollment or parent-account IDs, post
// content or file names. It is identified by a random install ID that isn't
// linked to the Enrollsy account. Rough location comes from PostHog's GeoIP
// lookup of the request; the app doesn't look up its location itself.
//
// Release builds set the PostHog host and project key with -ldflags; without
// a key nothing is ever sent, but Preview still shows what would be.
package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"enrollsy-archive/internal/archive"
	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/enrollsy"
)

// Set at build time with -ldflags "-X enrollsy-archive/internal/telemetry.Host=...
// -X enrollsy-archive/internal/telemetry.Key=...". Empty in local builds.
var (
	Host = ""
	Key  = ""
)

// Default is the sender for this build, keeping its state beside the settings
// file.
func Default() *Sender {
	path, _ := StatePath()
	return &Sender{Host: Host, Key: Key, State: path}
}

// Event is the PostHog event name of the daily report.
const Event = "daily_report"

// Every is the least time between two reports.
const Every = 24 * time.Hour

// App describes the running program.
type App struct {
	Version    string // "dev" for local builds
	Mode       string // "app" (desktop) or "cli"
	LaunchedBy string // "sign-in" (started with the computer), "user", or "" for the CLI
}

// Sender posts reports. Host is e.g. https://eu.i.posthog.com.
type Sender struct {
	Host  string
	Key   string // PostHog project API key (public by design)
	State string // path of the state file; see StatePath
	HTTP  *http.Client
}

// Enabled reports whether this build can send at all.
func (s *Sender) Enabled() bool { return s != nil && s.Host != "" && s.Key != "" }

// State is kept next to the settings file. Counters cover the time since the
// last report and reset when one is sent.
type State struct {
	InstallID     string    `json:"install_id"`
	LastSent      time.Time `json:"last_sent,omitzero"`
	SyncsOK       int       `json:"syncs_ok"`
	SyncsFailed   int       `json:"syncs_failed"`
	LastErrorKind string    `json:"last_error_kind,omitempty"`
	LastSyncOK    time.Time `json:"last_sync_ok,omitzero"`
	UpdatesOK     int       `json:"updates_ok"`
	UpdatesFailed int       `json:"updates_failed"`

	// Error reports sent today (UTC), for the daily limits.
	ErrorDay    string   `json:"error_day,omitempty"`
	ErrorsSent  int      `json:"errors_sent,omitempty"`
	ErrorPrints []string `json:"error_prints,omitempty"`
}

var mu sync.Mutex // guards the state file within this process

// StatePath is telemetry.json beside the settings file.
func StatePath() (string, error) {
	p, err := config.DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "telemetry.json"), nil
}

func load(path string) State {
	var st State
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.InstallID == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		st.InstallID = hex.EncodeToString(b)
	}
	return st
}

func save(path string, st State) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func (s *Sender) update(f func(*State)) {
	if s == nil || s.State == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	st := load(s.State)
	f(&st)
	_ = save(s.State, st)
}

// RecordSync counts a finished sync; err is nil on success. A cancelled sync
// isn't counted.
func (s *Sender) RecordSync(err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	s.update(func(st *State) {
		if err == nil {
			st.SyncsOK++
			st.LastSyncOK = time.Now().UTC()
			return
		}
		st.SyncsFailed++
		st.LastErrorKind = ErrorKind(err)
	})
}

// RecordUpdate counts an update install attempt.
func (s *Sender) RecordUpdate(err error) {
	s.update(func(st *State) {
		if err == nil {
			st.UpdatesOK++
		} else {
			st.UpdatesFailed++
		}
	})
}

// ErrorKind sorts a sync error into a coarse kind; the message isn't sent.
func ErrorKind(err error) string {
	var ne net.Error
	switch {
	case err == nil:
		return ""
	case errors.Is(err, enrollsy.ErrAuth):
		return "sign_in"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne):
		return "network"
	case errors.Is(err, os.ErrPermission), errors.Is(err, os.ErrNotExist):
		return "disk"
	default:
		return "other" // includes errors returned by Enrollsy
	}
}

// Properties builds the report. It reads the archive's post data to count
// posts, so it takes a moment on large archives.
func Properties(cfg *config.Config, app App, st State) map[string]any {
	p := map[string]any{
		"app_version":     app.Version,
		"app_mode":        app.Mode,
		"os":              osName(),
		"os_version":      osVersion(),
		"arch":            runtime.GOARCH,
		"language":        language(),
		"school_timezone": cfg.Timezone, // from Enrollsy; dates posts
		"device_timezone": deviceTimezone(),
		"utc_offset":      utcOffset(),
		"school_id":       cfg.CompanyID,
		"children":        childBucket(len(cfg.Children)),

		"setting_photo_details":   cfg.ExifOn(),
		"setting_raw_json":        cfg.SaveRawJSON,
		"setting_auto_sync_hours": int(cfg.SyncEvery().Hours()),
		"setting_notify":          cfg.NotifyOn(),
		"setting_auto_update":     cfg.AutoUpdateOn(),
		"setting_theme":           themeOr(cfg.Theme),

		"syncs_ok":       st.SyncsOK,
		"syncs_failed":   st.SyncsFailed,
		"updates_ok":     st.UpdatesOK,
		"updates_failed": st.UpdatesFailed,

		// PostHog: don't build a person profile for this install.
		"$process_person_profile": false,
	}
	if app.LaunchedBy != "" {
		p["launched_by"] = app.LaunchedBy
	}
	if st.LastErrorKind != "" {
		p["last_error_kind"] = st.LastErrorKind
	}
	if !st.LastSyncOK.IsZero() {
		p["days_since_sync_ok"] = int(time.Since(st.LastSyncOK).Hours() / 24)
	}
	var total archive.Stats
	ar := &archive.Archive{Root: cfg.ArchiveDir}
	if loc, err := cfg.Location(); err == nil {
		ar.Loc = loc
	}
	for _, ch := range cfg.Children {
		posts, err := ar.Summaries(ch.Name)
		if err != nil {
			continue
		}
		s := archive.StatsOf(posts)
		total.Total += s.Total
		total.Photos += s.Photos
		total.Videos += s.Videos
	}
	p["posts"] = sizeBucket(total.Total)
	p["photos"] = sizeBucket(total.Photos)
	p["videos"] = sizeBucket(total.Videos)
	return p
}

// Preview is the report as it would be sent now, for the settings screen.
func (s *Sender) Preview(cfg *config.Config, app App) map[string]any {
	st := State{InstallID: "(random, made on first use)"}
	if s != nil && s.State != "" {
		s.update(func(*State) {}) // keep the install ID it shows
		mu.Lock()
		st = load(s.State)
		mu.Unlock()
	}
	return map[string]any{
		"event":       Event,
		"distinct_id": st.InstallID,
		"properties":  Properties(cfg, app, st),
	}
}

// SendIfDue sends a report when the last one is a day old or more. It does
// nothing when telemetry is off or this build has no PostHog key.
func (s *Sender) SendIfDue(ctx context.Context, cfg *config.Config, app App) error {
	if !s.Enabled() || !cfg.TelemetryOn() || s.State == "" {
		return nil
	}
	mu.Lock()
	st := load(s.State)
	mu.Unlock()
	if !st.LastSent.IsZero() && time.Since(st.LastSent) < Every {
		return nil
	}
	body, err := json.Marshal(map[string]any{
		"api_key":     s.Key,
		"event":       Event,
		"distinct_id": st.InstallID,
		"properties":  Properties(cfg, app, st),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Host+"/i/v0/e/", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("telemetry: HTTP %d", resp.StatusCode)
	}
	// Sent: reset the counters, keep the install ID and last good sync.
	s.update(func(cur *State) {
		*cur = State{InstallID: cur.InstallID, LastSent: time.Now().UTC(), LastSyncOK: cur.LastSyncOK,
			ErrorDay: cur.ErrorDay, ErrorsSent: cur.ErrorsSent, ErrorPrints: cur.ErrorPrints,
			// keep anything counted while the request was in flight
			SyncsOK: cur.SyncsOK - st.SyncsOK, SyncsFailed: cur.SyncsFailed - st.SyncsFailed,
			UpdatesOK: cur.UpdatesOK - st.UpdatesOK, UpdatesFailed: cur.UpdatesFailed - st.UpdatesFailed}
		if cur.SyncsFailed > 0 {
			cur.LastErrorKind = st.LastErrorKind
		}
	})
	return nil
}

func childBucket(n int) string {
	if n >= 4 {
		return "4+"
	}
	return fmt.Sprint(n)
}

// sizeBucket turns a count into a range, so exact numbers aren't sent.
func sizeBucket(n int) string {
	switch {
	case n == 0:
		return "0"
	case n < 100:
		return "1-99"
	case n < 1000:
		return "100-999"
	case n < 5000:
		return "1000-4999"
	case n < 20000:
		return "5000-19999"
	default:
		return "20000+"
	}
}

func themeOr(t string) string {
	if t == "" {
		return "system"
	}
	return t
}

func utcOffset() string {
	_, off := time.Now().Zone()
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	return fmt.Sprintf("%s%02d:%02d", sign, off/3600, off%3600/60)
}

func osName() string { return runtime.GOOS }
