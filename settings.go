package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"enrollsy-archive/internal/archive"
	"enrollsy-archive/internal/autostart"
	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/creds"
	"enrollsy-archive/internal/enrollsy"
)

// Settings is everything the settings screen edits.
type Settings struct {
	Email      string `json:"email"`
	SchoolName string `json:"schoolName"`

	ArchiveDir    string          `json:"archiveDir"`
	Children      []SettingsChild `json:"children"`
	ChildrenError string          `json:"childrenError,omitempty"` // couldn't ask Enrollsy
	WriteEXIF     bool            `json:"writeExif"`
	SaveRawJSON   bool            `json:"saveRawJson"`
	AutoSyncHours int             `json:"autoSyncHours"` // 0 = off
	Notify        bool            `json:"notify"`
	StartAtLogin  bool            `json:"startAtLogin"`
	AutoUpdate    bool            `json:"autoUpdate"`
	Telemetry     bool            `json:"telemetry"` // anonymous daily usage report
	RepoURL       string          `json:"repoUrl"`   // the project on GitHub; empty in local builds
	Theme         string          `json:"theme"`
	Version       string          `json:"version"`
	Update        UpdateState     `json:"update"`
}

// SettingsChild is a child that can be switched on or off.
type SettingsChild struct {
	EnrollmentID string `json:"enrollmentId"`
	FirstName    string `json:"firstName"`
	LastName     string `json:"lastName"`
	Folder       string `json:"folder"`
	Selected     bool   `json:"selected"`
}

// SaveResult tells the screen what happens next.
type SaveResult struct {
	SyncNow bool `json:"syncNow"` // file options changed; a sync applies them
}

// GetSettings returns the current settings. The children list comes from
// Enrollsy, so newly enrolled children can be added; without a connection it
// shows only the children already being archived.
func (s *ArchiveService) GetSettings() (*Settings, error) {
	cfg, _, err := configured()
	if err != nil {
		return nil, err
	}
	st := &Settings{
		Email: cfg.AccountEmail, SchoolName: cfg.SchoolName, ArchiveDir: cfg.ArchiveDir,
		WriteEXIF: cfg.ExifOn(), SaveRawJSON: cfg.SaveRawJSON, AutoSyncHours: int(cfg.SyncEvery().Hours()),
		Notify: cfg.NotifyOn(), StartAtLogin: autostart.Enabled(), AutoUpdate: cfg.AutoUpdateOn(),
		Telemetry: cfg.TelemetryOn(),
		RepoURL:   repoURL(),
		Theme:     cfg.Theme, Version: version, Update: s.GetUpdateState(),
	}
	if st.Theme == "" {
		st.Theme = "system"
	}
	selected := map[string]config.Child{}
	for _, ch := range cfg.Children {
		selected[ch.EnrollmentID] = ch
		st.Children = append(st.Children, SettingsChild{EnrollmentID: ch.EnrollmentID, FirstName: ch.FirstName,
			LastName: ch.LastName, Folder: ch.Name, Selected: true})
	}
	ctx, cancel := netCtx()
	defer cancel()
	c, err := client(ctx, cfg)
	var ens []enrollsy.Enrollment
	if err == nil {
		ens, err = c.Enrollments(ctx, cfg.ParentAccountID, cfg.CompanyID)
	}
	if err != nil {
		st.ChildrenError = "Couldn't get the list of children from Enrollsy: " + err.Error()
		return st, nil
	}
	names := &config.Config{Children: append([]config.Child(nil), cfg.Children...)}
	for _, en := range ens {
		if _, ok := selected[en.ID]; ok {
			continue
		}
		folder := names.AddChild(en.ID, en.FirstName, en.LastName)
		st.Children = append(st.Children, SettingsChild{EnrollmentID: en.ID, FirstName: en.FirstName,
			LastName: en.LastName, Folder: folder})
	}
	return st, nil
}

// SaveSettings applies the settings. Changing the archive folder points the
// app at the new folder; nothing is moved or deleted. Children switched off
// stop being synced; their folders stay.
func (s *ArchiveService) SaveSettings(in Settings) (*SaveResult, error) {
	if s.isRunning() {
		return nil, errors.New("wait for the sync to finish, or stop it, before saving")
	}
	res := &SaveResult{}
	newDir := ""
	err := updateConfig(func(cfg *config.Config) error {
		if err := cfg.Validate(); err != nil {
			return err
		}
		dir, err := filepath.Abs(in.ArchiveDir)
		if err != nil || in.ArchiveDir == "" {
			return errors.New("choose an archive folder")
		}
		if dir != cfg.ArchiveDir {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("can't use that folder: %w", err)
			}
			cfg.ArchiveDir = dir
			res.SyncNow = true
		}

		// Children: keep existing entries (and their sync history), add new ones.
		old := map[string]config.Child{}
		for _, ch := range cfg.Children {
			old[ch.EnrollmentID] = ch
		}
		var kept []config.Child
		for _, ch := range in.Children {
			if !ch.Selected {
				continue
			}
			if prev, ok := old[ch.EnrollmentID]; ok {
				kept = append(kept, prev)
			}
		}
		cfg.Children = kept
		for _, ch := range in.Children {
			if _, ok := old[ch.EnrollmentID]; ch.Selected && !ok {
				cfg.AddChild(ch.EnrollmentID, ch.FirstName, ch.LastName)
				res.SyncNow = true
			}
		}
		if len(cfg.Children) == 0 {
			return errors.New("choose at least one child")
		}

		if in.WriteEXIF != cfg.ExifOn() || in.SaveRawJSON != cfg.SaveRawJSON {
			res.SyncNow = true
		}
		cfg.WriteEXIF = config.Ptr(in.WriteEXIF)
		cfg.SaveRawJSON = in.SaveRawJSON
		if in.AutoSyncHours < 0 || (in.AutoSyncHours > 0 && in.AutoSyncHours < 2) {
			return errors.New("check at most every 2 hours, to be gentle with Enrollsy")
		}
		cfg.AutoSyncHours = config.Ptr(in.AutoSyncHours)
		cfg.Notify = config.Ptr(in.Notify)
		cfg.AutoUpdate = config.Ptr(in.AutoUpdate)
		cfg.Telemetry = config.Ptr(in.Telemetry)
		switch in.Theme {
		case "light", "dark":
			cfg.Theme = in.Theme
		default:
			cfg.Theme = ""
		}
		if in.StartAtLogin != autostart.Enabled() {
			if err := autostart.Set(in.StartAtLogin); err != nil {
				return fmt.Errorf("couldn't change starting at sign-in: %w", err)
			}
		}
		newDir = cfg.ArchiveDir
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("the app isn't set up yet")
	}
	if err != nil {
		return nil, err
	}
	s.root.Store(newDir)
	s.mu.Lock()
	s.posts = map[string][]archive.PostSummary{}
	s.mu.Unlock()
	return res, nil
}

// SetTheme saves just the theme (system, light or dark).
func (s *ArchiveService) SetTheme(theme string) error {
	if theme != "light" && theme != "dark" {
		theme = ""
	}
	err := updateConfig(func(cfg *config.Config) error { cfg.Theme = theme; return nil })
	if errors.Is(err, os.ErrNotExist) {
		// Not set up yet: the page keeps the theme in localStorage and FinishSetup saves it.
		return nil
	}
	return err
}

// ChangeSignIn replaces the stored email and password after checking them at
// the same school.
func (s *ArchiveService) ChangeSignIn(email, password string) error {
	cfg, _, err := configured()
	if err != nil {
		return err
	}
	ctx, cancel := netCtx()
	defer cancel()
	pid, tok, err := enrollsy.New("").Login(ctx, cfg.CompanyID, email, password)
	if err != nil {
		if errors.Is(err, enrollsy.ErrAuth) {
			return errors.New("that email and password didn't work for this school")
		}
		return err
	}
	if pid != "" && cfg.ParentAccountID != "" && pid != cfg.ParentAccountID {
		return errors.New("that account belongs to a different family; log out and set up again to switch families")
	}
	if err := creds.SetLogin(creds.Keychain, creds.Login{Email: email, Password: password}); err != nil {
		return err
	}
	if err := creds.SetToken(creds.Keychain, tok); err != nil {
		return err
	}
	return updateConfig(func(c *config.Config) error {
		if pid != "" {
			c.ParentAccountID = pid
		}
		c.AccountEmail = email
		return nil
	})
}

// repoURL is the project's GitHub page, known in release builds.
func repoURL() string {
	if updateRepo == "" {
		return ""
	}
	return "https://github.com/" + updateRepo
}
