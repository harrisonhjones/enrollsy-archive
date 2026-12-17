// Package cli is the headless command line. The plain-Go binary in
// cmd/enrollsy-sync runs it, and the desktop app runs it for --headless.
package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/creds"
	"enrollsy-archive/internal/enrollsy"
	"enrollsy-archive/internal/syncer"
	"enrollsy-archive/internal/telemetry"
)

// Version is shown in usage reports; the binaries set it from their own
// build-time version.
var Version = "dev"

const usage = `enrollsy-archive: keep a local archive of an Enrollsy parent timeline.

Usage:
  enrollsy-archive [--config FILE] <command> [flags]

Commands:
  init --company ID-OR-LINK --archive DIR [--timezone TZ]
                       create the config; the school's name and time zone are
                       looked up from Enrollsy
  set-login            store email and password in the OS keychain, test them,
                       and list the children found
  children [--add]     list the children's active enrollments; --add puts new
                       ones in the config, archived under their first name
  token-info           show when the stored token expires
  sync [--full]        download new posts (--full re-walks all history)

Exit codes: 0 ok, 1 error, 2 sign-in needed.
`

// Run runs the CLI and returns an exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("enrollsy-archive", flag.ContinueOnError)
	fs.SetOutput(stderr)
	defPath, _ := config.DefaultPath()
	cfgPath := fs.String("config", defPath, "config file")
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	if err := fs.Parse(args); err != nil {
		return 1
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	e := &env{cfgPath: *cfgPath, out: stdout, store: creds.Keychain}
	var err error
	switch rest[0] {
	case "init":
		err = e.init(ctx, rest[1:])
	case "set-login":
		err = e.setLogin(ctx)
	case "children":
		cf := flag.NewFlagSet("children", flag.ContinueOnError)
		cf.SetOutput(stderr)
		add := cf.Bool("add", false, "add new enrollments to the config")
		if err := cf.Parse(rest[1:]); err != nil {
			return 1
		}
		err = e.children(ctx, *add)
	case "token-info":
		err = e.tokenInfo()
	case "sync":
		sf := flag.NewFlagSet("sync", flag.ContinueOnError)
		sf.SetOutput(stderr)
		full := sf.Bool("full", false, "re-walk all history")
		if err := sf.Parse(rest[1:]); err != nil {
			return 1
		}
		err = e.sync(ctx, *full)
	default:
		fs.Usage()
		return 1
	}
	if err != nil {
		if errors.Is(err, enrollsy.ErrAuth) {
			fmt.Fprintln(stderr, "AUTH:", err)
			return 2
		}
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

type env struct {
	cfgPath string
	out     io.Writer
	store   creds.Store
}

func (e *env) load() (*config.Config, error) {
	cfg, err := config.Load(e.cfgPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no config at %s; run init first", e.cfgPath)
	}
	return cfg, err
}

func (e *env) init(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	company := fs.String("company", "", "the school's company ID, or a link that contains it")
	dir := fs.String("archive", "", "archive folder")
	tz := fs.String("timezone", "", "time zone for file names (default: the school's)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := &config.Config{}
	id := config.CompanyIDFrom(*company)
	if id == "" {
		return errors.New("no company ID found in --company")
	}
	cfg.CompanyID = id
	cfg.Timezone = *tz
	// The school's name, logo and time zone come from Enrollsy, like the
	// setup wizard in the desktop app. The lookup needs no sign-in.
	if sc, err := enrollsy.New("").SchoolByID(ctx, id); err != nil {
		fmt.Fprintf(e.out, "Couldn't look up the school (%v); continuing without its name.\n", err)
	} else {
		cfg.SchoolName, cfg.SchoolSlug, cfg.SchoolLogo = sc.Name, sc.Slug, sc.LogoURL
		if cfg.Timezone == "" {
			cfg.Timezone = sc.TimeZone
		}
	}
	if _, err := cfg.Location(); err != nil || cfg.Timezone == "" {
		cfg.Timezone = "America/New_York"
	}
	if *dir != "" {
		abs, err := filepath.Abs(*dir)
		if err != nil {
			return err
		}
		cfg.ArchiveDir = abs
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := cfg.Save(e.cfgPath); err != nil {
		return err
	}
	fmt.Fprintf(e.out, "Saved %s.\n", e.cfgPath)
	return nil
}

func (e *env) setLogin(ctx context.Context) error {
	cfg, err := e.load()
	if err != nil {
		return err
	}
	in := bufio.NewReader(os.Stdin)
	fmt.Fprint(e.out, "Enrollsy email: ")
	email, _ := in.ReadString('\n')
	email = strings.TrimSpace(email)
	fmt.Fprint(e.out, "Enrollsy password (hidden): ")
	pw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(e.out)
	if err != nil {
		return fmt.Errorf("reading the password needs a terminal: %w", err)
	}
	// Test the login first, so a typo never replaces a working one.
	c := enrollsy.New("")
	pid, tok, err := c.Login(ctx, cfg.CompanyID, email, string(pw))
	if err != nil {
		return fmt.Errorf("login failed, nothing saved: %w", err)
	}
	if err := creds.SetLogin(e.store, creds.Login{Email: email, Password: string(pw)}); err != nil {
		return err
	}
	if err := creds.SetToken(e.store, tok); err != nil {
		return err
	}
	cfg.AccountEmail = email
	if pid != "" {
		cfg.ParentAccountID = pid
	}
	if err := cfg.Save(e.cfgPath); err != nil {
		return err
	}
	exp, _ := enrollsy.Expiry(tok)
	loc, _ := cfg.Location()
	fmt.Fprintf(e.out, "Login works. Token expires %s.\n", exp.In(loc).Format("2006-01-02 15:04"))
	return e.listChildren(ctx, c, cfg, false)
}

func (e *env) client(ctx context.Context, cfg *config.Config) (*enrollsy.Client, error) {
	c := enrollsy.New("")
	before := cfg.ParentAccountID
	tok, err := syncer.Token(ctx, e.store, c, cfg)
	if err != nil {
		return nil, err
	}
	c.Token = tok
	if cfg.ParentAccountID != before {
		if err := cfg.Save(e.cfgPath); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (e *env) children(ctx context.Context, add bool) error {
	cfg, err := e.load()
	if err != nil {
		return err
	}
	c, err := e.client(ctx, cfg)
	if err != nil {
		return err
	}
	return e.listChildren(ctx, c, cfg, add)
}

func (e *env) listChildren(ctx context.Context, c *enrollsy.Client, cfg *config.Config, add bool) error {
	if cfg.ParentAccountID == "" {
		// Only a sign-in returns the parent-account ID.
		login, err := creds.GetLogin(e.store)
		if err != nil {
			return err
		}
		if login == nil {
			return errors.New("parent-account ID unknown; run set-login so a sign-in can return it")
		}
		pid, tok, err := c.Login(ctx, cfg.CompanyID, login.Email, login.Password)
		if err != nil {
			return err
		}
		if err := creds.SetToken(e.store, tok); err != nil {
			return err
		}
		cfg.ParentAccountID = pid
		if err := cfg.Save(e.cfgPath); err != nil {
			return err
		}
	}
	ens, err := c.Enrollments(ctx, cfg.ParentAccountID, cfg.CompanyID)
	if err != nil {
		return err
	}
	known := map[string]string{}
	for _, ch := range cfg.Children {
		known[ch.EnrollmentID] = ch.Name
	}
	fmt.Fprintf(e.out, "%d active enrollment(s):\n", len(ens))
	added := 0
	for _, en := range ens {
		state := "not in config"
		if n, ok := known[en.ID]; ok {
			state = "archived as " + n
		} else if add {
			name := cfg.AddChild(en.ID, en.FirstName, en.LastName)
			state = "added as " + name
			added++
		}
		fmt.Fprintf(e.out, "  %s  %s %s  (%s)\n", en.ID, en.FirstName, en.LastName, state)
	}
	if added > 0 {
		return cfg.Save(e.cfgPath)
	}
	return nil
}

func (e *env) tokenInfo() error {
	tok, err := creds.Token(e.store)
	if err != nil {
		return err
	}
	if tok == "" {
		fmt.Fprintln(e.out, "No token stored.")
		return nil
	}
	exp, err := enrollsy.Expiry(tok)
	if err != nil {
		return err
	}
	loc := time.Local
	if cfg, err := config.Load(e.cfgPath); err == nil {
		if l, err := cfg.Location(); err == nil {
			loc = l
		}
	}
	fmt.Fprintf(e.out, "Token expires %s (%.1f days)\n", exp.In(loc).Format("2006-01-02 15:04"), time.Until(exp).Hours()/24)
	return nil
}

func (e *env) sync(ctx context.Context, full bool) (err error) {
	cfg, err := e.load()
	if err != nil {
		return err
	}
	// Count the outcome and send the daily usage report if it's due and on.
	tele := telemetry.Default()
	defer func() {
		tele.RecordSync(err)
		app := telemetry.App{Version: Version, Mode: "cli"}
		if telemetry.Reportable(err) {
			ectx, ecancel := context.WithTimeout(context.Background(), 20*time.Second)
			_ = tele.CaptureError(ectx, cfg, app, telemetry.Problem{Where: "sync", Err: err, Handled: true})
			ecancel()
		}
		tctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = tele.SendIfDue(tctx, cfg, app)
	}()
	c, err := e.client(ctx, cfg)
	if err != nil {
		return err
	}
	res, err := syncer.Sync(ctx, c, cfg, syncer.Options{
		Full: full,
		Progress: syncer.Progress{
			Done: func(child string, n, pages int) {
				fmt.Fprintf(e.out, "%s: %d new (%d page(s) checked)\n", child, n, pages)
			},
		},
	})
	if res != nil {
		for _, l := range res.NewLines {
			fmt.Fprintln(e.out, "  +", l)
		}
	}
	// Merge the outcome into the file as it is now, in case settings changed
	// while the sync ran (for example from the desktop app).
	if disk, lerr := config.Load(e.cfgPath); lerr == nil {
		disk.MergeSyncResult(cfg)
		cfg = disk
	}
	if serr := cfg.Save(e.cfgPath); err == nil {
		err = serr
	}
	return err
}
