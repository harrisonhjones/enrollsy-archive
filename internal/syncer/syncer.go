// Package syncer signs in when needed and brings the archive up to date. It
// has no GUI dependencies; the GUI and the headless CLI both drive it.
package syncer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"enrollsy-archive/internal/archive"
	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/creds"
	"enrollsy-archive/internal/enrollsy"
)

// RenewWithin is how close to expiry a token is renewed.
const RenewWithin = 48 * time.Hour

// Token returns a usable JWT: the stored one, or a fresh one from the stored
// login when the stored one is missing or within RenewWithin of expiry.
// It saves the parent-account ID to cfg when a login returns one (the caller
// saves cfg).
func Token(ctx context.Context, store creds.Store, c *enrollsy.Client, cfg *config.Config) (string, error) {
	tok, err := creds.Token(store)
	if err != nil {
		return "", err
	}
	fresh := false
	if tok != "" {
		if exp, err := enrollsy.Expiry(tok); err == nil && time.Until(exp) > RenewWithin {
			fresh = true
		}
	}
	if !fresh {
		login, err := creds.GetLogin(store)
		if err != nil {
			return "", err
		}
		if login != nil {
			if cfg.CompanyID == "" {
				return "", errors.New("company ID is not set")
			}
			pid, newTok, err := c.Login(ctx, cfg.CompanyID, login.Email, login.Password)
			if err != nil {
				return "", err
			}
			if pid != "" {
				cfg.ParentAccountID = pid
			}
			if err := creds.SetToken(store, newTok); err != nil {
				return "", err
			}
			return newTok, nil
		}
	}
	if tok == "" {
		return "", &enrollsy.AuthError{Msg: "no token or login stored; sign in first"}
	}
	if exp, err := enrollsy.Expiry(tok); err != nil || time.Until(exp) < time.Minute {
		return "", &enrollsy.AuthError{Msg: "stored token has expired, and no login is stored"}
	}
	return tok, nil
}

// ArchiveFor is the archive a config describes, with its options.
func ArchiveFor(cfg *config.Config) *archive.Archive {
	loc, err := cfg.Location()
	if err != nil {
		loc = time.Local
	}
	return &archive.Archive{Root: cfg.ArchiveDir, Loc: loc, VisibleJSON: cfg.SaveRawJSON, WriteEXIF: cfg.ExifOn()}
}

// Maintain brings existing files in line with the settings before a sync:
// removes or restores visible JSON copies, and tags existing photos once when EXIF is
// on. say (may be nil) gets short progress messages.
func Maintain(ar *archive.Archive, child string, say func(string)) error {
	if say == nil {
		say = func(string) {}
	}
	if n, err := ar.Reconcile(child); err != nil {
		return fmt.Errorf("tidying post data: %w", err)
	} else if n > 0 {
		say(fmt.Sprintf("Tidied %d post data files", n))
	}
	if !ar.WriteEXIF {
		// Forget that photos were tagged, so turning the option back on tags
		// everything again, including photos that arrived while it was off.
		if err := ar.ForgetExifTagged(child); err != nil {
			return fmt.Errorf("adding photo details: %w", err)
		}
	}
	if ar.NeedsExifBackfill(child) {
		_, err := ar.TagExisting(child, func(done, total int) {
			say(fmt.Sprintf("Adding photo details: %d of %d", done, total))
		})
		if err != nil {
			return fmt.Errorf("adding photo details: %w", err)
		}
	}
	return nil
}

// Progress reports sync events; any field may be nil.
type Progress struct {
	Note    func(child, msg string) // maintenance messages
	Page    func(child string, page int)
	NewPost func(child string, a *archive.Activity)
	Done    func(child string, newCount, pages int)
}

// Options control a sync.
type Options struct {
	Full     bool // re-walk all history instead of stopping at known posts
	Progress Progress
}

// Result summarises a sync.
type Result struct {
	NewByChild map[string]int
	NewLines   []string
}

// Sync walks each child's timeline, newest first, saving posts. Unless
// opts.Full, it stops at the first page with nothing new. It sets each child's
// LastSynced or LastError in cfg; the caller saves cfg.
func Sync(ctx context.Context, c *enrollsy.Client, cfg *config.Config, opts Options) (*Result, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	ar := ArchiveFor(cfg)
	res := &Result{NewByChild: map[string]int{}}
	var firstErr error
	for i := range cfg.Children {
		ch := cfg.Children[i]
		if ch.Name == "" || ch.EnrollmentID == "" {
			continue
		}
		var say func(string)
		if opts.Progress.Note != nil {
			say = func(m string) { opts.Progress.Note(ch.Name, m) }
		}
		if err := Maintain(ar, ch.Name, say); err != nil {
			cfg.Children[i].LastError = err.Error()
			if opts.Progress.Done != nil {
				opts.Progress.Done(ch.Name, 0, 0)
			}
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", ch.Name, err)
			}
			continue
		}
		n, pages, lines, err := syncChild(ctx, c, cfg, ar, ch, opts)
		res.NewByChild[ch.Name] = n
		res.NewLines = append(res.NewLines, lines...)
		if err == nil {
			err = ar.WriteTimeline(ch.Name)
		}
		// Record the outcome; the caller saves cfg.
		if err == nil {
			cfg.Children[i].LastSynced = time.Now().Format(time.RFC3339)
			cfg.Children[i].LastError = ""
		} else if ctx.Err() == nil {
			cfg.Children[i].LastError = err.Error()
		}
		if opts.Progress.Done != nil {
			opts.Progress.Done(ch.Name, n, pages)
		}
		if err != nil {
			if errors.Is(err, enrollsy.ErrAuth) || ctx.Err() != nil {
				_ = ar.LogNew(time.Now(), res.NewLines)
				return res, err
			}
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", ch.Name, err)
			}
		}
	}
	if err := ar.LogNew(time.Now(), res.NewLines); err != nil && firstErr == nil {
		firstErr = err
	}
	return res, firstErr
}

func syncChild(ctx context.Context, c *enrollsy.Client, cfg *config.Config, ar *archive.Archive,
	ch config.Child, opts Options) (count, pages int, lines []string, err error) {
	after := ""
	for {
		if err := ctx.Err(); err != nil {
			return count, pages, lines, err
		}
		p, err := c.Activities(ctx, cfg.CompanyID, ch.EnrollmentID, after)
		if err != nil {
			return count, pages, lines, err
		}
		pages++
		if opts.Progress.Page != nil {
			opts.Progress.Page(ch.Name, pages)
		}
		pageNew := 0
		for _, raw := range p.Nodes {
			a, isNew, err := ar.Save(ctx, c, ch.Name, raw)
			if err != nil {
				return count, pages, lines, err
			}
			if isNew {
				pageNew++
				count++
				lines = append(lines, ar.NewItemLine(ch.Name, a))
				if opts.Progress.NewPost != nil {
					opts.Progress.NewPost(ch.Name, a)
				}
			}
		}
		if !p.HasNextPage || (pageNew == 0 && !opts.Full) {
			return count, pages, lines, nil
		}
		after = p.EndCursor
		c.Sleep(enrollsy.Pause)
	}
}
