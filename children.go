package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"enrollsy-archive/internal/archive"
	"enrollsy-archive/internal/config"
)

// ChildCard is one card on the children screen.
type ChildCard struct {
	Name       string        `json:"name"` // folder name; the ID the app uses
	FirstName  string        `json:"firstName"`
	LastName   string        `json:"lastName"`
	LastSynced string        `json:"lastSynced"`
	LastError  string        `json:"lastError"`
	Stats      archive.Stats `json:"stats"`
}

// PostPage is one slice of a child's feed.
type PostPage struct {
	Total int                   `json:"total"`
	Posts []archive.PostSummary `json:"posts"`
}

func (s *ArchiveService) summaries(cfg *config.Config, child string) ([]archive.PostSummary, error) {
	s.mu.Lock()
	cached, ok := s.posts[child]
	s.mu.Unlock()
	if ok {
		return cached, nil
	}
	loc, _ := cfg.Location()
	posts, err := (&archive.Archive{Root: cfg.ArchiveDir, Loc: loc}).Summaries(child)
	if err == nil && len(posts) == 0 {
		posts = []archive.PostSummary{}
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if !s.running {
		s.posts[child] = posts
	}
	s.mu.Unlock()
	return posts, nil
}

// ListChildren returns a card for every child being archived.
func (s *ArchiveService) ListChildren() ([]ChildCard, error) {
	cfg, _, err := configured()
	if err != nil {
		return nil, err
	}
	cards := []ChildCard{}
	for _, ch := range cfg.Children {
		posts, err := s.summaries(cfg, ch.Name)
		if err != nil {
			return nil, err
		}
		first := ch.FirstName
		if first == "" {
			first = ch.Name
		}
		cards = append(cards, ChildCard{Name: ch.Name, FirstName: first, LastName: ch.LastName,
			LastSynced: ch.LastSynced, LastError: ch.LastError, Stats: archive.StatsOf(posts)})
	}
	return cards, nil
}

// ChildPosts returns posts of a child, newest first. category is "" for all,
// or photo, video, note or activity.
func (s *ArchiveService) ChildPosts(child, category string, offset, limit int) (*PostPage, error) {
	cfg, _, err := configured()
	if err != nil {
		return nil, err
	}
	if findChild(cfg, child) == nil {
		return nil, errors.New("no such child")
	}
	posts, err := s.summaries(cfg, child)
	if err != nil {
		return nil, err
	}
	var sel []archive.PostSummary
	if category == "" {
		sel = posts
	} else {
		for _, p := range posts {
			if p.Category == category {
				sel = append(sel, p)
			}
		}
	}
	page := &PostPage{Total: len(sel), Posts: []archive.PostSummary{}}
	if offset < 0 {
		offset = 0
	}
	if offset < len(sel) {
		end := len(sel)
		if limit > 0 && offset+limit < end {
			end = offset + limit
		}
		page.Posts = sel[offset:end]
	}
	return page, nil
}

// mediaPath turns a slash path from the feed into a file path inside the
// archive folder; ok is false for anything that would leave it.
func (s *ArchiveService) mediaPath(rel string) (string, bool) {
	root, _ := s.root.Load().(string)
	if root == "" || rel == "" || strings.Contains(rel, "..") || strings.ContainsAny(rel, `\:`) ||
		strings.HasPrefix(rel, "/") || hasDataDirPrefix(rel) {
		return "", false
	}
	p := filepath.Join(root, filepath.FromSlash(rel))
	if !strings.HasPrefix(p, filepath.Clean(root)+string(filepath.Separator)) {
		return "", false
	}
	return p, true
}

// hasDataDirPrefix reports whether rel starts in the hidden data folder. The
// comparison ignores case because Windows and macOS file systems do.
func hasDataDirPrefix(rel string) bool {
	first, _, _ := strings.Cut(rel, "/")
	return strings.EqualFold(first, archive.DataDirName)
}

// mediaHandler serves archived files at /media/<child>/<month>/<file>, only
// from inside the archive folder.
func (s *ArchiveService) mediaHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel, ok := strings.CutPrefix(r.URL.Path, "/media/")
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		p, ok := s.mediaPath(rel)
		if !ok {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=86400")
		http.ServeContent(w, r, st.Name(), st.ModTime(), f)
	})
}
