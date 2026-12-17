package archive

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"enrollsy-archive/internal/exiftag"
)

// Reconcile brings a child's files in line with the VisibleJSON setting. When
// it is off, the visible JSON copies next to the media are removed (only
// those the hidden store also has; the rest are left alone). When it is on,
// visible copies missing from the media folders are written from the store.
// It returns how many files it removed or wrote.
func (ar *Archive) Reconcile(child string) (int, error) {
	n := 0
	if !ar.VisibleJSON {
		visible, err := filepath.Glob(filepath.Join(ar.ChildDir(child), "*", "*.json"))
		if err != nil {
			return 0, err
		}
		for _, v := range visible {
			stored := filepath.Join(ar.StoreDir(child), filepath.Base(filepath.Dir(v)), filepath.Base(v))
			if _, err := os.Stat(stored); err != nil {
				continue // no stored copy: keep the visible one
			}
			if err := os.Remove(v); err != nil {
				return n, err
			}
			n++
		}
		return n, nil
	}
	stored, err := filepath.Glob(filepath.Join(ar.StoreDir(child), "*", "*.json"))
	if err != nil {
		return 0, err
	}
	for _, sp := range stored {
		month := filepath.Base(filepath.Dir(sp))
		v := filepath.Join(ar.ChildDir(child), month, filepath.Base(sp))
		if _, err := os.Stat(v); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(filepath.Dir(v), 0o755); err != nil {
				return n, err
			}
			if err := copyFile(sp, v); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	return os.Chtimes(dst, st.ModTime(), st.ModTime())
}

// state is small bookkeeping kept in the hidden data folder.
type state struct {
	ExifTagged map[string]bool `json:"exif_tagged"` // children whose existing photos were tagged
}

func (ar *Archive) statePath() string { return filepath.Join(ar.Root, DataDirName, "state.json") }

func (ar *Archive) loadState() state {
	var st state
	if b, err := os.ReadFile(ar.statePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.ExifTagged == nil {
		st.ExifTagged = map[string]bool{}
	}
	return st
}

func (ar *Archive) saveState(st state) error {
	if err := ar.ensureStore(filepath.Dir(ar.statePath())); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	return os.WriteFile(ar.statePath(), b, 0o644)
}

// NeedsExifBackfill reports whether a child's existing photos still need tags.
func (ar *Archive) NeedsExifBackfill(child string) bool {
	return ar.WriteEXIF && !ar.loadState().ExifTagged[child]
}

// TagExisting writes EXIF into every archived JPEG of a child, once. progress
// (may be nil) is called with done and total. Photos that fail are skipped
// and counted; the first error is returned.
func (ar *Archive) TagExisting(child string, progress func(done, total int)) (tagged int, err error) {
	posts, err := ar.Posts(child)
	if err != nil {
		return 0, err
	}
	type job struct {
		path string
		a    *Activity
	}
	var jobs []job
	for _, e := range posts {
		month := filepath.Base(filepath.Dir(e.path))
		stem := strings.TrimSuffix(filepath.Base(e.path), ".json")
		for _, f := range e.a.Files() {
			p := filepath.Join(ar.ChildDir(child), month, stem+f.Suffix+Ext(f.Key))
			if exiftag.IsJPEG(p) {
				if _, err := os.Stat(p); err == nil {
					jobs = append(jobs, job{p, e.a})
				}
			}
		}
	}
	var errs []error
	last := time.Now()
	for i, j := range jobs {
		if e := exiftag.Apply(j.path, ar.ExifMeta(child, j.a)); e != nil {
			if len(errs) < 3 {
				errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(j.path), e))
			}
		} else {
			tagged++
		}
		if progress != nil && (time.Since(last) > 200*time.Millisecond || i == len(jobs)-1) {
			progress(i+1, len(jobs))
			last = time.Now()
		}
	}
	st := ar.loadState()
	st.ExifTagged[child] = true
	if serr := ar.saveState(st); serr != nil {
		errs = append(errs, serr)
	}
	return tagged, errors.Join(errs...)
}

// ForgetExifTagged makes the next sync tag a child's existing photos again.
// It is called while EXIF writing is off, so turning it back on tags the
// photos that arrived in the meantime too.
func (ar *Archive) ForgetExifTagged(child string) error {
	st := ar.loadState()
	if !st.ExifTagged[child] {
		return nil
	}
	delete(st.ExifTagged, child)
	return ar.saveState(st)
}
