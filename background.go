package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"enrollsy-archive/internal/autostart"
	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/creds"
	"enrollsy-archive/internal/telemetry"
	"enrollsy-archive/internal/updater"
)

// Set at build time with -ldflags "-X main.version=1.2.3 -X main.updateRepo=owner/repo".
var (
	version    = "dev"
	updateRepo = ""
)

// SyncState is sent as "sync:state" when a sync starts or ends.
type SyncState struct {
	Running   bool   `json:"running"`
	Auto      bool   `json:"auto"` // started by the schedule
	Error     string `json:"error,omitempty"`
	NewPosts  int    `json:"newPosts"`
	NewPhotos int    `json:"newPhotos"`
}

// UpdateState is sent as "update:state" and returned by GetUpdateState.
type UpdateState struct {
	Configured bool          `json:"configured"` // this build knows where releases are
	Checking   bool          `json:"checking"`
	Installing bool          `json:"installing"`
	Installed  bool          `json:"installed"` // restart to use it
	Info       *updater.Info `json:"info"`
	Error      string        `json:"error,omitempty"`
	CheckedAt  string        `json:"checkedAt,omitempty"`
}

func (s *ArchiveService) emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}

// ServiceStartup records the running version and starts the auto-sync and
// update loops.
func (s *ArchiveService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	noteRunVersion()
	go s.autoSyncLoop(ctx)
	go s.updateLoop(ctx)
	go s.telemetryLoop(ctx)
	go s.quietRestartLoop(ctx)
	return nil
}

// autoSyncLoop runs a sync when the configured interval has passed since the
// last successful one. It checks once a minute, so it catches up after the
// computer wakes from sleep.
func (s *ArchiveService) autoSyncLoop(ctx context.Context) {
	defer s.crashGuard("auto-sync")
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		cfg, _, err := configured()
		if err != nil {
			continue
		}
		next, ok := s.nextAuto(cfg)
		if !ok || s.isRunning() || time.Now().Before(next) || !signedIn() {
			continue
		}
		s.mu.Lock()
		s.lastAttempt = time.Now()
		s.mu.Unlock()
		_, _ = s.runSync(false, true)
	}
}

// signedIn reports whether the keychain holds a token or a login to sync with.
func signedIn() bool {
	login, _ := creds.GetLogin(creds.Keychain)
	tok, _ := creds.Token(creds.Keychain)
	return login != nil || tok != ""
}

// retryDelay is how long to wait after the streak-th failed scheduled sync in
// a row: 30 minutes, then 1 hour, 2 hours and so on, never more than every.
func retryDelay(streak int, every time.Duration) time.Duration {
	d := 30 * time.Minute
	for i := 1; i < streak && d < every; i++ {
		d *= 2
	}
	return min(every, d)
}

// nextAuto is when the schedule next runs a sync; ok is false when automatic
// checks are off. A time in the past means "at the next minute tick".
func (s *ArchiveService) nextAuto(cfg *config.Config) (time.Time, bool) {
	every := cfg.SyncEvery()
	if every <= 0 || len(cfg.Children) == 0 {
		return time.Time{}, false
	}
	next := s.lastSynced(cfg).Add(every)
	s.mu.Lock()
	attempt, streak := s.lastAttempt, s.failStreak
	s.mu.Unlock()
	// After a failed attempt, wait before trying again, longer each time.
	if retry := attempt.Add(retryDelay(streak, every)); retry.After(next) {
		next = retry
	}
	return next, true
}

// NextCheck says when the next automatic check is.
type NextCheck struct {
	Enabled    bool   `json:"enabled"`
	At         string `json:"at,omitempty"` // RFC 3339; may be in the past (due now)
	EveryHours int    `json:"everyHours"`
}

// GetNextCheck returns when the next automatic check will happen.
func (s *ArchiveService) GetNextCheck() NextCheck {
	cfg, _, err := configured()
	if err != nil {
		return NextCheck{}
	}
	next, ok := s.nextAuto(cfg)
	if !ok {
		return NextCheck{}
	}
	return NextCheck{Enabled: true, At: next.Format(time.RFC3339), EveryHours: int(cfg.SyncEvery().Hours())}
}

// lastSynced is the oldest of the children's last successful syncs.
func (s *ArchiveService) lastSynced(cfg *config.Config) time.Time {
	var oldest time.Time
	for _, ch := range cfg.Children {
		// A child never synced counts as the zero time, so it is due.
		t, _ := time.Parse(time.RFC3339, ch.LastSynced)
		if oldest.IsZero() || t.Before(oldest) {
			oldest = t
		}
	}
	return oldest
}

func (s *ArchiveService) isRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// notifyNew tells the user about new photos and videos, if they want that.
func (s *ArchiveService) notifyNew(cfg *config.Config, photos, videos map[string]int) {
	if !cfg.NotifyOn() || s.notifier == nil {
		return
	}
	nPhotos, nVideos := 0, 0
	perChild := map[string]int{}
	for name, n := range photos {
		nPhotos += n
		perChild[name] += n
	}
	for name, n := range videos {
		nVideos += n
		perChild[name] += n
	}
	var names []string
	for name, n := range perChild {
		if n > 0 {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return
	}
	sort.Strings(names)
	var counts []string
	if nPhotos > 0 {
		counts = append(counts, fmt.Sprintf("%d %s", nPhotos, plural(nPhotos, "photo")))
	}
	if nVideos > 0 {
		counts = append(counts, fmt.Sprintf("%d %s", nVideos, plural(nVideos, "video")))
	}
	// "3 new photos and 1 video of Ava"
	counts[0] = strings.Replace(counts[0], " ", " new ", 1)
	body := strings.Join(counts, " and ")
	if len(names) == 1 {
		body += " of " + childLabel(cfg, names[0])
	} else {
		var parts []string
		for _, n := range names {
			parts = append(parts, fmt.Sprintf("%s %d", childLabel(cfg, n), perChild[n]))
		}
		body += ": " + strings.Join(parts, ", ")
	}
	title := "New photos from school"
	if nVideos > 0 {
		title = "New photos and videos from school"
		if nPhotos == 0 {
			title = "New videos from school"
		}
	}
	_ = s.notifier.SendNotification(notifications.NotificationOptions{
		ID:    "new-photos-" + strconv.FormatInt(time.Now().Unix(), 10),
		Title: title,
		Body:  body,
	})
}

func plural(n int, w string) string {
	if n == 1 {
		return w
	}
	return w + "s"
}

func childLabel(cfg *config.Config, folder string) string {
	if c := findChild(cfg, folder); c != nil && c.FirstName != "" {
		return c.FirstName
	}
	return folder
}

// ---- usage report ----

// telemetryLoop sends the daily usage report (if on), a couple of minutes
// after start and then whenever a day has passed.
func (s *ArchiveService) telemetryLoop(ctx context.Context) {
	defer s.crashGuard("usage report")
	wait := 2 * time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = time.Hour
		if cfg, _, err := configured(); err == nil {
			sctx, cancel := context.WithTimeout(ctx, time.Minute)
			_ = s.tele.SendIfDue(sctx, cfg, s.appInfo())
			cancel()
		}
	}
}

// reportError sends an error report in the background when err is an
// unexpected one (not sign-in, network or cancellation) and reports are on.
func (s *ArchiveService) reportError(where string, err error) {
	if !telemetry.Reportable(err) {
		return
	}
	cfg, _, _ := loadConfig()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = s.tele.CaptureError(ctx, cfg, s.appInfo(), telemetry.Problem{Where: where, Err: err, Handled: true})
	}()
}

// crashGuard, deferred at the top of a goroutine the app starts, reports a
// crash and then lets it continue (the app quits, as it would anyway).
func (s *ArchiveService) crashGuard(where string) {
	if r := recover(); r != nil {
		cfg, _, _ := loadConfig()
		s.tele.CapturePanic(cfg, s.appInfo(), where, r)
		panic(r)
	}
}

// ReportWindowError reports a JavaScript error from the window (message and
// stack as the browser gives them); it is scrubbed like any other report.
func (s *ArchiveService) ReportWindowError(message, stack string) {
	cfg, _, _ := loadConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = s.tele.CaptureError(ctx, cfg, s.appInfo(), telemetry.Problem{
		Where: "window", Err: errors.New(message), Handled: true, Lang: "javascript", Frames: parseJSStack(stack),
	})
}

// parseJSStack reads Chromium/WebKit stack lines ("at fn (url:line:col)" or
// "fn@url:line:col") into frames, oldest call first.
func parseJSStack(stack string) []telemetry.Frame {
	var frames []telemetry.Frame
	for _, l := range strings.Split(stack, "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "at "))
		fn, loc := "", l
		if i := strings.LastIndex(l, " ("); i > 0 && strings.HasSuffix(l, ")") {
			fn, loc = l[:i], l[i+2:len(l)-1]
		} else if i := strings.Index(l, "@"); i >= 0 {
			fn, loc = l[:i], l[i+1:]
		}
		parts := strings.Split(loc, ":")
		if len(parts) < 3 {
			continue
		}
		line, err := strconv.Atoi(parts[len(parts)-2])
		if err != nil {
			continue
		}
		file := strings.Join(parts[:len(parts)-2], ":")
		if u, err := url.Parse(file); err == nil && u.Path != "" {
			file = u.Path // drop the scheme and host
		}
		frames = append(frames, telemetry.Frame{Function: fn, Filename: file, Lineno: line, InApp: true})
	}
	slices.Reverse(frames)
	return frames
}

func (s *ArchiveService) appInfo() telemetry.App {
	return telemetry.App{Version: version, Mode: "app", LaunchedBy: s.launched}
}

// UsageReportPreview is the usage report as it would be sent now, as
// indented JSON, so people can see exactly what is shared.
func (s *ArchiveService) UsageReportPreview() (string, error) {
	cfg, _, err := configured()
	if err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(s.tele.Preview(cfg, s.appInfo()), "", "  ")
	return string(b), err
}

// ---- updates ----

func (s *ArchiveService) updateLoop(ctx context.Context) {
	defer s.crashGuard("update check")
	select {
	case <-ctx.Done():
		return
	case <-time.After(30 * time.Second):
	}
	for {
		s.checkForUpdate(true)
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}

// GetUpdateState returns what's known about updates.
func (s *ArchiveService) GetUpdateState() UpdateState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.update
	st.Configured = updateRepo != "" && updater.IsRelease(version)
	return st
}

func (s *ArchiveService) setUpdate(f func(*UpdateState)) {
	s.mu.Lock()
	f(&s.update)
	st := s.update
	s.mu.Unlock()
	st.Configured = updateRepo != "" && updater.IsRelease(version)
	s.emit("update:state", st)
}

// CheckForUpdate looks for a newer release now.
func (s *ArchiveService) CheckForUpdate() UpdateState {
	s.checkForUpdate(false)
	return s.GetUpdateState()
}

// claimUpdate applies f to the update state under the lock. When f returns
// true the change is announced; the result says whether it did. It is how
// a check or an install claims the state, so only one runs at a time.
func (s *ArchiveService) claimUpdate(f func(*UpdateState) bool) bool {
	s.mu.Lock()
	ok := f(&s.update)
	st := s.update
	s.mu.Unlock()
	if ok {
		st.Configured = updateRepo != "" && updater.IsRelease(version)
		s.emit("update:state", st)
	}
	return ok
}

// checkForUpdate checks, and installs straight away when auto is true and
// auto-update is on.
func (s *ArchiveService) checkForUpdate(auto bool) {
	if updateRepo == "" || !updater.IsRelease(version) {
		return
	}
	if !s.claimUpdate(func(u *UpdateState) bool {
		if u.Checking || u.Installing || u.Installed {
			return false
		}
		u.Checking, u.Error = true, ""
		return true
	}) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	info, err := s.updates.Check(ctx)
	s.reportError("update check", err)
	s.setUpdate(func(u *UpdateState) {
		u.Checking = false
		u.CheckedAt = time.Now().Format(time.RFC3339)
		if err != nil {
			u.Error = err.Error()
			return
		}
		u.Info = info
	})
	if err != nil || info == nil || !info.Available || !auto {
		return
	}
	if cfg, _, err := configured(); err == nil && cfg.AutoUpdateOn() {
		_ = s.InstallUpdate()
	} else {
		s.notifyAvailable(info)
	}
}

// notifyAvailable tells the user, once per version, that an update is ready
// to install (auto-update is off). Clicking it opens the window, which shows
// the Update banner.
func (s *ArchiveService) notifyAvailable(info *updater.Info) {
	s.mu.Lock()
	seen := s.notifiedVersion == info.Latest
	s.notifiedVersion = info.Latest
	s.mu.Unlock()
	if seen || s.notifier == nil {
		return
	}
	_ = s.notifier.SendNotification(notifications.NotificationOptions{
		ID:    "update-available-" + info.Latest,
		Title: "Enrollsy Archive " + info.Latest + " is available",
		Body:  "Open the app to see what's new and update.",
	})
}

// quietRestartLoop switches to an installed update without bothering anyone:
// once the window is closed and no sync is running, it restarts into the new
// version, still hidden in the tray.
func (s *ArchiveService) quietRestartLoop(ctx context.Context) {
	defer s.crashGuard("quiet restart")
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !s.GetUpdateState().Installed || s.isRunning() || s.windowVisible == nil || s.windowVisible() {
			continue
		}
		if err := s.restart(true); err == nil {
			return
		}
	}
}

// InstallUpdate downloads and installs the release found by the last check.
func (s *ArchiveService) InstallUpdate() error {
	if !s.claimUpdate(func(u *UpdateState) bool {
		if u.Installing || u.Installed {
			return false
		}
		u.Installing, u.Error = true, ""
		return true
	}) {
		return nil // already installing, or installed
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	err := s.updates.Install(ctx)
	s.tele.RecordUpdate(err)
	s.reportError("update install", err)
	s.setUpdate(func(u *UpdateState) {
		u.Installing = false
		if err != nil {
			u.Error = err.Error()
			return
		}
		u.Installed = true
	})
	if err == nil && s.notifier != nil {
		latest := ""
		if st := s.GetUpdateState(); st.Info != nil {
			latest = st.Info.Latest
		}
		_ = s.notifier.SendNotification(notifications.NotificationOptions{
			ID: "update-installed", Title: "Enrollsy Archive updated",
			Body: fmt.Sprintf("Version %s is installed and will be used the next time the app starts.", latest),
		})
	}
	return err
}

// Restart starts a fresh copy of the app (the updated one, if any) and quits.
func (s *ArchiveService) Restart() error { return s.restart(false) }

// restart starts the app again (after this copy quits); hidden keeps the new
// copy in the tray with no window.
func (s *ArchiveService) restart(hidden bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{waitFlag, strconv.Itoa(os.Getpid())}
	if hidden {
		args = append(args, autostart.Flag, quietRestartFlag)
	}
	if demoMode {
		args = append(args, demoFlag)
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	s.quitting.Store(true)
	application.Get().Quit()
	return nil
}

// SubmitFeedback sends a message the user typed to the developer (PostHog
// "feedback" event), with the signed-in email if withEmail. At most one every
// 30 seconds.
func (s *ArchiveService) SubmitFeedback(text string, withEmail bool) error {
	s.mu.Lock()
	if time.Since(s.lastFeedback) < 30*time.Second {
		s.mu.Unlock()
		return errors.New("you just sent feedback; wait a moment before sending more")
	}
	s.mu.Unlock()
	cfg, _, _ := loadConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.tele.SendFeedback(ctx, cfg, s.appInfo(), text, withEmail); err != nil {
		return err
	}
	s.mu.Lock()
	s.lastFeedback = time.Now()
	s.mu.Unlock()
	return nil
}
