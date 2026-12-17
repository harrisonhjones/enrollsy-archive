package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"enrollsy-archive/internal/archive"
	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/creds"
	"enrollsy-archive/internal/enrollsy"
	"enrollsy-archive/internal/syncer"
	"enrollsy-archive/internal/telemetry"
	"enrollsy-archive/internal/updater"
)

// ArchiveService is what the frontend calls. It is a thin layer over the
// GUI-free packages in internal/.
type ArchiveService struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	pending *pendingSetup                    // between sign-in and finishing setup
	posts   map[string][]archive.PostSummary // per child folder; cleared after a sync
	update  UpdateState

	lastAttempt time.Time // last scheduled sync attempt, for the retry delay
	failStreak  int       // scheduled syncs that failed in a row; 0 after one that worked

	root     atomic.Value // string: archive folder, for the media handler
	quitting atomic.Bool  // the window may close for real

	notifier *notifications.NotificationService
	updates  *updater.Checker
	history  *updater.History
	tele     *telemetry.Sender
	launched string // "sign-in" or "user", for the usage report

	windowVisible   func() bool // set by main; used to restart only when nobody is looking
	notifiedVersion string      // update version already announced
	lastFeedback    time.Time   // when feedback was last sent
	setupStarted    time.Time   // first school lookup in setup
	schoolFoundBy   string      // "link" or "name", for setup_completed
}

func NewArchiveService(n *notifications.NotificationService) *ArchiveService {
	s := &ArchiveService{
		posts:    map[string][]archive.PostSummary{},
		notifier: n,
		updates:  &updater.Checker{Repo: updateRepo, Current: version},
		history:  &updater.History{Repo: updateRepo},
		tele:     telemetry.Default(),
		launched: "user",
	}
	s.root.Store("")
	if cfg, _, err := loadConfig(); err == nil {
		s.root.Store(cfg.ArchiveDir)
	}
	return s
}

// Status is the app-wide state: setup done, who is signed in, where.
type Status struct {
	Configured bool   `json:"configured"`
	Email      string `json:"email"`
	SchoolName string `json:"schoolName"`
	SchoolLogo string `json:"schoolLogo"`
	ArchiveDir string `json:"archiveDir"`
	// ArchiveDirShort is ArchiveDir with the home folder shown as ~.
	ArchiveDirShort string `json:"archiveDirShort"`
	Syncing         bool   `json:"syncing"`
	Theme           string `json:"theme"` // system, light or dark
	Version         string `json:"version"`
}

// SyncProgress is sent as the "sync:progress" event while a sync runs.
type SyncProgress struct {
	Child string `json:"child"`
	Page  int    `json:"page"`
	New   int    `json:"new"`
	Line  string `json:"line,omitempty"` // a new post's one-line summary
	Done  bool   `json:"done"`           // this child is finished
	Error string `json:"error,omitempty"`
	Note  string `json:"note,omitempty"` // maintenance message, e.g. adding photo details
}

// SyncResult summarises a finished sync.
type SyncResult struct {
	NewByChild map[string]int `json:"newByChild"`
	NewLines   []string       `json:"newLines"`
}

func loadConfig() (*config.Config, string, error) {
	path, err := config.DefaultPath()
	if err != nil {
		return nil, "", err
	}
	cfg, err := config.Load(path)
	return cfg, path, err
}

// configured loads the config and fails unless setup is complete.
func configured() (*config.Config, string, error) {
	cfg, path, err := loadConfig()
	if errors.Is(err, os.ErrNotExist) {
		return nil, path, errors.New("the app isn't set up yet")
	}
	if err != nil {
		return nil, path, err
	}
	return cfg, path, cfg.Validate()
}

// netCtx is a context for one short exchange with Enrollsy: 90 seconds.
func netCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 90*time.Second)
}

// cfgMu serialises writes to the settings file. A sync can run for minutes
// while the user changes settings, so every writer re-reads the file, changes
// what it owns and saves, all under this lock.
var cfgMu sync.Mutex

// updateConfig loads the settings file, applies f and saves it. It fails with
// an error satisfying errors.Is(err, os.ErrNotExist) when there is no file
// (not set up, or signed out), and saves nothing if f fails.
func updateConfig(f func(*config.Config) error) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	if err := f(cfg); err != nil {
		return err
	}
	return cfg.Save(path)
}

// GetStatus reports setup and sign-in state.
func (s *ArchiveService) GetStatus() (Status, error) {
	s.mu.Lock()
	st := Status{Syncing: s.running, Theme: "system", Version: version}
	s.mu.Unlock()
	cfg, _, err := loadConfig()
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if cfg.Theme != "" {
		st.Theme = cfg.Theme
	}
	login, _ := creds.GetLogin(creds.Keychain)
	tok, _ := creds.Token(creds.Keychain)
	st.Configured = cfg.Validate() == nil && (login != nil || tok != "")
	if !st.Configured {
		return st, nil
	}
	s.root.Store(cfg.ArchiveDir)
	st.Email, st.SchoolName, st.SchoolLogo, st.ArchiveDir = cfg.AccountEmail, cfg.SchoolName, cfg.SchoolLogo, cfg.ArchiveDir
	st.ArchiveDirShort = homeShort(cfg.ArchiveDir)
	return st, nil
}

// client returns a signed-in client, renewing the token if needed.
func client(ctx context.Context, cfg *config.Config) (*enrollsy.Client, error) {
	c := enrollsy.New("")
	before := cfg.ParentAccountID
	tok, err := syncer.Token(ctx, creds.Keychain, c, cfg)
	if err != nil {
		return nil, err
	}
	c.Token = tok
	if cfg.ParentAccountID != before {
		pid := cfg.ParentAccountID
		_ = updateConfig(func(c *config.Config) error { c.ParentAccountID = pid; return nil })
	}
	return c, nil
}

// Sync downloads new posts (all history when full), sending progress events.
func (s *ArchiveService) Sync(full bool) (*SyncResult, error) {
	return s.runSync(full, false)
}

func (s *ArchiveService) runSync(full, auto bool) (res *SyncResult, err error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil, errors.New("a sync is already running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.running, s.cancel = true, cancel
	s.mu.Unlock()
	s.emit("sync:state", SyncState{Running: true, Auto: auto})
	photos, videos := map[string]int{}, map[string]int{}
	newPosts := 0
	defer func() {
		cancel()
		s.mu.Lock()
		s.running, s.cancel = false, nil
		s.posts = map[string][]archive.PostSummary{}
		if ctx.Err() == nil || err == nil {
			s.tele.RecordSync(err)
			s.reportError("sync", err)
		}
		switch {
		case err == nil:
			s.failStreak = 0
		case auto && ctx.Err() == nil:
			s.failStreak++
		}
		s.mu.Unlock()
		st := SyncState{Auto: auto, NewPosts: newPosts}
		for _, n := range photos {
			st.NewPhotos += n
		}
		for _, n := range videos {
			st.NewPhotos += n
		}
		if err != nil && ctx.Err() == nil {
			st.Error = err.Error()
		}
		s.emit("sync:state", st)
	}()

	cfg, _, err := configured()
	if err != nil {
		return nil, err
	}
	c, err := client(ctx, cfg)
	if err != nil {
		return nil, err
	}
	emit := func(p SyncProgress) { s.emit("sync:progress", p) }
	counts := map[string]int{}
	ar := syncer.ArchiveFor(cfg)
	out, err := syncer.Sync(ctx, c, cfg, syncer.Options{
		Full: full,
		Progress: syncer.Progress{
			Note: func(child, msg string) { emit(SyncProgress{Child: child, Note: msg}) },
			Page: func(child string, page int) { emit(SyncProgress{Child: child, Page: page, New: counts[child]}) },
			NewPost: func(child string, a *archive.Activity) {
				counts[child]++
				newPosts++
				for _, f := range a.Files() {
					ext := archive.Ext(f.Key)
					switch {
					case archive.IsVideo(ext):
						videos[child]++
					case archive.IsPhotoOrVideo(ext):
						photos[child]++
					}
				}
				emit(SyncProgress{Child: child, New: counts[child], Line: ar.NewItemLine(child, a)})
			},
			Done: func(child string, n, pages int) {
				p := SyncProgress{Child: child, Page: pages, New: n, Done: true}
				if ch := findChild(cfg, child); ch != nil {
					p.Error = ch.LastError
				}
				emit(p)
			},
		},
	})
	// Record the sync times without touching settings changed during the
	// sync. If the user signed out meanwhile there is no file to update.
	_ = updateConfig(func(c *config.Config) error { c.MergeSyncResult(cfg); return nil })
	s.notifyNew(cfg, photos, videos)
	if out == nil {
		return nil, err
	}
	return &SyncResult{NewByChild: out.NewByChild, NewLines: out.NewLines}, err
}

// CancelSync stops a running sync after the current request.
func (s *ArchiveService) CancelSync() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

// Logout forgets the sign-in and the settings. The archive folder and
// everything in it is left alone.
func (s *ArchiveService) Logout() error {
	s.CancelSync()
	s.waitForSync(10 * time.Second)
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.pending = nil
	s.posts = map[string][]archive.PostSummary{}
	s.mu.Unlock()
	s.root.Store("")
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return errors.Join(creds.Clear(creds.Keychain), config.Remove(path))
}

// waitForSync waits up to max for a running sync to finish.
func (s *ArchiveService) waitForSync(max time.Duration) {
	for deadline := time.Now().Add(max); s.isRunning() && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
}

// OpenFolder opens the archive folder (or a child's folder) in the file manager.
func (s *ArchiveService) OpenFolder(child string) error {
	cfg, _, err := configured()
	if err != nil {
		return err
	}
	dir := cfg.ArchiveDir
	if child != "" {
		if c := findChild(cfg, child); c != nil {
			dir = (&archive.Archive{Root: cfg.ArchiveDir}).ChildDir(c.Name)
		}
	}
	return application.Get().Env.OpenFileManager(dir, false)
}

func findChild(cfg *config.Config, name string) *config.Child {
	for i := range cfg.Children {
		if cfg.Children[i].Name == name {
			return &cfg.Children[i]
		}
	}
	return nil
}

// openableExts are the file types OpenMedia hands to the default app. Anything
// else (an attachment could be a program or a script) is only revealed in the
// file manager.
var openableExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".heic": true,
	".mp4": true, ".mov": true, ".m4v": true, ".webm": true, ".avi": true, ".3gp": true,
	".pdf": true, ".txt": true, ".rtf": true, ".csv": true,
	".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
}

// OpenMedia opens an archived file (a path from the feed) in its default app
// when it is a photo, video or common document, and otherwise shows it in the
// file manager.
func (s *ArchiveService) OpenMedia(rel string) error {
	p, ok := s.mediaPath(rel)
	if !ok {
		return errors.New("that file isn't in the archive")
	}
	if _, err := os.Stat(p); err != nil {
		return errors.New("that file is missing from the archive folder")
	}
	if !openableExts[strings.ToLower(filepath.Ext(p))] {
		return application.Get().Env.OpenFileManager(p, true)
	}
	return application.Get().Browser.OpenFile(p)
}

// ShowMedia opens the file manager at an archived file, with it selected.
func (s *ArchiveService) ShowMedia(rel string) error {
	p, ok := s.mediaPath(rel)
	if !ok {
		return errors.New("that file isn't in the archive")
	}
	if _, err := os.Stat(p); err != nil {
		return errors.New("that file is missing from the archive folder")
	}
	return application.Get().Env.OpenFileManager(p, true)
}
