package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/enrollsy"
)

func testConfig(t *testing.T) *config.Config {
	return &config.Config{
		CompanyID: "cschool0000000000000000000", Timezone: "America/Chicago", ArchiveDir: t.TempDir(),
		AccountEmail: "parent@example.com", SchoolName: "Sunny Hill Learning Center",
		Children: []config.Child{{Name: "Ava", EnrollmentID: "cenroll000000000000000000", FirstName: "Ava", LastName: "Example"}},
	}
}

func TestSendAndThrottle(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/i/v0/e/" {
			t.Errorf("path %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
	}))
	defer srv.Close()
	s := &Sender{Host: srv.URL, Key: "phc_test", State: filepath.Join(t.TempDir(), "telemetry.json")}
	cfg := testConfig(t)
	s.RecordSync(nil)
	s.RecordSync(&enrollsy.AuthError{Msg: "expired"})
	s.RecordSync(context.Canceled) // not counted

	if err := s.SendIfDue(context.Background(), cfg, App{Version: "1.0.0", Mode: "app", LaunchedBy: "user"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SendIfDue(context.Background(), cfg, App{Version: "1.0.0", Mode: "app"}); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 1 {
		t.Fatalf("sent %d reports, want 1 (daily throttle)", len(bodies))
	}
	var got struct {
		Key   string         `json:"api_key"`
		ID    string         `json:"distinct_id"`
		Props map[string]any `json:"properties"`
	}
	if err := json.Unmarshal([]byte(bodies[0]), &got); err != nil {
		t.Fatal(err)
	}
	if got.Key != "phc_test" || len(got.ID) != 32 {
		t.Errorf("key %q id %q", got.Key, got.ID)
	}
	if got.Props["syncs_ok"] != 1.0 || got.Props["syncs_failed"] != 1.0 || got.Props["last_error_kind"] != "sign_in" {
		t.Errorf("sync health: %v", got.Props)
	}
	if got.Props["school_timezone"] != "America/Chicago" {
		t.Errorf("school_timezone = %v", got.Props["school_timezone"])
	}
	if got.Props["school_id"] != cfg.CompanyID || got.Props["children"] != "1" || got.Props["posts"] != "0" {
		t.Errorf("props: %v", got.Props)
	}
	// Nothing that identifies the family.
	for _, bad := range []string{"parent@example.com", "Sunny Hill", "Ava", "Example", "cenroll"} {
		if strings.Contains(bodies[0], bad) {
			t.Errorf("report contains %q", bad)
		}
	}
	// Counters reset after sending.
	st := load(s.State)
	if st.SyncsOK != 0 || st.SyncsFailed != 0 || st.LastSent.IsZero() || st.InstallID != got.ID {
		t.Errorf("state after send: %+v", st)
	}
}

func TestOffOrNoKeySendsNothing(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer srv.Close()
	cfg := testConfig(t)
	cfg.Telemetry = config.Ptr(false)
	s := &Sender{Host: srv.URL, Key: "phc_test", State: filepath.Join(t.TempDir(), "t.json")}
	_ = s.SendIfDue(context.Background(), cfg, App{})
	cfg.Telemetry = nil
	s.Key = ""
	_ = s.SendIfDue(context.Background(), cfg, App{})
	if called {
		t.Error("sent a report while off or without a key")
	}
}

func TestBuckets(t *testing.T) {
	for n, want := range map[int]string{0: "0", 5: "1-99", 100: "100-999", 4999: "1000-4999", 5000: "5000-19999", 50000: "20000+"} {
		if got := sizeBucket(n); got != want {
			t.Errorf("sizeBucket(%d) = %s, want %s", n, got, want)
		}
	}
	if childBucket(7) != "4+" || childBucket(2) != "2" {
		t.Error("childBucket")
	}
	if ErrorKind(errors.New("boom")) != "other" || ErrorKind(context.DeadlineExceeded) != "network" {
		t.Error("ErrorKind")
	}
}
