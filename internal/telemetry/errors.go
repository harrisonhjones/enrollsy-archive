package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"

	"enrollsy-archive/internal/config"
)

// Error reports go to PostHog error tracking as "$exception" events, under the
// same switch as the daily report. Messages are scrubbed of anything personal
// (see Scrub), only unexpected errors are sent (not sign-in or network
// problems, which the daily report counts), the same error is sent once a day
// at most, and no more than MaxErrorsPerDay in total.

// MaxErrorsPerDay caps error reports per install per day.
const MaxErrorsPerDay = 10

// Frame is one line of a stack trace.
type Frame struct {
	Function string `json:"function"`
	Filename string `json:"filename"`
	Lineno   int    `json:"lineno"`
	InApp    bool   `json:"in_app"`
	Platform string `json:"platform"`
	Lang     string `json:"lang"`
	Resolved bool   `json:"resolved"`
}

// Problem is an error to report.
type Problem struct {
	Where   string  // part of the app: "sync", "update", "panic", "window", ...
	Err     error   // the error; its message is scrubbed
	Handled bool    // false for crashes
	Frames  []Frame // oldest call first; may be empty
	Lang    string  // "go" (default) or "javascript"
}

// Reportable says whether an error is worth an error report: sign-in,
// network and cancellation problems are expected and only counted.
func Reportable(err error) bool {
	switch ErrorKind(err) {
	case "", "sign_in", "network":
		return false
	}
	return !errors.Is(err, context.Canceled)
}

// CaptureError sends one error report if telemetry is on, the build has a
// key, and the daily limits allow it. It waits for the request (up to the
// context's deadline), so call it from a goroutine for handled errors.
func (s *Sender) CaptureError(ctx context.Context, cfg *config.Config, app App, p Problem) error {
	if !s.Enabled() || s.State == "" || p.Err == nil || (cfg != nil && !cfg.TelemetryOn()) {
		return nil
	}
	msg := Scrub(p.Err.Error(), cfg)
	typ := errType(p.Err)
	fp := fingerprint(p.Where, typ, msg)
	day := time.Now().UTC().Format("2006-01-02")

	var st State
	allowed := false
	s.update(func(cur *State) {
		if cur.ErrorDay != day {
			cur.ErrorDay, cur.ErrorsSent, cur.ErrorPrints = day, 0, nil
		}
		if cur.ErrorsSent >= MaxErrorsPerDay || contains(cur.ErrorPrints, fp) {
			return
		}
		cur.ErrorsSent++
		cur.ErrorPrints = append(cur.ErrorPrints, fp)
		allowed = true
		st = *cur
	})
	if !allowed {
		return nil
	}

	lang := p.Lang
	if lang == "" {
		lang = "go"
	}
	frames := p.Frames
	for i := range frames {
		frames[i].Platform, frames[i].Lang, frames[i].Resolved = "custom", lang, true
		frames[i].Filename = Scrub(frames[i].Filename, cfg)
	}
	exc := map[string]any{
		"type":      typ,
		"value":     msg,
		"mechanism": map[string]any{"handled": p.Handled, "synthetic": false},
	}
	if len(frames) > 0 {
		exc["stacktrace"] = map[string]any{"type": "raw", "frames": frames}
	}
	level := "error"
	if !p.Handled {
		level = "fatal"
	}
	props := map[string]any{
		"$exception_list":         []any{exc},
		"$exception_level":        level,
		"$exception_fingerprint":  fp,
		"where":                   p.Where,
		"app_version":             app.Version,
		"app_mode":                app.Mode,
		"os":                      osName(),
		"os_version":              osVersion(),
		"$process_person_profile": false,
	}
	body, err := json.Marshal(map[string]any{
		"api_key": s.Key, "event": "$exception", "distinct_id": st.InstallID,
		"properties": props, "timestamp": time.Now().UTC().Format(time.RFC3339),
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
		hc = &http.Client{Timeout: 15 * time.Second}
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

// CapturePanic reports a crash from a recover() value, with the stack of the
// panicking goroutine. Call it inside the deferred function that recovered.
func (s *Sender) CapturePanic(cfg *config.Config, app App, where string, recovered any) {
	err, ok := recovered.(error)
	if !ok {
		err = fmt.Errorf("%v", recovered)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.CaptureError(ctx, cfg, app, Problem{Where: where, Err: err, Frames: ParseGoStack(string(debug.Stack()))})
}

var (
	reEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	reJWT   = regexp.MustCompile(`eyJ[\w-]+\.[\w-]+\.[\w-]+`)
	reUUID  = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reCUID  = regexp.MustCompile(`\bc[a-z0-9]{20,32}\b`)
	reFile  = regexp.MustCompile(`/file/[^\s"']+`)
	reQuery = regexp.MustCompile(`\?[^\s"']+`)
	reLong  = regexp.MustCompile(`\b[A-Za-z0-9+/_-]{32,}\b`)
	reUser  = regexp.MustCompile(`(?i)([A-Z]:[\\/]Users[\\/]|/Users/|/home/)[^\\/\s"']+`)
)

// Scrub removes personal details from an error message or file path: the
// archive folder, the home folder and user name, children's names, the
// school's name and slug, the account email, emails, tokens, IDs, file keys
// and query strings. It also caps the length.
func Scrub(s string, cfg *config.Config) string {
	type rep struct{ old, new string }
	var reps []rep
	if cfg != nil {
		if cfg.ArchiveDir != "" {
			reps = append(reps, rep{cfg.ArchiveDir, "<archive>"}, rep{strings.ReplaceAll(cfg.ArchiveDir, `\`, "/"), "<archive>"})
		}
		if cfg.AccountEmail != "" {
			reps = append(reps, rep{cfg.AccountEmail, "<email>"})
		}
		for _, v := range []string{cfg.SchoolName, cfg.SchoolSlug} {
			if len(v) >= 3 {
				reps = append(reps, rep{v, "<school>"})
			}
		}
		for _, ch := range cfg.Children {
			for _, v := range []string{ch.Name, ch.FirstName, ch.LastName} {
				if len(v) >= 2 {
					reps = append(reps, rep{v, "<child>"})
				}
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		reps = append(reps, rep{home, "<home>"}, rep{strings.ReplaceAll(home, `\`, "/"), "<home>"})
	}
	// Longest first, so a full path goes before a name inside it.
	sort.Slice(reps, func(i, j int) bool { return len(reps[i].old) > len(reps[j].old) })
	for _, r := range reps {
		s = replaceFold(s, r.old, r.new)
	}
	s = reJWT.ReplaceAllString(s, "<token>")
	s = reEmail.ReplaceAllString(s, "<email>")
	s = reFile.ReplaceAllString(s, "/file/<key>")
	s = reQuery.ReplaceAllString(s, "?<query>")
	s = reUUID.ReplaceAllString(s, "<uuid>")
	s = reCUID.ReplaceAllString(s, "<id>")
	s = reLong.ReplaceAllString(s, "<redacted>")
	s = reUser.ReplaceAllString(s, "${1}<user>")
	if len(s) > 500 {
		s = s[:500] + "…"
	}
	return s
}

// replaceFold replaces old with new, ignoring case, at word boundaries for
// short words (so "Ava" doesn't hit "Java").
func replaceFold(s, old, repl string) string {
	if old == "" {
		return s
	}
	pat := regexp.QuoteMeta(old)
	if !strings.ContainsAny(old, `\/:`) {
		pat = `\b` + pat + `\b`
	}
	re, err := regexp.Compile(`(?i)` + pat)
	if err != nil {
		return s
	}
	return re.ReplaceAllLiteralString(s, repl)
}

// ParseGoStack turns a Go stack trace (debug.Stack format) into frames, oldest
// call first, dropping the runtime's own panic and debug frames.
func ParseGoStack(trace string) []Frame {
	lines := strings.Split(strings.ReplaceAll(trace, "\r\n", "\n"), "\n")
	var frames []Frame
	for i := 0; i+1 < len(lines); i++ {
		fn := strings.TrimSpace(lines[i])
		loc := lines[i+1]
		if fn == "" || !strings.HasPrefix(loc, "\t") || !strings.Contains(loc, ".go:") {
			continue
		}
		i++
		loc = strings.TrimSpace(loc)
		if j := strings.LastIndex(loc, " +0x"); j > 0 {
			loc = loc[:j]
		}
		colon := strings.LastIndex(loc, ":")
		line, _ := strconv.Atoi(loc[colon+1:])
		if k := strings.LastIndex(fn, "("); k > 0 {
			fn = fn[:k]
		}
		if strings.HasPrefix(fn, "runtime/debug.") || fn == "panic" || strings.HasPrefix(fn, "runtime.gopanic") ||
			strings.Contains(fn, "telemetry.(*Sender).CapturePanic") {
			continue
		}
		frames = append(frames, Frame{
			Function: fn, Filename: loc[:colon], Lineno: line,
			InApp: strings.HasPrefix(fn, "main.") || strings.HasPrefix(fn, "enrollsy-archive/"),
		})
	}
	// debug.Stack lists the newest call first; PostHog wants oldest first.
	for l, r := 0, len(frames)-1; l < r; l, r = l+1, r-1 {
		frames[l], frames[r] = frames[r], frames[l]
	}
	return frames
}

// errType names the most specific error type in the chain, e.g.
// "*fs.PathError", skipping plain and wrapping errors.
func errType(err error) string {
	typ := "error"
	for err != nil {
		switch t := fmt.Sprintf("%T", err); t {
		case "*errors.errorString", "*fmt.wrapError", "*fmt.wrapErrors", "*errors.joinError":
		default:
			typ = t
		}
		err = errors.Unwrap(err)
	}
	return typ
}

var reDigits = regexp.MustCompile(`\d+`)

func fingerprint(where, typ, msg string) string {
	return where + "|" + typ + "|" + reDigits.ReplaceAllString(msg, "N")
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
