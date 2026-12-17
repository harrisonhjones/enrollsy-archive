package syncer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/creds"
	"enrollsy-archive/internal/enrollsy"
)

// All data here is made up.

func jwt(exp time.Time) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{}`)) + "." + enc([]byte(fmt.Sprintf(`{"exp":%d}`, exp.Unix()))) + ".s"
}

func node(i int) string {
	t := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Hour)
	return fmt.Sprintf(`{"node":{"id":"ckpost%020d","visibleCreatedAt":%q,"type":"NOTE","publicComment":"note %d"}}`,
		i, t.Format(time.RFC3339), i)
}

// server serves `total` posts, 2 per page, newest first.
func server(t *testing.T, total int, pages *atomic.Int32, logins *atomic.Int32, tok string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			OperationName string         `json:"operationName"`
			Variables     map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.OperationName == "AuthenticateParentAccount" {
			logins.Add(1)
			fmt.Fprintf(w, `{"data":{"authenticateParentAccount":{"id":null,"token":%q,"parentAccount":{"id":"parentX"}}}}`, tok)
			return
		}
		if r.Header.Get("authorization") != "Bearer "+tok {
			w.WriteHeader(401)
			return
		}
		pages.Add(1)
		start := 0
		if a, ok := req.Variables["after"].(string); ok {
			fmt.Sscan(a, &start)
		}
		var edges []string
		for i := start; i < start+2 && i < total; i++ {
			edges = append(edges, node(i))
		}
		fmt.Fprintf(w, `{"data":{"activitiesConnection":{"edges":[%s],"pageInfo":{"hasNextPage":%t,"endCursor":"%d"}}}}`,
			strings.Join(edges, ","), start+2 < total, start+2)
	}))
}

func TestTokenRenewAndSync(t *testing.T) {
	good := jwt(time.Now().Add(14 * 24 * time.Hour))
	var pages, logins atomic.Int32
	srv := server(t, 6, &pages, &logins, good)
	defer srv.Close()

	c := enrollsy.New("")
	c.GraphQL, c.Files, c.Sleep = srv.URL+"/", srv.URL+"/file/", func(time.Duration) {}
	cfg := &config.Config{CompanyID: "co1", ArchiveDir: t.TempDir(),
		Children: []config.Child{{Name: "Kid", EnrollmentID: "en1"}}}
	ctx := context.Background()

	// A token within 2 days of expiry is renewed from the stored login.
	store := creds.Memory{}
	_ = creds.SetToken(store, jwt(time.Now().Add(time.Hour)))
	_ = creds.SetLogin(store, creds.Login{Email: "a@example.com", Password: "pw"})
	tok, err := Token(ctx, store, c, cfg)
	if err != nil || tok != good || logins.Load() != 1 || cfg.ParentAccountID != "parentX" {
		t.Fatalf("renew: %v logins=%d pid=%q", err, logins.Load(), cfg.ParentAccountID)
	}
	if saved, _ := creds.Token(store); saved != good {
		t.Fatal("renewed token not stored")
	}
	// A fresh token is used as is.
	if _, err := Token(ctx, store, c, cfg); err != nil || logins.Load() != 1 {
		t.Fatalf("fresh token: %v logins=%d", err, logins.Load())
	}
	// No token and no login is an auth error.
	if _, err := Token(ctx, creds.Memory{}, c, cfg); err == nil {
		t.Fatal("want auth error")
	}

	c.Token = tok
	res, err := Sync(ctx, c, cfg, Options{})
	if err != nil || res.NewByChild["Kid"] != 6 || pages.Load() != 3 {
		t.Fatalf("first sync: %v %+v pages=%d", err, res, pages.Load())
	}
	if cfg.Children[0].LastSynced == "" || cfg.Children[0].LastError != "" {
		t.Errorf("status not recorded: %+v", cfg.Children[0])
	}
	// Incremental: one page, nothing new, stop.
	pages.Store(0)
	res, err = Sync(ctx, c, cfg, Options{})
	if err != nil || res.NewByChild["Kid"] != 0 || pages.Load() != 1 {
		t.Fatalf("incremental: %v %+v pages=%d", err, res, pages.Load())
	}
	// Full re-walks everything.
	pages.Store(0)
	if _, err := Sync(ctx, c, cfg, Options{Full: true}); err != nil || pages.Load() != 3 {
		t.Fatalf("full: %v pages=%d", err, pages.Load())
	}
	log, _ := os.ReadFile(filepath.Join(cfg.ArchiveDir, "new-items.log"))
	if n := strings.Count(string(log), "\n"); n != 6 {
		t.Errorf("new-items.log has %d lines", n)
	}
	if _, err := os.Stat(filepath.Join(cfg.ArchiveDir, "Kid", "timeline.md")); err != nil {
		t.Error(err)
	}
}
