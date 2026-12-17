package archive

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"enrollsy-archive/internal/exiftag"
)

// Downloader fetches a file key to dest unless dest exists.
type Downloader interface {
	Download(ctx context.Context, key, dest string, when time.Time) (bool, error)
}

// Archive is one archive folder.
//
// Each post's full JSON lives in a hidden store, <root>/.enrollsy-archive/
// posts/<Child>/<YYYY-MM>/<base>.json, which is how the app knows what it
// has. Media files and timeline.md sit in <root>/<Child>/. A visible copy of
// the JSON next to the media is optional (VisibleJSON).
type Archive struct {
	Root        string
	Loc         *time.Location
	VisibleJSON bool // also write <Child>/<YYYY-MM>/<base>.json
	WriteEXIF   bool // tag downloaded JPEGs with author, caption and class
}

// DataDirName is the hidden folder in the archive root that holds post data.
const DataDirName = ".enrollsy-archive"

// ChildDir is the folder for a child.
func (ar *Archive) ChildDir(child string) string { return filepath.Join(ar.Root, child) }

// StoreDir is where a child's post JSON is kept.
func (ar *Archive) StoreDir(child string) string {
	return filepath.Join(ar.Root, DataDirName, "posts", child)
}

func writeJSON(path string, raw []byte) error {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// ensureStore creates the hidden data folder (hidden on Windows too).
func (ar *Archive) ensureStore(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	hide(filepath.Join(ar.Root, DataDirName))
	return nil
}

// Save writes a post's files and JSON. It reports whether the post was new
// (not in the store yet). Files are fetched first, so a post only counts as
// archived once everything is on disk.
func (ar *Archive) Save(ctx context.Context, dl Downloader, child string, raw json.RawMessage) (*Activity, bool, error) {
	a, err := Parse(raw)
	if err != nil {
		return nil, false, err
	}
	t := a.Time(ar.Loc)
	month := t.Format("2006-01")
	monthDir := filepath.Join(ar.ChildDir(child), month)
	storeDir := filepath.Join(ar.StoreDir(child), month)
	if err := os.MkdirAll(monthDir, 0o755); err != nil {
		return nil, false, err
	}
	if err := ar.ensureStore(storeDir); err != nil {
		return nil, false, err
	}
	base := a.BaseName(ar.Loc)
	stored := filepath.Join(storeDir, base+".json")
	_, statErr := os.Stat(stored)
	isNew := os.IsNotExist(statErr)
	for _, f := range a.Files() {
		dest := filepath.Join(monthDir, base+f.Suffix+Ext(f.Key))
		got, err := dl.Download(ctx, f.Key, dest, t)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", filepath.Base(dest), err)
		}
		if got && ar.WriteEXIF && exiftag.IsJPEG(dest) {
			// Photo details are a bonus: if they can't be written, keep the
			// downloaded photo and the post as they are.
			_ = exiftag.Apply(dest, ar.ExifMeta(child, a))
		}
	}
	if err := writeJSON(stored, raw); err != nil {
		return nil, false, err
	}
	if ar.VisibleJSON {
		if err := writeJSON(filepath.Join(monthDir, base+".json"), raw); err != nil {
			return nil, false, err
		}
	}
	return a, isNew, nil
}

// ExifMeta is what gets written into a post's photos.
func (ar *Archive) ExifMeta(child string, a *Activity) exiftag.Meta {
	m := exiftag.Meta{Caption: strings.TrimSpace(a.PublicComment), Taken: a.Time(ar.Loc), Keywords: []string{child}}
	if who := a.Author(); who != nil {
		m.Author = strings.Join(nonEmpty(who.FirstName, who.LastName), " ")
	}
	parts := nonEmpty(m.Caption)
	if a.Class != nil && a.Class.Name != "" {
		parts = append(parts, "Class: "+a.Class.Name)
		m.Keywords = append(m.Keywords, a.Class.Name)
	}
	if m.Author != "" {
		parts = append(parts, "Posted by "+m.Author)
	}
	m.Comment = strings.Join(parts, "\n")
	return m
}

// LogNew appends lines to new-items.log, each stamped with now.
func (ar *Archive) LogNew(now time.Time, lines []string) error {
	if len(lines) == 0 {
		return nil
	}
	if err := os.MkdirAll(ar.Root, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(ar.Root, "new-items.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	stamp := now.In(ar.Loc).Format("2006-01-02 15:04")
	for _, l := range lines {
		if _, err := fmt.Fprintf(f, "[%s] %s\n", stamp, l); err != nil {
			f.Close()
			return err
		}
	}
	return f.Close()
}

// NewItemLine is the new-items.log line for a post.
func (ar *Archive) NewItemLine(child string, a *Activity) string {
	s := fmt.Sprintf("%s: %s %s", child, a.Time(ar.Loc).Format("2006-01-02 15:04"), a.Label())
	if a.PublicComment != "" {
		s += ": " + firstRunes(strings.TrimSpace(a.PublicComment), 80)
	}
	return s
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

var imageExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".heic": true}

type entry struct {
	path string
	a    *Activity
}

// Posts loads every archived post of a child, newest first.
func (ar *Archive) Posts(child string) ([]entry, error) {
	paths, err := filepath.Glob(filepath.Join(ar.StoreDir(child), "*", "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var out []entry
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		a, err := Parse(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		out = append(out, entry{p, a})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].a.VisibleCreatedAt > out[j].a.VisibleCreatedAt })
	return out, nil
}

// WriteTimeline regenerates <child>/timeline.md from the archived JSON.
func (ar *Archive) WriteTimeline(child string) error {
	md, err := ar.RenderTimeline(child)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(ar.ChildDir(child), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(ar.ChildDir(child), "timeline.md"), []byte(md), 0o644)
}

// RenderTimeline builds the timeline.md text for a child.
func (ar *Archive) RenderTimeline(child string) (string, error) {
	posts, err := ar.Posts(child)
	if err != nil {
		return "", err
	}
	out := []string{
		fmt.Sprintf("# %s: Enrollsy timeline", child), "",
		fmt.Sprintf("%d posts. Regenerated by enrollsy-archive; don't edit by hand.", len(posts)), "",
	}
	for _, e := range posts {
		a := e.a
		t := a.Time(ar.Loc)
		var parts []string
		if who := a.Author(); who != nil {
			if by := strings.TrimSpace(strings.Join(nonEmpty(who.FirstName, who.LastName), " ")); by != "" {
				parts = append(parts, by)
			}
		}
		if a.Class != nil && a.Class.Name != "" {
			parts = append(parts, a.Class.Name)
		}
		head := fmt.Sprintf("## %s: %s", t.Format("2006-01-02 Mon 03:04 PM"), a.Label())
		if len(parts) > 0 {
			head += " (" + strings.Join(parts, ", ") + ")"
		}
		out = append(out, head)
		if a.PublicComment != "" {
			out = append(out, "", strings.TrimSpace(a.PublicComment))
		}
		if cf := a.CustomFieldLines(); len(cf) > 0 {
			out = append(out, "")
			out = append(out, cf...)
		}
		month := filepath.Base(filepath.Dir(e.path))
		stem := strings.TrimSuffix(filepath.Base(e.path), ".json")
		for _, f := range a.Files() {
			name := stem + f.Suffix + Ext(f.Key)
			embed := ""
			if imageExts[Ext(f.Key)] {
				embed = "!"
			}
			out = append(out, "", fmt.Sprintf("%s[%s](<%s/%s>)", embed, name, month, name))
		}
		out = append(out, "")
	}
	return strings.Join(out, "\n"), nil
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}
