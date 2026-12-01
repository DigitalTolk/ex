package main

import (
	"context"
	"flag"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/store"
	"golang.org/x/sync/errgroup"
)

// rsWorkers is how many users are signed out at once by default.
const rsWorkers = 4

// rsPageSize bounds how many user rows one List call reads.
const rsPageSize = 100

// sessionRevoker is the refresh-token side of store.TokenStoreImpl.
type sessionRevoker interface {
	CountRefreshTokensForUser(ctx context.Context, userID string) (int, error)
	DeleteAllRefreshTokensForUser(ctx context.Context, userID string) error
}

// revokeRun is how a revoke-sessions run goes.
type revokeRun struct {
	dryRun, verbose bool
	mode            string
	workers         int
	progressEvery   time.Duration
}

// runRevokeSessions signs every user out of every device: it deletes each
// account's refresh tokens, rotated ones included, so no session can renew.
// An open app keeps its access token until it expires (JWT_ACCESS_TTL, 15m by
// default) and then lands on the login page.
//
// Each user's tokens are read from their own GSI1 partition, never by
// scanning the table. Bot tokens, runner tokens and webhooks are other rows
// and are left alone. Idempotent: a user with no sessions is skipped, and a
// run can be stopped and started again. A sign-in made after a user's turn
// is kept.
func runRevokeSessions(ctx context.Context, db *store.DB, args []string) int {
	workers := rsWorkers
	dryRun, verbose, mode := migrateFlags("revoke-sessions", args, func(fs *flag.FlagSet) {
		fs.IntVar(&workers, "workers", rsWorkers, "users signed out at once")
	})
	slog.Info("revoke-sessions table", "table", db.Table)
	return revokeSessions(ctx, store.NewUserStore(db), store.NewTokenStore(db), revokeRun{
		dryRun: dryRun, verbose: verbose, mode: mode, workers: max(workers, 1), progressEvery: progressEvery,
	})
}

// revokeSessions is the env-free core of the subcommand: it lists every
// account, then revokes their sessions run.workers users at a time, logging
// progress every run.progressEvery.
func revokeSessions(ctx context.Context, list userLister, tokens sessionRevoker, run revokeRun) int {
	var users []*model.User
	cursor := ""
	for {
		page, next, err := list.ListUsers(ctx, rsPageSize, cursor)
		if err != nil {
			slog.Error("list users failed", "error", err)
			return 1
		}
		users = append(users, page...)
		if next == "" {
			break
		}
		cursor = next
	}
	slog.Info("starting revoke-sessions", "mode", run.mode, "users", len(users), "workers", run.workers)

	p := newProgress("revoke-sessions", len(users))
	stop := p.report(run.progressEvery)
	var sessions atomic.Int64
	var g errgroup.Group
	g.SetLimit(run.workers)
	for _, u := range users {
		g.Go(func() error {
			defer p.done.Add(1)
			n, err := tokens.CountRefreshTokensForUser(ctx, u.ID)
			if err != nil {
				slog.Warn("count sessions failed", "userID", u.ID, "error", err)
				p.failed.Add(1)
				return nil
			}
			if n == 0 {
				return nil
			}
			if !run.dryRun {
				if err := tokens.DeleteAllRefreshTokensForUser(ctx, u.ID); err != nil {
					slog.Warn("revoke sessions failed", "userID", u.ID, "error", err)
					p.failed.Add(1)
					return nil
				}
			}
			if run.verbose {
				slog.Info("revoke sessions", "userID", u.ID, "tokens", n)
			}
			sessions.Add(int64(n))
			p.changed.Add(1)
			return nil
		})
	}
	_ = g.Wait()
	stop()

	slog.Info("revoke-sessions complete", "mode", run.mode, "users", len(users), "signed_out", p.changed.Load(),
		"tokens", sessions.Load(), "errors", p.failed.Load(), "took", time.Since(p.start).Round(time.Second).String())
	if p.failed.Load() > 0 {
		return 1
	}
	return 0
}
