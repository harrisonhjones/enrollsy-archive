// Package config loads and saves the app's settings. It never holds secrets;
// those are in the OS keychain (see package creds).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // Windows has no zoneinfo database
)

// Child maps a display name (the archive folder name) to an enrollment.
type Child struct {
	Name         string `json:"name"` // archive folder name
	EnrollmentID string `json:"enrollment_id"`
	FirstName    string `json:"first_name,omitempty"`
	LastName     string `json:"last_name,omitempty"`
	LastSynced   string `json:"last_synced,omitempty"` // RFC 3339, last successful sync
	LastError    string `json:"last_error,omitempty"`  // last sync error, "" if it worked
}

// Config is the app's settings file. It holds no secrets.
type Config struct {
	CompanyID       string  `json:"company_id"`
	Timezone        string  `json:"timezone"`
	ArchiveDir      string  `json:"archive_dir,omitempty"`
	ParentAccountID string  `json:"parent_account_id,omitempty"`
	Children        []Child `json:"children"`

	// Shown in the app; not needed for syncing.
	SchoolName   string `json:"school_name,omitempty"`
	SchoolSlug   string `json:"school_slug,omitempty"`
	SchoolLogo   string `json:"school_logo,omitempty"`
	AccountEmail string `json:"account_email,omitempty"`

	// Options. Pointers so a missing value means the default.
	WriteEXIF     *bool  `json:"write_exif,omitempty"`      // default on
	SaveRawJSON   bool   `json:"save_raw_json,omitempty"`   // default off
	AutoSyncHours *int   `json:"auto_sync_hours,omitempty"` // default 6; 0 = off
	Notify        *bool  `json:"notify,omitempty"`          // default on
	AutoUpdate    *bool  `json:"auto_update,omitempty"`     // default on
	Theme         string `json:"theme,omitempty"`           // system (default), light or dark
	Telemetry     *bool  `json:"telemetry,omitempty"`       // anonymous daily usage report; default on

	// Versions, for the one-time "What's new" link after an update.
	LastRunVersion string `json:"last_run_version,omitempty"` // the release that last started
	UpdatedFrom    string `json:"updated_from,omitempty"`     // the release before the last update; "" once seen
	UpdatedAt      string `json:"updated_at,omitempty"`       // RFC 3339, when the update was first run
}

// DefaultAutoSyncHours is how often the app checks unless set otherwise.
const DefaultAutoSyncHours = 6

func orTrue(p *bool) bool { return p == nil || *p }

// ExifOn reports whether photos get EXIF tags.
func (c *Config) ExifOn() bool { return orTrue(c.WriteEXIF) }

// NotifyOn reports whether new photos raise a notification.
func (c *Config) NotifyOn() bool { return orTrue(c.Notify) }

// TelemetryOn reports whether the anonymous daily usage report is sent.
func (c *Config) TelemetryOn() bool { return orTrue(c.Telemetry) }

// AutoUpdateOn reports whether updates install by themselves.
func (c *Config) AutoUpdateOn() bool { return orTrue(c.AutoUpdate) }

// SyncEvery is the automatic sync interval; 0 means off.
func (c *Config) SyncEvery() time.Duration {
	h := DefaultAutoSyncHours
	if c.AutoSyncHours != nil {
		h = *c.AutoSyncHours
	}
	return time.Duration(h) * time.Hour
}

// Ptr returns a pointer to v, for the option fields.
func Ptr[T any](v T) *T { return &v }

// Remove deletes the config file (sign out). The archive is left alone.
func Remove(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// AppDir is the folder under the user config dir that holds the settings
// and other app state. Demo mode uses its own, so it never touches real ones.
var AppDir = "enrollsy-archive"

// DefaultPath is <user config dir>/<AppDir>/config.json.
func DefaultPath() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, AppDir, "config.json"), nil
}

// Load reads a config file. A missing file gives an empty config and an error
// that satisfies errors.Is(err, os.ErrNotExist).
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return &Config{}, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Save writes the config atomically, creating its folder.
func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Location returns the configured time zone. Setup stores the school's zone
// from Enrollsy; America/New_York is only a fallback for configs without one.
func (c *Config) Location() (*time.Location, error) {
	tz := c.Timezone
	if tz == "" {
		tz = "America/New_York"
	}
	return time.LoadLocation(tz)
}

// Validate checks the fields a sync needs.
func (c *Config) Validate() error {
	switch {
	case c.CompanyID == "":
		return errors.New("config: company_id is not set")
	case c.ArchiveDir == "":
		return errors.New("config: archive_dir is not set")
	}
	_, err := c.Location()
	return err
}

// AddChild adds an enrollment under a folder name made from the first name
// ("Ava Rose" -> "Ava"), made unique, and returns that name. Names already
// in the config are kept, so existing archive folders stay put.
func (c *Config) AddChild(enrollmentID, firstName, lastName string) string {
	name := c.FolderNameFor(firstName)
	c.Children = append(c.Children, Child{Name: name, EnrollmentID: enrollmentID, FirstName: firstName, LastName: lastName})
	return name
}

// FolderNameFor is the folder name AddChild would use.
func (c *Config) FolderNameFor(firstName string) string {
	base := SafeName(firstName)
	name := base
	for i := 2; c.hasName(name); i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

func (c *Config) hasName(n string) bool {
	for _, ch := range c.Children {
		if strings.EqualFold(ch.Name, n) {
			return true
		}
	}
	return false
}

// SafeName is the first word of a name, without characters that are unsafe in
// folder names on any OS; "Child" if nothing is left.
func SafeName(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		s = f[0]
	}
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, s)
	s = strings.Trim(s, ". ")
	if s == "" {
		return "Child"
	}
	return s
}

// Enrollsy IDs are Prisma cuids: "c" followed by 24 lowercase letters/digits.
var cuidRE = regexp.MustCompile(`\bc[a-z0-9]{24}\b`)

// CompanyIDFrom returns s if it is an ID, or the first ID found in a link.
// It returns "" when there is none (for example, a link that holds only the
// school's name).
func CompanyIDFrom(s string) string {
	return cuidRE.FindString(s)
}

// MergeSyncResult copies what a sync records (each child's LastSynced and
// LastError, matched by enrollment ID, and the parent-account ID when the sync
// learned one) from done into c. Everything else in c is left as it is, so a
// sync that ran for minutes doesn't overwrite settings changed meanwhile.
func (c *Config) MergeSyncResult(done *Config) {
	for _, d := range done.Children {
		for i := range c.Children {
			if c.Children[i].EnrollmentID == d.EnrollmentID {
				c.Children[i].LastSynced, c.Children[i].LastError = d.LastSynced, d.LastError
			}
		}
	}
	if done.ParentAccountID != "" {
		c.ParentAccountID = done.ParentAccountID
	}
}
