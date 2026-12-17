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

// Progress reports sync events; any field may be nil.
type Progress struct {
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
// opts.Full, it stops at the first page with nothing new.
func Sync(ctx context.Context, c *enrollsy.Client, cfg *config.Config, opts Options) (*Result, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	loc, _ := cfg.Location()
	ar := &archive.Archive{Root: cfg.ArchiveDir, Loc: loc}
	res := &Result{NewByChild: map[string]int{}}
	var firstErr error
	for _, ch := range cfg.Children {
		if ch.Name == "" || ch.EnrollmentID == "" {
			continue
		}
		n, pages, lines, err := syncChild(ctx, c, cfg, ar, ch, opts)
		res.NewByChild[ch.Name] = n
		res.NewLines = append(res.NewLines, lines...)
		if err == nil {
			err = ar.WriteTimeline(ch.Name)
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
