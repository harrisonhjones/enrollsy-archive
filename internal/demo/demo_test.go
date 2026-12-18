package demo_test

import (
	"bytes"
	"context"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/demo"
	"enrollsy-archive/internal/enrollsy"
	"enrollsy-archive/internal/syncer"
)

// The app's own client and syncer work against the demo server end to end.
func TestDemoSync(t *testing.T) {
	srv := httptest.NewServer(demo.New(time.Now))
	defer srv.Close()
	c := enrollsy.New("")
	c.GraphQL, c.Files, c.Sleep = srv.URL+"/", srv.URL+"/file/", func(time.Duration) {}
	ctx := context.Background()

	sc, err := c.SchoolBySlug(ctx, "anything")
	if err != nil || sc.Name != demo.SchoolName || !strings.HasPrefix(sc.LogoURL, "data:image/png;base64,") {
		t.Fatalf("school: %+v %v", sc, err)
	}
	if _, _, err := c.Login(ctx, sc.ID, "demo@example.com", ""); err == nil {
		t.Error("empty password accepted")
	}
	pid, tok, err := c.Login(ctx, sc.ID, "demo@example.com", "anything")
	if err != nil || pid != demo.ParentID || tok == "" {
		t.Fatalf("login: %q %v", pid, err)
	}
	if _, err := enrollsy.Expiry(tok); err != nil {
		t.Errorf("token expiry: %v", err)
	}
	ens, err := c.Enrollments(ctx, pid, sc.ID)
	if err != nil || len(ens) != 3 {
		t.Fatalf("enrollments: %v %v", ens, err)
	}

	cfg := &config.Config{CompanyID: sc.ID, Timezone: sc.TimeZone, ArchiveDir: t.TempDir(),
		Children: []config.Child{{Name: ens[0].FirstName, EnrollmentID: ens[0].ID}}}
	res, err := syncer.Sync(ctx, c, cfg, syncer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if n := res.NewByChild[ens[0].FirstName]; n < 200 {
		t.Errorf("first sync found %d posts", n)
	}
	photos, _ := filepath.Glob(filepath.Join(cfg.ArchiveDir, ens[0].FirstName, "*", "*.jpg"))
	if len(photos) < 20 {
		t.Fatalf("%d photos downloaded", len(photos))
	}
	b, _ := os.ReadFile(photos[0])
	if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
		t.Errorf("photo isn't a JPEG: %v", err)
	}
	// Checking again finds a new photo or two.
	res, err = syncer.Sync(ctx, c, cfg, syncer.Options{})
	if n := res.NewByChild[ens[0].FirstName]; err != nil || n < 1 || n > 2 {
		t.Errorf("second sync: %d new, %v", n, err)
	}
}
