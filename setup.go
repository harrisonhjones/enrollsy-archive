package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"enrollsy-archive/internal/archive"
	"enrollsy-archive/internal/autostart"
	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/creds"
	"enrollsy-archive/internal/enrollsy"
	"enrollsy-archive/internal/updater"
)

// pendingSetup holds the sign-in between the wizard's steps. Nothing is
// written to disk or the keychain until FinishSetup.
type pendingSetup struct {
	school      enrollsy.School
	email, pw   string
	token, pid  string
	enrollments []enrollsy.Enrollment
}

// SetupChild is a child offered in the wizard's last step.
type SetupChild struct {
	EnrollmentID  string `json:"enrollmentId"`
	FirstName     string `json:"firstName"`
	LastName      string `json:"lastName"`
	Folder        string `json:"folder"`        // archive folder name it will use
	ExistingPosts int    `json:"existingPosts"` // posts already in that folder
}

// FindSchool looks up a school from a portal link, its slug, its name or its
// company ID. It needs no sign-in.
func (s *ArchiveService) FindSchool(input string) (*enrollsy.School, error) {
	ctx, cancel := netCtx()
	defer cancel()
	s.mu.Lock()
	if s.setupStarted.IsZero() {
		s.setupStarted = time.Now()
	}
	s.mu.Unlock()
	c := enrollsy.New("")
	if id := config.CompanyIDFrom(input); id != "" {
		if sc, err := c.SchoolByID(ctx, id); err == nil {
			s.foundSchoolBy(input)
			return sc, nil
		}
	}
	for _, slug := range enrollsy.SlugCandidates(input) {
		sc, err := c.SchoolBySlug(ctx, slug)
		if err == nil {
			s.foundSchoolBy(input)
			return sc, nil
		}
		if !errors.Is(err, enrollsy.ErrNoSchool) {
			return nil, fmt.Errorf("couldn't reach Enrollsy: %w", err)
		}
	}
	return nil, errors.New("no school found. Try the link from your school's Enrollsy sign-in page")
}

// foundSchoolBy notes whether the school was found from a link or a name.
func (s *ArchiveService) foundSchoolBy(input string) {
	by := "name"
	if strings.Contains(input, "/") || strings.Contains(strings.ToLower(input), "enrollsy.") {
		by = "link"
	}
	s.mu.Lock()
	s.schoolFoundBy = by
	s.mu.Unlock()
}

// SignIn checks the parent's email and password at the school and returns
// the number of children found. The login is kept in memory until setup ends.
func (s *ArchiveService) SignIn(school enrollsy.School, email, password string) (int, error) {
	if school.ID == "" {
		return 0, errors.New("choose a school first")
	}
	ctx, cancel := netCtx()
	defer cancel()
	c := enrollsy.New("")
	pid, tok, err := c.Login(ctx, school.ID, email, password)
	if err != nil {
		if errors.Is(err, enrollsy.ErrAuth) {
			return 0, errors.New("that email and password didn't work for this school")
		}
		return 0, err
	}
	if pid == "" {
		return 0, errors.New("signed in, but Enrollsy didn't say which family account this is")
	}
	ens, err := c.Enrollments(ctx, pid, school.ID)
	if err != nil {
		return 0, fmt.Errorf("signed in, but couldn't list your children: %w", err)
	}
	s.mu.Lock()
	s.pending = &pendingSetup{school: school, email: email, pw: password, token: tok, pid: pid, enrollments: ens}
	s.mu.Unlock()
	return len(ens), nil
}

// DefaultArchiveDir is Documents/Enrollsy Archive.
func (s *ArchiveService) DefaultArchiveDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "Enrollsy Archive"
	}
	if demoMode {
		return filepath.Join(home, "Documents", "Enrollsy Archive Demo")
	}
	return filepath.Join(home, "Documents", "Enrollsy Archive")
}

// ChooseFolder shows a folder picker. It returns "" if cancelled.
func (s *ArchiveService) ChooseFolder(start string) (string, error) {
	d := application.Get().Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(true).
		SetTitle("Choose where to keep the archive")
	if start != "" {
		if _, err := os.Stat(start); err == nil {
			d.SetDirectory(start)
		} else if _, err := os.Stat(filepath.Dir(start)); err == nil {
			d.SetDirectory(filepath.Dir(start))
		}
	}
	return d.PromptForSingleSelection()
}

// SetupChildren lists the signed-in family's children, with the folder each
// would use in archiveDir and how many posts are already there.
func (s *ArchiveService) SetupChildren(archiveDir string) ([]SetupChild, error) {
	s.mu.Lock()
	p := s.pending
	s.mu.Unlock()
	if p == nil {
		return nil, errors.New("sign in first")
	}
	tmp := &config.Config{}
	out := []SetupChild{}
	for _, en := range p.enrollments {
		folder := tmp.AddChild(en.ID, en.FirstName, en.LastName)
		matches, _ := filepath.Glob(filepath.Join(archiveDir, archive.DataDirName, "posts", folder, "*", "*.json"))
		out = append(out, SetupChild{EnrollmentID: en.ID, FirstName: en.FirstName, LastName: en.LastName,
			Folder: folder, ExistingPosts: len(matches)})
	}
	return out, nil
}

// SetupOptions are the wizard's choices.
type SetupOptions struct {
	ArchiveDir    string   `json:"archiveDir"`
	EnrollmentIDs []string `json:"enrollmentIds"`
	WriteEXIF     bool     `json:"writeExif"`
	SaveRawJSON   bool     `json:"saveRawJson"`
	StartAtLogin  bool     `json:"startAtLogin"`
	Telemetry     bool     `json:"telemetry"`
	Theme         string   `json:"theme"`
}

// FinishSetup saves the settings and the login, for the chosen children.
func (s *ArchiveService) FinishSetup(o SetupOptions) error {
	archiveDir, enrollmentIDs := o.ArchiveDir, o.EnrollmentIDs
	s.mu.Lock()
	p := s.pending
	s.mu.Unlock()
	if p == nil {
		return errors.New("sign in first")
	}
	if len(enrollmentIDs) == 0 {
		return errors.New("choose at least one child")
	}
	abs, err := filepath.Abs(archiveDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return fmt.Errorf("can't use that folder: %w", err)
	}
	want := map[string]bool{}
	for _, id := range enrollmentIDs {
		want[id] = true
	}
	cfg := &config.Config{
		CompanyID:       p.school.ID,
		Timezone:        p.school.TimeZone,
		ArchiveDir:      abs,
		ParentAccountID: p.pid,
		SchoolName:      p.school.Name,
		SchoolSlug:      p.school.Slug,
		SchoolLogo:      p.school.LogoURL,
		AccountEmail:    p.email,
		WriteEXIF:       config.Ptr(o.WriteEXIF),
		SaveRawJSON:     o.SaveRawJSON,
		Telemetry:       config.Ptr(o.Telemetry),
	}
	if updater.IsRelease(version) {
		cfg.LastRunVersion = strings.TrimPrefix(version, "v") // no "What's new" on the first run
	}
	if o.Theme == "light" || o.Theme == "dark" {
		cfg.Theme = o.Theme
	}
	if _, err := cfg.Location(); err != nil || cfg.Timezone == "" {
		cfg.Timezone = "America/New_York"
	}
	for _, en := range p.enrollments {
		// Folder names are assigned in the same order as SetupChildren shows.
		name := cfg.FolderNameFor(en.FirstName)
		if !want[en.ID] {
			cfg.Children = append(cfg.Children, config.Child{Name: name}) // reserve the name
			continue
		}
		cfg.Children = append(cfg.Children, config.Child{Name: name, EnrollmentID: en.ID,
			FirstName: en.FirstName, LastName: en.LastName})
	}
	kept := cfg.Children[:0]
	for _, ch := range cfg.Children {
		if ch.EnrollmentID != "" {
			kept = append(kept, ch)
		}
	}
	cfg.Children = kept

	if err := creds.SetLogin(creds.Keychain, creds.Login{Email: p.email, Password: p.pw}); err != nil {
		return fmt.Errorf("couldn't save the login in the keychain: %w", err)
	}
	if err := creds.SetToken(creds.Keychain, p.token); err != nil {
		return fmt.Errorf("couldn't save the sign-in in the keychain: %w", err)
	}
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	if err := cfg.Save(path); err != nil {
		return err
	}
	_ = autostart.Set(o.StartAtLogin) // best effort; changeable in Settings
	s.mu.Lock()
	s.pending = nil
	took, foundBy := time.Since(s.setupStarted), s.schoolFoundBy
	if s.setupStarted.IsZero() {
		took = 0
	}
	s.mu.Unlock()
	s.root.Store(abs)
	go func() { // only if usage data is on (SendSetupCompleted checks)
		defer s.crashGuard("setup report")
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = s.tele.SendSetupCompleted(ctx, cfg, s.appInfo(), took, foundBy)
	}()
	return nil
}
