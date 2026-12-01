package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/DigitalTolk/ex/internal/apperr"
	"github.com/DigitalTolk/ex/internal/events"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/pubsub"
	"github.com/DigitalTolk/ex/internal/store"
	"github.com/hibiken/asynq"
	"golang.org/x/sync/errgroup"
)

// TaskTypeRevokeSessions is the asynq task type of a sign-everyone-out run.
const TaskTypeRevokeSessions = "sessions:revoke_all"

// Sign-everyone-out runs have a queue and a worker of their own, so a run
// never holds a worker the mobile pushes need.
const (
	SessionsTaskQueue         = "sessions"
	SessionsWorkerConcurrency = 1
)

const (
	// revokeSessionsMaxRetry bounds re-runs after the user list could not be
	// read or the instance went down mid-run. A re-run skips everyone already
	// signed out.
	revokeSessionsMaxRetry = 5
	// revokeSessionsTaskTimeout caps one run: an account is a COUNT query and
	// a delete, so even a large workspace takes minutes, not this long.
	revokeSessionsTaskTimeout = 30 * time.Minute
	// revokeSessionsRetention keeps a finished run readable, so the admin
	// page can show its result.
	revokeSessionsRetention = 24 * time.Hour
)

// revokeAllWorkers bounds how many accounts are signed out at once: each is
// a COUNT query and a delete on that account's own token partition.
const revokeAllWorkers = 8

// revokeAllPageSize bounds how many user rows one List call reads.
const revokeAllPageSize = 100

var (
	// errNoTokenStore is returned when the service has no token store to
	// revoke sessions in.
	errNoTokenStore = errors.New("user: no session store configured")
	// errNoRevokeQueue is returned when there is no task queue to run a
	// sign-everyone-out on.
	errNoRevokeQueue = errors.New("user: no session revoke queue configured")
)

// SessionRevokeQueue durably queues sign-everyone-out runs and reads back
// where one is.
type SessionRevokeQueue interface {
	EnqueueRevokeSessions(ctx context.Context, runID, actorID string) error
	RevokeSessionsRun(ctx context.Context, runID string) (*model.SessionRevocationRun, error)
}

// SetSessionRevokeQueue wires the durable queue sign-everyone-out runs on.
func (s *UserService) SetSessionRevokeQueue(q SessionRevokeQueue) { s.revokeQueue = q }

// revokeSessionsPayload is the task payload: who asked, so their own
// sessions are kept.
type revokeSessionsPayload struct {
	ActorID string `json:"actorID"`
}

// StartRevokeAllSessions queues a run that signs every account except the
// actor's out of every device, and returns it queued. The run is on the
// durable task queue, so a deploy or a crash mid-run does not leave it half
// done: asynq runs it again, and the re-run skips everyone already signed
// out. The handler enforces admin rights.
func (s *UserService) StartRevokeAllSessions(ctx context.Context, actorID string) (*model.SessionRevocationRun, error) {
	if s.revokeQueue == nil {
		return nil, errNoRevokeQueue
	}
	id := store.NewID()
	if err := s.revokeQueue.EnqueueRevokeSessions(ctx, id, actorID); err != nil {
		return nil, err
	}
	slog.WarnContext(ctx, "admin queued signing every account out", "actorID", actorID, "runID", id)
	return &model.SessionRevocationRun{ID: id, State: model.SessionRevocationQueued}, nil
}

// SessionRevocationRun reads where a queued run is; apperr.ErrNotFound once
// it is unknown or no longer retained.
func (s *UserService) SessionRevocationRun(ctx context.Context, runID string) (*model.SessionRevocationRun, error) {
	if s.revokeQueue == nil {
		return nil, errNoRevokeQueue
	}
	return s.revokeQueue.RevokeSessionsRun(ctx, runID)
}

// writeTaskResult stores a finished task's result in Redis, where the
// inspector reads it. A seam: only a worker gives a task its result writer.
var writeTaskResult = func(t *asynq.Task, b []byte) error {
	_, err := t.ResultWriter().Write(b)
	return err
}

// RevokeSessionsTaskHandler runs a queued sign-everyone-out and stores its
// result on the task, where SessionRevocationRun reads it. A run the worker
// stopped (shutdown, timeout) returns that error, so asynq runs it again
// rather than recording a partial result as finished.
func (s *UserService) RevokeSessionsTaskHandler() func(context.Context, *asynq.Task) error {
	return func(ctx context.Context, t *asynq.Task) error {
		var p revokeSessionsPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("revoke sessions payload: %v: %w", err, asynq.SkipRetry)
		}
		res, err := s.RevokeAllSessions(ctx, p.ActorID)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// The signing out is done either way: a lost result only costs the
		// admin page its numbers, so it is logged, not retried.
		if err := writeTaskResult(t, mustJSONBody(json.Marshal(res))); err != nil {
			slog.ErrorContext(ctx, "revoke all sessions: result not stored", "error", err)
		}
		return nil
	}
}

// RevokeAllSessions signs every account except the actor's out of every
// device. Each account's refresh tokens (rotated ones included) are deleted
// from its own index partition, never by scanning the table, so no session
// can renew; the account then gets auth.force_logout, which sends any open
// app to the login page now instead of when its access token expires. Bots
// hold no sessions and are skipped, and their access tokens, runner tokens
// and webhooks are other rows, so integrations keep working.
//
// A failed account is counted and logged; running it again retries it and
// skips everyone already signed out.
func (s *UserService) RevokeAllSessions(ctx context.Context, actorID string) (*model.SessionRevocation, error) {
	if s.tokens == nil {
		return nil, errNoTokenStore
	}

	var users []*model.User
	cursor := ""
	for {
		page, next, err := s.users.ListUsers(ctx, revokeAllPageSize, cursor)
		if err != nil {
			return nil, fmt.Errorf("user: list users: %w", err)
		}
		users = append(users, page...)
		if next == "" {
			break
		}
		cursor = next
	}

	var signedOut, sessions, failed atomic.Int64
	var g errgroup.Group
	g.SetLimit(revokeAllWorkers)
	for _, u := range users {
		if u.ID == actorID || u.IsBot {
			continue
		}
		g.Go(func() error {
			n, err := s.tokens.CountRefreshTokensForUser(ctx, u.ID)
			if err == nil && n > 0 {
				err = s.tokens.DeleteAllRefreshTokensForUser(ctx, u.ID)
			}
			if err != nil {
				slog.ErrorContext(ctx, "revoke all sessions: account failed", "userID", u.ID, "error", err)
				failed.Add(1)
				return nil
			}
			if n == 0 {
				return nil
			}
			events.Publish(ctx, s.publisher, pubsub.UserChannel(u.ID), events.EventForceLogout, map[string]any{
				"userID": u.ID,
				"reason": "revoked",
			})
			signedOut.Add(1)
			sessions.Add(int64(n))
			return nil
		})
	}
	_ = g.Wait()

	res := &model.SessionRevocation{
		SignedOut: int(signedOut.Load()),
		Sessions:  int(sessions.Load()),
		Failed:    int(failed.Load()),
	}
	slog.WarnContext(ctx, "admin signed every account out", "actorID", actorID,
		"signedOut", res.SignedOut, "sessions", res.Sessions, "failed", res.Failed)
	return res, nil
}

// EnqueueRevokeSessions queues a sign-everyone-out run on the app's one
// asynq producer, under runID so its state can be read back.
func (s *AsynqPushScheduler) EnqueueRevokeSessions(ctx context.Context, runID, actorID string) error {
	payload := mustJSONBody(json.Marshal(revokeSessionsPayload{ActorID: actorID}))
	if _, err := s.client.EnqueueContext(ctx, asynq.NewTask(TaskTypeRevokeSessions, payload),
		asynq.TaskID(runID),
		asynq.Queue(SessionsTaskQueue),
		asynq.MaxRetry(revokeSessionsMaxRetry),
		asynq.Timeout(revokeSessionsTaskTimeout),
		asynq.Retention(revokeSessionsRetention),
	); err != nil {
		return fmt.Errorf("revoke sessions: enqueue: %w", err)
	}
	return nil
}

// RevokeSessionsRun reads a queued run's state, and its result once done.
func (s *AsynqPushScheduler) RevokeSessionsRun(_ context.Context, runID string) (*model.SessionRevocationRun, error) {
	info, err := s.inspector.GetTaskInfo(SessionsTaskQueue, runID)
	if errors.Is(err, asynq.ErrTaskNotFound) || errors.Is(err, asynq.ErrQueueNotFound) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("revoke sessions: read run: %w", err)
	}
	return revokeSessionsRunOf(info), nil
}

// revokeSessionsRunOf maps an asynq task to the run the admin page shows.
func revokeSessionsRunOf(info *asynq.TaskInfo) *model.SessionRevocationRun {
	run := &model.SessionRevocationRun{ID: info.ID, State: model.SessionRevocationQueued}
	switch info.State {
	case asynq.TaskStateActive, asynq.TaskStateRetry:
		run.State = model.SessionRevocationRunning
	case asynq.TaskStateArchived:
		run.State = model.SessionRevocationFailed
	case asynq.TaskStateCompleted:
		run.State = model.SessionRevocationDone
		var res model.SessionRevocation
		if json.Unmarshal(info.Result, &res) == nil {
			run.Result = &res
		}
	}
	return run
}
