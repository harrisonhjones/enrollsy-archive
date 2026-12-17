package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"enrollsy-archive/internal/config"
)

// SetupEvent is the PostHog event sent once, when first-time setup finishes.
const SetupEvent = "setup_completed"

// SendSetupCompleted reports that setup finished: the same anonymous
// properties as the daily report, plus how long setup took (a range) and how
// the school was found ("link" or "name"). Nothing is sent before setup
// finishes, so nobody is reported before they've seen the usage-data switch,
// and nothing is sent if they turned it off.
func (s *Sender) SendSetupCompleted(ctx context.Context, cfg *config.Config, app App, took time.Duration, schoolFoundBy string) error {
	if !s.Enabled() || !cfg.TelemetryOn() || s.State == "" {
		return nil
	}
	s.update(func(*State) {}) // make sure the install ID exists
	mu.Lock()
	st := load(s.State)
	mu.Unlock()
	props := Properties(cfg, app, st)
	props["setup_minutes"] = minutesBucket(took)
	if schoolFoundBy != "" {
		props["school_found_by"] = schoolFoundBy
	}
	return s.post(ctx, SetupEvent, st.InstallID, props)
}

// minutesBucket turns a duration into a range of minutes.
func minutesBucket(d time.Duration) string {
	switch m := d.Minutes(); {
	case d <= 0:
		return "unknown"
	case m < 2:
		return "<2"
	case m < 5:
		return "2-5"
	case m < 10:
		return "5-10"
	case m < 30:
		return "10-30"
	default:
		return "30+"
	}
}

// post sends one event to PostHog.
func (s *Sender) post(ctx context.Context, event, distinctID string, props map[string]any) error {
	body, err := json.Marshal(map[string]any{
		"api_key": s.Key, "event": event, "distinct_id": distinctID,
		"properties": props,
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Host+"/i/v0/e/", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("telemetry: HTTP %d", resp.StatusCode)
	}
	return nil
}
