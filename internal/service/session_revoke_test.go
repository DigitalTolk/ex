package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/pubsub"
	"github.com/hibiken/asynq"
)

// revokeUserPages serves its users one to a page, so a run must follow the
// cursor to see them all.
type revokeUserPages struct {
	*mockUserStore
	order []string
	calls []string
}

func (p *revokeUserPages) ListUsers(_ context.Context, _ int, cursor string) ([]*model.User, string, error) {
	p.calls = append(p.calls, cursor)
	i := 0
	if cursor != "" {
		i = slices.Index(p.order, cursor) + 1
	}
	next := ""
	if i+1 < len(p.order) {
		next = p.order[i]
	}
	return []*model.User{p.users[p.order[i]]}, next, nil
}

func revokeFixture(t *testing.T) (*UserService, *mockTokenStore, *mockPublisher, *revokeUserPages) {
	t.Helper()
	users := newMockUserStore()
	for _, u := range []*model.User{
		{ID: "u-admin", SystemRole: model.SystemRoleAdmin},
		{ID: "u-alice"},
		{ID: "u-bob"},
		{ID: "u-idle"},
		{ID: "bot-hook", IsBot: true},
	} {
		users.users[u.ID] = u
	}
	paged := &revokeUserPages{mockUserStore: users, order: []string{"u-admin", "u-alice", "u-bob", "u-idle", "bot-hook"}}
	tokens := newMockTokenStore()
	for hash, userID := range map[string]string{
		"admin-1": "u-admin",
		"alice-1": "u-alice", "alice-2": "u-alice",
		"bob-1": "u-bob",
		"bot-1": "bot-hook",
	} {
		tokens.tokens[hash] = &model.RefreshToken{TokenHash: hash, UserID: userID}
	}
	pub := newMockPublisher()
	svc := NewUserService(paged, nil, nil, pub)
	svc.SetTokenStore(tokens)
	return svc, tokens, pub, paged
}

func forceLogoutChannels(pub *mockPublisher) []string {
	pub.mu.Lock()
	defer pub.mu.Unlock()
	var out []string
	for _, p := range pub.published {
		if p.event.Type == "auth.force_logout" {
			out = append(out, p.channel)
		}
	}
	slices.Sort(out)
	return out
}

func remainingTokens(tokens *mockTokenStore) []string {
	var out []string
	for hash := range tokens.tokens {
		out = append(out, hash)
	}
	slices.Sort(out)
	return out
}

// Every account but the admin's loses every session and is told to log out
// now; the admin, a bot, and an account with no session are left alone.
func TestUserService_RevokeAllSessions_SignsOutEveryoneButTheActor(t *testing.T) {
	svc, tokens, pub, paged := revokeFixture(t)

	res, err := svc.RevokeAllSessions(context.Background(), "u-admin")
	if err != nil {
		t.Fatalf("RevokeAllSessions: %v", err)
	}
	if want := (model.SessionRevocation{SignedOut: 2, Sessions: 3}); *res != want {
		t.Fatalf("result = %+v, want %+v", *res, want)
	}
	if want := []string{"admin-1", "bot-1"}; !slices.Equal(remainingTokens(tokens), want) {
		t.Fatalf("tokens left = %v, want %v", remainingTokens(tokens), want)
	}
	want := []string{pubsub.UserChannel("u-alice"), pubsub.UserChannel("u-bob")}
	slices.Sort(want)
	if got := forceLogoutChannels(pub); !slices.Equal(got, want) {
		t.Fatalf("force_logout went to %v, want %v", got, want)
	}
	if want := []string{"", "u-admin", "u-alice", "u-bob", "u-idle"}; !slices.Equal(paged.calls, want) {
		t.Fatalf("list cursors = %v, want %v (every page followed)", paged.calls, want)
	}
}

// A failing account is counted and keeps its session for a retry; the rest
// of the run still signs everyone else out.
func TestUserService_RevokeAllSessions_AFailedAccountDoesNotStopTheRun(t *testing.T) {
	for name, fail := range map[string]func(*mockTokenStore){
		"count":  func(m *mockTokenStore) { m.countErrFor = map[string]error{"u-alice": errors.New("boom")} },
		"delete": func(m *mockTokenStore) { m.deleteAllErrFor = map[string]error{"u-alice": errors.New("boom")} },
	} {
		t.Run(name, func(t *testing.T) {
			svc, tokens, pub, _ := revokeFixture(t)
			fail(tokens)

			res, err := svc.RevokeAllSessions(context.Background(), "u-admin")
			if err != nil {
				t.Fatalf("RevokeAllSessions: %v", err)
			}
			if want := (model.SessionRevocation{SignedOut: 1, Sessions: 1, Failed: 1}); *res != want {
				t.Fatalf("result = %+v, want %+v", *res, want)
			}
			if got := forceLogoutChannels(pub); !slices.Equal(got, []string{pubsub.UserChannel("u-bob")}) {
				t.Fatalf("force_logout went to %v, want only u-bob (a failed account is not told it is out)", got)
			}
		})
	}
}

func TestUserService_RevokeAllSessions_ListFailureRevokesNothing(t *testing.T) {
	users := newMockUserStore()
	users.listErr = errors.New("boom")
	tokens := newMockTokenStore()
	tokens.tokens["t"] = &model.RefreshToken{TokenHash: "t", UserID: "u-alice"}
	svc := NewUserService(users, nil, nil, newMockPublisher())
	svc.SetTokenStore(tokens)

	if _, err := svc.RevokeAllSessions(context.Background(), "u-admin"); err == nil {
		t.Fatal("expected the list error")
	}
	if len(tokens.tokens) != 1 {
		t.Fatal("a failed user list must revoke nothing")
	}
}

func TestUserService_RevokeAllSessions_NeedsATokenStore(t *testing.T) {
	svc := NewUserService(newMockUserStore(), nil, nil, nil)
	if _, err := svc.RevokeAllSessions(context.Background(), "u-admin"); !errors.Is(err, errNoTokenStore) {
		t.Fatalf("err = %v, want errNoTokenStore", err)
	}
}

// fakeRevokeQueue records the runs queued on it and serves one back.
type fakeRevokeQueue struct {
	enqueued [][2]string // runID, actorID
	err      error
	run      *model.SessionRevocationRun
}

func (q *fakeRevokeQueue) EnqueueRevokeSessions(_ context.Context, runID, actorID string) error {
	q.enqueued = append(q.enqueued, [2]string{runID, actorID})
	return q.err
}

func (q *fakeRevokeQueue) RevokeSessionsRun(_ context.Context, runID string) (*model.SessionRevocationRun, error) {
	if q.err != nil {
		return nil, q.err
	}
	return q.run, nil
}

// Clicking the button only queues the run; nobody is signed out yet.
func TestUserService_StartRevokeAllSessions_QueuesARun(t *testing.T) {
	svc, tokens, _, _ := revokeFixture(t)
	q := &fakeRevokeQueue{}
	svc.SetSessionRevokeQueue(q)

	run, err := svc.StartRevokeAllSessions(context.Background(), "u-admin")
	if err != nil {
		t.Fatalf("StartRevokeAllSessions: %v", err)
	}
	if run.ID == "" || run.State != model.SessionRevocationQueued || run.Result != nil {
		t.Fatalf("run = %+v, want a queued run with an ID", run)
	}
	if len(q.enqueued) != 1 || q.enqueued[0] != [2]string{run.ID, "u-admin"} {
		t.Fatalf("enqueued = %v, want the run under its ID, for the admin", q.enqueued)
	}
	if len(tokens.tokens) != 5 {
		t.Fatal("queueing a run revoked sessions on the spot")
	}
}

func TestUserService_StartRevokeAllSessions_EnqueueFailure(t *testing.T) {
	svc, _, _, _ := revokeFixture(t)
	svc.SetSessionRevokeQueue(&fakeRevokeQueue{err: errors.New("redis down")})
	if _, err := svc.StartRevokeAllSessions(context.Background(), "u-admin"); err == nil {
		t.Fatal("expected the enqueue error")
	}
}

func TestUserService_SessionRevocationRun(t *testing.T) {
	svc, _, _, _ := revokeFixture(t)
	want := &model.SessionRevocationRun{ID: "r1", State: model.SessionRevocationRunning}
	svc.SetSessionRevokeQueue(&fakeRevokeQueue{run: want})
	got, err := svc.SessionRevocationRun(context.Background(), "r1")
	if err != nil || got != want {
		t.Fatalf("run = %+v, %v; want %+v", got, err, want)
	}
}

func TestUserService_RevokeSessions_NeedsAQueue(t *testing.T) {
	svc := NewUserService(newMockUserStore(), nil, nil, nil)
	if _, err := svc.StartRevokeAllSessions(context.Background(), "u-admin"); !errors.Is(err, errNoRevokeQueue) {
		t.Fatalf("start err = %v, want errNoRevokeQueue", err)
	}
	if _, err := svc.SessionRevocationRun(context.Background(), "r1"); !errors.Is(err, errNoRevokeQueue) {
		t.Fatalf("run err = %v, want errNoRevokeQueue", err)
	}
}

// captureTaskResult swaps the result writer for one that keeps what the
// handler stored.
func captureTaskResult(t *testing.T, err error) *[]byte {
	t.Helper()
	var got []byte
	orig := writeTaskResult
	t.Cleanup(func() { writeTaskResult = orig })
	writeTaskResult = func(_ *asynq.Task, b []byte) error {
		got = b
		return err
	}
	return &got
}

func revokeTask(actorID string) *asynq.Task {
	return asynq.NewTask(TaskTypeRevokeSessions, mustJSONBody(json.Marshal(revokeSessionsPayload{ActorID: actorID})))
}

// The worker signs everyone but the admin out and stores the counts the
// admin page shows.
func TestUserService_RevokeSessionsTask_SignsEveryoneOutAndStoresTheResult(t *testing.T) {
	svc, tokens, _, _ := revokeFixture(t)
	stored := captureTaskResult(t, nil)

	if err := svc.RevokeSessionsTaskHandler()(context.Background(), revokeTask("u-admin")); err != nil {
		t.Fatalf("handler: %v", err)
	}
	if want := []string{"admin-1", "bot-1"}; !slices.Equal(remainingTokens(tokens), want) {
		t.Fatalf("tokens left = %v, want %v", remainingTokens(tokens), want)
	}
	var res model.SessionRevocation
	if err := json.Unmarshal(*stored, &res); err != nil || res != (model.SessionRevocation{SignedOut: 2, Sessions: 3}) {
		t.Fatalf("stored result = %s (%v)", *stored, err)
	}
}

// The signing out happened; a result Redis would not take is logged and the
// run still counts as done, so it is not run again.
func TestUserService_RevokeSessionsTask_ALostResultIsNotARetry(t *testing.T) {
	svc, tokens, _, _ := revokeFixture(t)
	captureTaskResult(t, errors.New("redis down"))

	if err := svc.RevokeSessionsTaskHandler()(context.Background(), revokeTask("u-admin")); err != nil {
		t.Fatalf("handler = %v, want nil", err)
	}
	if len(tokens.tokens) != 2 {
		t.Fatalf("%d tokens left, want the admin's and the bot's", len(tokens.tokens))
	}
}

// A run the worker stopped part way (shutdown, timeout) returns the error,
// so asynq runs it again instead of recording a partial result as done.
func TestUserService_RevokeSessionsTask_AStoppedRunIsRetried(t *testing.T) {
	svc, _, _, _ := revokeFixture(t)
	stored := captureTaskResult(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := svc.RevokeSessionsTaskHandler()(ctx, revokeTask("u-admin")); !errors.Is(err, context.Canceled) {
		t.Fatalf("handler = %v, want context.Canceled", err)
	}
	if *stored != nil {
		t.Fatal("a stopped run stored a result")
	}
}

func TestUserService_RevokeSessionsTask_ListFailureIsRetried(t *testing.T) {
	users := newMockUserStore()
	users.listErr = errors.New("boom")
	svc := NewUserService(users, nil, nil, newMockPublisher())
	svc.SetTokenStore(newMockTokenStore())
	captureTaskResult(t, nil)

	if err := svc.RevokeSessionsTaskHandler()(context.Background(), revokeTask("u-admin")); err == nil || errors.Is(err, asynq.SkipRetry) {
		t.Fatalf("handler = %v, want a retryable error", err)
	}
}

func TestUserService_RevokeSessionsTask_BadPayloadIsNotRetried(t *testing.T) {
	svc, tokens, _, _ := revokeFixture(t)
	err := svc.RevokeSessionsTaskHandler()(context.Background(), asynq.NewTask(TaskTypeRevokeSessions, []byte("{")))
	if !errors.Is(err, asynq.SkipRetry) {
		t.Fatalf("handler = %v, want SkipRetry", err)
	}
	if len(tokens.tokens) != 5 {
		t.Fatal("a bad payload revoked sessions")
	}
}

// The admin page sees the asynq task as queued, running, done (with its
// counts) or failed.
func TestRevokeSessionsRunOf(t *testing.T) {
	done := mustJSONBody(json.Marshal(model.SessionRevocation{SignedOut: 4, Sessions: 9, Failed: 1}))
	cases := []struct {
		name   string
		info   asynq.TaskInfo
		state  model.SessionRevocationState
		result *model.SessionRevocation
	}{
		{"pending", asynq.TaskInfo{State: asynq.TaskStatePending}, model.SessionRevocationQueued, nil},
		{"scheduled", asynq.TaskInfo{State: asynq.TaskStateScheduled}, model.SessionRevocationQueued, nil},
		{"active", asynq.TaskInfo{State: asynq.TaskStateActive}, model.SessionRevocationRunning, nil},
		{"retry", asynq.TaskInfo{State: asynq.TaskStateRetry}, model.SessionRevocationRunning, nil},
		{"archived", asynq.TaskInfo{State: asynq.TaskStateArchived}, model.SessionRevocationFailed, nil},
		{"completed", asynq.TaskInfo{State: asynq.TaskStateCompleted, Result: done}, model.SessionRevocationDone,
			&model.SessionRevocation{SignedOut: 4, Sessions: 9, Failed: 1}},
		{"completed, result lost", asynq.TaskInfo{State: asynq.TaskStateCompleted}, model.SessionRevocationDone, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.info.ID = "r1"
			run := revokeSessionsRunOf(&tc.info)
			if run.ID != "r1" || run.State != tc.state {
				t.Fatalf("run = %+v, want state %q", run, tc.state)
			}
			if (run.Result == nil) != (tc.result == nil) || (run.Result != nil && *run.Result != *tc.result) {
				t.Fatalf("result = %+v, want %+v", run.Result, tc.result)
			}
		})
	}
}
