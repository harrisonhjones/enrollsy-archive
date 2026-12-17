package main

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"enrollsy-archive/internal/archive"
	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/creds"
	"enrollsy-archive/internal/enrollsy"
	"enrollsy-archive/internal/syncer"
)

// ArchiveService is what the frontend calls. It is a thin layer over the
// GUI-free packages in internal/.
type ArchiveService struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
}

func NewArchiveService() *ArchiveService { return &ArchiveService{} }

// Status describes the setup, for the main screen.
type Status struct {
	Configured  bool     `json:"configured"`
	ConfigPath  string   `json:"configPath"`
	ArchiveDir  string   `json:"archiveDir"`
	Children    []string `json:"children"`
	SignedIn    bool     `json:"signedIn"`
	TokenExpiry string   `json:"tokenExpiry"` // RFC 3339, "" if none
	HasLogin    bool     `json:"hasLogin"`
	Syncing     bool     `json:"syncing"`
}

// SyncProgress is sent as the "sync:progress" event while a sync runs.
type SyncProgress struct {
	Child string `json:"child"`
	Page  int    `json:"page"`
	New   int    `json:"new"`
	Line  string `json:"line,omitempty"` // a new post's one-line summary
	Done  bool   `json:"done"`           // this child is finished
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

// GetStatus reports the config and sign-in state. It makes no network calls.
func (s *ArchiveService) GetStatus() (Status, error) {
	cfg, path, err := loadConfig()
	st := Status{ConfigPath: path}
	s.mu.Lock()
	st.Syncing = s.running
	s.mu.Unlock()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return st, err
	}
	if err == nil {
		st.Configured = cfg.Validate() == nil
		st.ArchiveDir = cfg.ArchiveDir
		for _, ch := range cfg.Children {
			st.Children = append(st.Children, ch.Name)
		}
	}
	if tok, _ := creds.Token(creds.Keychain); tok != "" {
		if exp, err := enrollsy.Expiry(tok); err == nil {
			st.TokenExpiry = exp.Format(time.RFC3339)
			st.SignedIn = time.Until(exp) > time.Minute
		}
	}
	if l, _ := creds.GetLogin(creds.Keychain); l != nil {
		st.HasLogin = true
		st.SignedIn = true // a stored login can always get a fresh token
	}
	return st, nil
}

// Sync downloads new posts (all history when full), sending progress events.
func (s *ArchiveService) Sync(full bool) (*SyncResult, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil, errors.New("a sync is already running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.running, s.cancel = true, cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.running, s.cancel = false, nil
		s.mu.Unlock()
	}()

	cfg, path, err := loadConfig()
	if err != nil {
		return nil, err
	}
	c := enrollsy.New("")
	before := cfg.ParentAccountID
	tok, err := syncer.Token(ctx, creds.Keychain, c, cfg)
	if err != nil {
		return nil, err
	}
	c.Token = tok
	if cfg.ParentAccountID != before {
		_ = cfg.Save(path)
	}
	emit := func(p SyncProgress) {
		if app := application.Get(); app != nil {
			app.Event.Emit("sync:progress", p)
		}
	}
	counts := map[string]int{}
	loc, _ := cfg.Location()
	ar := &archive.Archive{Root: cfg.ArchiveDir, Loc: loc}
	res, err := syncer.Sync(ctx, c, cfg, syncer.Options{
		Full: full,
		Progress: syncer.Progress{
			Page: func(child string, page int) { emit(SyncProgress{Child: child, Page: page, New: counts[child]}) },
			NewPost: func(child string, a *archive.Activity) {
				counts[child]++
				emit(SyncProgress{Child: child, New: counts[child], Line: ar.NewItemLine(child, a)})
			},
			Done: func(child string, n, pages int) {
				emit(SyncProgress{Child: child, Page: pages, New: n, Done: true})
			},
		},
	})
	if res == nil {
		return nil, err
	}
	return &SyncResult{NewByChild: res.NewByChild, NewLines: res.NewLines}, err
}

// CancelSync stops a running sync after the current request.
func (s *ArchiveService) CancelSync() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}
