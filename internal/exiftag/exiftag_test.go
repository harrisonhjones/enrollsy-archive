package exiftag

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A made-up photo with no EXIF, like the ones Enrollsy serves.
func testJPEG(t *testing.T) string {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for x := 0; x < 40; x++ {
		img.Set(x, x%30, color.RGBA{200, 100, 50, 255})
	}
	p := filepath.Join(t.TempDir(), "p.jpeg")
	f, _ := os.Create(p)
	if err := jpeg.Encode(f, img, nil); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

func TestApplyAndRead(t *testing.T) {
	p := testJPEG(t)
	mtime := time.Date(2025, 3, 4, 9, 5, 9, 0, time.UTC)
	_ = os.Chtimes(p, mtime, mtime)
	m := Meta{
		Author:   "Ann Teacher",
		Caption:  "Painting today! 🎨",
		Comment:  "Painting today! 🎨\nClass: Otters",
		Keywords: []string{"Kid", "Otters"},
		Taken:    time.Date(2025, 3, 4, 9, 5, 9, 0, time.Local),
	}
	if err := Apply(p, m); err != nil {
		t.Fatal(err)
	}
	// Applying twice must be harmless.
	if err := Apply(p, m); err != nil {
		t.Fatal(err)
	}
	got, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"Artist": "Ann Teacher", "XPAuthor": "Ann Teacher",
		"XPComment": m.Comment, "UserComment": m.Comment, "XPKeywords": "Kid;Otters",
		"DateTimeOriginal": "2025:03:04 09:05:09",
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	if _, err := jpeg.Decode(mustOpen(t, p)); err != nil {
		t.Errorf("image no longer decodes: %v", err)
	}
	if st, _ := os.Stat(p); !st.ModTime().Equal(mtime) {
		t.Errorf("mtime changed to %v", st.ModTime())
	}
}

func TestKeepsExistingDateTaken(t *testing.T) {
	p := testJPEG(t)
	if err := Apply(p, Meta{Taken: time.Date(2020, 1, 1, 8, 0, 0, 0, time.Local)}); err != nil {
		t.Fatal(err)
	}
	if err := Apply(p, Meta{Author: "X", Taken: time.Date(2025, 1, 1, 8, 0, 0, 0, time.Local)}); err != nil {
		t.Fatal(err)
	}
	got, _ := Read(p)
	if got["DateTimeOriginal"] != "2020:01:01 08:00:00" {
		t.Errorf("date taken overwritten: %q", got["DateTimeOriginal"])
	}
}

func mustOpen(t *testing.T, p string) *os.File {
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}
