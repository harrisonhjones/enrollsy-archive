package telemetry

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"enrollsy-archive/internal/config"
)

func TestSendFeedback(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		got = append(got, m)
	}))
	defer srv.Close()
	s := &Sender{Host: srv.URL, Key: "phc_test", State: filepath.Join(t.TempDir(), "t.json")}
	cfg := testConfig(t)
	app := App{Version: "1.2.3", Mode: "app"}

	if err := s.SendFeedback(context.Background(), cfg, app, "  Love it!  ", true); err != nil {
		t.Fatal(err)
	}
	props := got[0]["properties"].(map[string]any)
	if got[0]["event"] != "feedback" || props["message"] != "Love it!" || props["app_version"] != "1.2.3" {
		t.Errorf("event: %v", got[0])
	}
	if props["email"] != cfg.AccountEmail {
		t.Errorf("email with the box ticked = %v", props["email"])
	}
	if id := got[0]["distinct_id"].(string); len(id) != 32 {
		t.Errorf("with usage data on, feedback uses the install ID; got %q", id)
	}

	cfg.Telemetry = config.Ptr(false)
	if err := s.SendFeedback(context.Background(), cfg, app, "still sent", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := got[1]["properties"].(map[string]any)["email"]; ok {
		t.Error("email sent with the box unticked")
	}
	if got[1]["distinct_id"] != "anonymous-feedback" {
		t.Errorf("with usage data off, feedback is anonymous; got %v", got[1]["distinct_id"])
	}

	if s.SendFeedback(context.Background(), cfg, app, "   ", false) == nil {
		t.Error("empty feedback accepted")
	}
	if s.SendFeedback(context.Background(), cfg, app, strings.Repeat("x", MaxFeedback+1), false) == nil {
		t.Error("over-long feedback accepted")
	}
	if (&Sender{}).SendFeedback(context.Background(), cfg, app, "hi", false) != ErrNoKey {
		t.Error("a build without a key should say so")
	}
	if len(got) != 2 {
		t.Errorf("sent %d events, want 2", len(got))
	}
}

func TestSendSetupCompleted(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		got = append(got, m)
	}))
	defer srv.Close()
	s := &Sender{Host: srv.URL, Key: "phc_test", State: filepath.Join(t.TempDir(), "t.json")}
	cfg := testConfig(t)
	app := App{Version: "1.2.3", Mode: "app"}

	if err := s.SendSetupCompleted(context.Background(), cfg, app, 3*time.Minute, "link"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["event"] != SetupEvent {
		t.Fatalf("events: %v", got)
	}
	props := got[0]["properties"].(map[string]any)
	if props["setup_minutes"] != "2-5" || props["school_found_by"] != "link" || props["school_id"] != cfg.CompanyID {
		t.Errorf("properties: %v", props)
	}
	if _, ok := props["email"]; ok {
		t.Error("setup report must not carry the email")
	}
	if id := got[0]["distinct_id"].(string); len(id) != 32 {
		t.Errorf("distinct_id = %q, want the install ID", id)
	}

	cfg.Telemetry = config.Ptr(false)
	if err := s.SendSetupCompleted(context.Background(), cfg, app, time.Minute, "name"); err != nil || len(got) != 1 {
		t.Errorf("sent with usage data off (err %v, %d events)", err, len(got))
	}
}

func TestMinutesBucket(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "unknown", 90 * time.Second: "<2", 7 * time.Minute: "5-10", time.Hour: "30+"} {
		if got := minutesBucket(d); got != want {
			t.Errorf("minutesBucket(%v) = %q, want %q", d, got, want)
		}
	}
}
