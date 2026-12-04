//go:build integration

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/apperr"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/hibiken/asynq"
)

// A queued run lands on its own queue under its ID with its retries,
// timeout and retention, and reads back as queued; an unknown ID is not
// found.
func TestEnqueueRevokeSessions(t *testing.T) {
	rdb := newAudienceRedis(t)
	sched := NewAsynqPushScheduler(rdb)
	t.Cleanup(func() { _ = sched.Close() })
	ctx := context.Background()

	if err := sched.EnqueueRevokeSessions(ctx, "run-1", "u-admin"); err != nil {
		t.Fatalf("EnqueueRevokeSessions: %v", err)
	}
	info, err := asynq.NewInspectorFromRedisClient(rdb).GetTaskInfo(SessionsTaskQueue, "run-1")
	if err != nil {
		t.Fatalf("GetTaskInfo: %v", err)
	}
	if info.Type != TaskTypeRevokeSessions || info.MaxRetry != revokeSessionsMaxRetry ||
		info.Timeout != revokeSessionsTaskTimeout || info.Retention != revokeSessionsRetention ||
		string(info.Payload) != `{"actorID":"u-admin"}` {
		t.Fatalf("task = %+v", info)
	}
	run, err := sched.RevokeSessionsRun(ctx, "run-1")
	if err != nil || run.ID != "run-1" || run.State != model.SessionRevocationQueued {
		t.Fatalf("run = %+v, %v; want run-1 queued", run, err)
	}
	if _, err := sched.RevokeSessionsRun(ctx, "nope"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("unknown run err = %v, want ErrNotFound", err)
	}
	if err := sched.EnqueueRevokeSessions(ctx, "run-1", "u-admin"); err == nil {
		t.Fatal("a second run under the same ID was queued")
	}
}

// Redis going away is an error, not "not found".
func TestRevokeSessionsRun_RedisDown(t *testing.T) {
	rdb := newAudienceRedis(t)
	sched := NewAsynqPushScheduler(rdb)
	_ = rdb.Close()
	if _, err := sched.RevokeSessionsRun(context.Background(), "run-1"); err == nil || errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("err = %v, want a read error", err)
	}
}

// End to end on a real worker: the queued run signs everyone but the admin
// out and the admin page reads it back done, with its counts.
func TestRevokeSessions_RunsOnTheWorker(t *testing.T) {
	rdb := newAudienceRedis(t)
	svc, tokens, _, _ := revokeFixture(t)
	sched := NewAsynqPushScheduler(rdb)
	t.Cleanup(func() { _ = sched.Close() })
	svc.SetSessionRevokeQueue(sched)

	worker := NewAsynqPushWorker(rdb, nil, AsynqPushWorkerConfig{
		Concurrency:     SessionsWorkerConcurrency,
		Queues:          map[string]int{SessionsTaskQueue: 1},
		ShutdownTimeout: 2 * time.Second,
	})
	worker.Handle(TaskTypeRevokeSessions, svc.RevokeSessionsTaskHandler())
	if err := worker.Start(); err != nil {
		t.Fatalf("worker start: %v", err)
	}
	t.Cleanup(worker.Shutdown)

	ctx := context.Background()
	run, err := svc.StartRevokeAllSessions(ctx, "u-admin")
	if err != nil {
		t.Fatalf("StartRevokeAllSessions: %v", err)
	}
	var got *model.SessionRevocationRun
	awaitCond(t, func() bool {
		got, err = svc.SessionRevocationRun(ctx, run.ID)
		return err == nil && got.State == model.SessionRevocationDone
	}, "the run to finish")
	if got.Result == nil || *got.Result != (model.SessionRevocation{SignedOut: 2, Sessions: 3}) {
		t.Fatalf("result = %+v, want 2 people, 3 sessions", got.Result)
	}
	tokens.mu.Lock()
	left := len(tokens.tokens)
	tokens.mu.Unlock()
	if left != 2 {
		t.Fatalf("%d tokens left, want the admin's and the bot's", left)
	}
}
