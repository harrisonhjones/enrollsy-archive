package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"enrollsy-archive/internal/config"
)

// MaxFeedback is the longest feedback message sent, in bytes.
const MaxFeedback = 5000

// ErrNoKey means this build can't send anything to PostHog.
var ErrNoKey = errors.New("this copy of the app can't send feedback: it wasn't built with a PostHog key")

// SendFeedback sends a message the user typed as a "feedback" event, with
// the app version and operating system, and the signed-in account's email
// when withEmail is set (the user ticked "Send my login for follow ups"). The
// user chose to send it, so it goes even when usage data is off; then it
// isn't linked to the install ID.
func (s *Sender) SendFeedback(ctx context.Context, cfg *config.Config, app App, text string, withEmail bool) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("write something first")
	}
	if len(text) > MaxFeedback {
		return fmt.Errorf("that's too long; keep it under %d characters", MaxFeedback)
	}
	if !s.Enabled() {
		return ErrNoKey
	}
	id := "anonymous-feedback"
	if (cfg == nil || cfg.TelemetryOn()) && s.State != "" {
		s.update(func(*State) {}) // make sure the install ID exists
		mu.Lock()
		id = load(s.State).InstallID
		mu.Unlock()
	}
	props := map[string]any{
		"message":                 text,
		"app_version":             app.Version,
		"app_mode":                app.Mode,
		"os":                      osName(),
		"os_version":              osVersion(),
		"$process_person_profile": false,
	}
	if withEmail && cfg != nil && cfg.AccountEmail != "" {
		props["email"] = cfg.AccountEmail
	}
	body, err := json.Marshal(map[string]any{
		"api_key": s.Key, "event": "feedback", "distinct_id": id,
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
		return fmt.Errorf("couldn't send it; check your internet connection and try again")
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("couldn't send it (the server said %d); try again later", resp.StatusCode)
	}
	return nil
}
