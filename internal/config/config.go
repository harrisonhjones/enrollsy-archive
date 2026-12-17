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
	Name         string `json:"name"`
	EnrollmentID string `json:"enrollment_id"`
	Note         string `json:"note,omitempty"`
}

// Config is the same shape as the prototype's config.json, plus a few fields.
type Config struct {
	CompanyID       string  `json:"company_id"`
	Timezone        string  `json:"timezone"`
	ArchiveDir      string  `json:"archive_dir,omitempty"`
	ParentAccountID string  `json:"parent_account_id,omitempty"`
	Children        []Child `json:"children"`
}

// DefaultPath is <user config dir>/enrollsy-archive/config.json.
func DefaultPath() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "enrollsy-archive", "config.json"), nil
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

// Location returns the configured time zone (default America/New_York, as in
// the prototype).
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
func (c *Config) AddChild(enrollmentID, firstName string) string {
	base := SafeName(firstName)
	name := base
	for i := 2; c.hasName(name); i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	c.Children = append(c.Children, Child{Name: name, EnrollmentID: enrollmentID})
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
