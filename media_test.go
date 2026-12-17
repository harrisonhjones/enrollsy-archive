package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMediaHandlerStaysInArchive(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "archive")
	_ = os.MkdirAll(filepath.Join(root, "Kid", "2025-01"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "Kid", "2025-01", "a b.jpg"), []byte("img"), 0o644)
	_ = os.MkdirAll(filepath.Join(root, ".enrollsy-archive", "posts"), 0o755)
	_ = os.WriteFile(filepath.Join(root, ".enrollsy-archive", "posts", "p.json"), []byte("{}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("no"), 0o644)

	s := &ArchiveService{}
	s.root.Store(root)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	h := s.mediaHandler(next)
	for path, want := range map[string]int{
		"/media/Kid/2025-01/a%20b.jpg":          200,
		"/media/../secret.txt":                  404,
		"/media/Kid/..%2F..%2Fsecret.txt":       404,
		"/media/C:%5Cwindows%5Cwin.ini":         404,
		"/media/Kid":                            404,
		"/media/.enrollsy-archive/posts/p.json": 404,
		"/media/.ENROLLSY-Archive/posts/p.json": 404,
		"/index.html":                           299,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != want {
			t.Errorf("%s: got %d want %d", path, rec.Code, want)
		}
	}
}

func TestOpenableExts(t *testing.T) {
	for ext, want := range map[string]bool{".jpg": true, ".pdf": true, ".docx": true, ".exe": false, ".bat": false, ".lnk": false, "": false} {
		if openableExts[ext] != want {
			t.Errorf("%q: got %v want %v", ext, openableExts[ext], want)
		}
	}
}
