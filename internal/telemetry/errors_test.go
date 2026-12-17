package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/enrollsy"
)

func TestScrub(t *testing.T) {
	cfg := testConfig(t)
	cfg.ArchiveDir = `D:\Family\Kids Archive`
	cfg.SchoolSlug = "sunny-hill"
	cfg.Children = append(cfg.Children, config.Child{Name: "Ben", FirstName: "Ben", LastName: "Sample"})
	in := `Ava: open D:\Family\Kids Archive\Ben\2026-01\x.jpg: access denied; ` +
		`parent@example.com other@mail.org at Sunny Hill Learning Center (sunny-hill) ` +
		`GET https://gql.enrollsy.com/file/abc%2Fdef?x=1 id ckabcdefghijklmnopqrstuvwx ` +
		`token eyJhbGciOi.eyJzdWIiOi.sig 123e4567-e89b-12d3-a456-426614174000 Java C:\Users\someone\AppData`
	out := Scrub(in, cfg)
	for _, bad := range []string{"Ava", "Ben", "Sample", "Family", "parent@", "other@", "Sunny", "sunny-hill",
		"abc", "ckabc", "eyJ", "123e4567", "someone"} {
		if strings.Contains(out, bad) {
			t.Errorf("scrubbed message still contains %q:\n%s", bad, out)
		}
	}
	for _, want := range []string{"<child>: open <archive>", "<email>", "<school>", "/file/<key>", "Java", "Users\\<user>"} {
		if !strings.Contains(out, want) {
			t.Errorf("scrubbed message lacks %q:\n%s", want, out)
		}
	}
}

func TestCaptureErrorLimitsAndFormat(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
	}))
	defer srv.Close()
	s := &Sender{Host: srv.URL, Key: "phc_test", State: filepath.Join(t.TempDir(), "t.json")}
	cfg := testConfig(t)
	ctx := context.Background()
	perr := &fs.PathError{Op: "open", Path: filepath.Join(cfg.ArchiveDir, "Ava", "x.jpg"), Err: fs.ErrPermission}
	boom := fmt.Errorf("Ava: saving post: %w", perr)

	_ = s.CaptureError(ctx, cfg, App{Version: "1.0.0", Mode: "app"}, Problem{Where: "sync", Err: boom, Handled: true})
	_ = s.CaptureError(ctx, cfg, App{Version: "1.0.0", Mode: "app"}, Problem{Where: "sync", Err: boom, Handled: true}) // duplicate
	if len(bodies) != 1 {
		t.Fatalf("sent %d, want 1 (same error once a day)", len(bodies))
	}
	var ev struct {
		Event string         `json:"event"`
		Props map[string]any `json:"properties"`
	}
	_ = json.Unmarshal([]byte(bodies[0]), &ev)
	exc := ev.Props["$exception_list"].([]any)[0].(map[string]any)
	if ev.Event != "$exception" || exc["type"] != "*fs.PathError" || strings.Contains(bodies[0], "Ava") {
		t.Errorf("event: %s", bodies[0])
	}
	for i := 0; i < MaxErrorsPerDay+5; i++ {
		_ = s.CaptureError(ctx, cfg, App{}, Problem{Where: "sync", Err: fmt.Errorf("distinct problem %c", 'a'+i)})
	}
	if len(bodies) != MaxErrorsPerDay {
		t.Errorf("sent %d, want the daily cap %d", len(bodies), MaxErrorsPerDay)
	}
	cfg.Telemetry = config.Ptr(false)
	_ = s.CaptureError(ctx, cfg, App{}, Problem{Where: "x", Err: errors.New("new")})
	if len(bodies) != MaxErrorsPerDay {
		t.Error("sent while telemetry is off")
	}
}

func TestReportableAndStack(t *testing.T) {
	if Reportable(&enrollsy.AuthError{Msg: "x"}) || Reportable(context.Canceled) || Reportable(context.DeadlineExceeded) || Reportable(nil) {
		t.Error("expected problems are not reportable")
	}
	if !Reportable(errors.New("boom")) {
		t.Error("unexpected errors are reportable")
	}
	frames := ParseGoStack(string(debug.Stack()))
	if len(frames) == 0 {
		t.Fatal("no frames")
	}
	last := frames[len(frames)-1]
	if !strings.Contains(last.Function, "TestReportableAndStack") || last.Lineno == 0 || !last.InApp {
		t.Errorf("newest frame = %+v", last)
	}
}
