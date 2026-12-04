package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DigitalTolk/ex/internal/apperr"
	"github.com/DigitalTolk/ex/internal/auth"
	"github.com/DigitalTolk/ex/internal/middleware"
	"github.com/DigitalTolk/ex/internal/model"
)

// stubRevokeQueue records queued runs and serves back a fixed one.
type stubRevokeQueue struct {
	actors []string
	run    *model.SessionRevocationRun
	err    error
}

func (q *stubRevokeQueue) EnqueueRevokeSessions(_ context.Context, _, actorID string) error {
	q.actors = append(q.actors, actorID)
	return nil
}

func (q *stubRevokeQueue) RevokeSessionsRun(_ context.Context, runID string) (*model.SessionRevocationRun, error) {
	if q.err != nil {
		return nil, q.err
	}
	return &model.SessionRevocationRun{ID: runID, State: q.run.State, Result: q.run.Result}, nil
}

func serveRevoke(t *testing.T, jwtMgr *auth.JWTManager, h http.HandlerFunc, pattern, method, path string, caller *model.User) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(pattern, middleware.Auth(jwtMgr)(h))
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Authorization", "Bearer "+makeTokenForUser(jwtMgr, caller))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestUserHandler_RevokeAllSessions(t *testing.T) {
	h, userStore, jwtMgr := setupUserHandler(t)
	q := &stubRevokeQueue{run: &model.SessionRevocationRun{
		State:  model.SessionRevocationDone,
		Result: &model.SessionRevocation{SignedOut: 3, Sessions: 7},
	}}
	h.userSvc.SetSessionRevokeQueue(q)

	admin := &model.User{ID: "u-adm-rv", Email: "a@x.com", SystemRole: model.SystemRoleAdmin}
	member := &model.User{ID: "u-mem-rv", Email: "m@x.com", SystemRole: model.SystemRoleMember}
	userStore.users[admin.ID] = admin
	userStore.users[member.ID] = member

	start := func(caller *model.User) *httptest.ResponseRecorder {
		return serveRevoke(t, jwtMgr, h.RevokeAllSessions, "POST /api/v1/admin/sessions/revoke",
			http.MethodPost, "/api/v1/admin/sessions/revoke", caller)
	}
	status := func(caller *model.User) *httptest.ResponseRecorder {
		return serveRevoke(t, jwtMgr, h.SessionRevocationRun, "GET /api/v1/admin/sessions/revoke/{id}",
			http.MethodGet, "/api/v1/admin/sessions/revoke/run-9", caller)
	}

	t.Run("a member can neither start a run nor read one", func(t *testing.T) {
		if rec := start(member); rec.Code != http.StatusForbidden {
			t.Fatalf("start status = %d, want 403", rec.Code)
		}
		if rec := status(member); rec.Code != http.StatusForbidden {
			t.Fatalf("read status = %d, want 403", rec.Code)
		}
		if len(q.actors) != 0 {
			t.Fatal("a refused call queued a run")
		}
	})

	t.Run("an admin queues a run for themselves to be kept", func(t *testing.T) {
		rec := start(admin)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202 (body: %s)", rec.Code, rec.Body.String())
		}
		var run model.SessionRevocationRun
		if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if run.ID == "" || run.State != model.SessionRevocationQueued {
			t.Fatalf("run = %+v, want a queued run", run)
		}
		if len(q.actors) != 1 || q.actors[0] != admin.ID {
			t.Fatalf("queued for %v, want the admin", q.actors)
		}
	})

	t.Run("an admin reads a run back with its result", func(t *testing.T) {
		rec := status(admin)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
		}
		var run model.SessionRevocationRun
		if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if run.ID != "run-9" || run.State != model.SessionRevocationDone || run.Result == nil || run.Result.SignedOut != 3 {
			t.Fatalf("run = %+v", run)
		}
	})

	t.Run("a run no longer kept is not found", func(t *testing.T) {
		q.err = apperr.ErrNotFound
		t.Cleanup(func() { q.err = nil })
		if rec := status(admin); rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
	})
}

func TestUserHandler_RevokeAllSessions_NoQueue(t *testing.T) {
	h, _, jwtMgr := setupUserHandler(t) // no queue wired
	admin := &model.User{ID: "u-adm-rv2", Email: "a@x.com", SystemRole: model.SystemRoleAdmin}
	if rec := serveRevoke(t, jwtMgr, h.RevokeAllSessions, "POST /x", http.MethodPost, "/x", admin); rec.Code != http.StatusInternalServerError {
		t.Fatalf("start status = %d, want 500", rec.Code)
	}
	if rec := serveRevoke(t, jwtMgr, h.SessionRevocationRun, "GET /x/{id}", http.MethodGet, "/x/r1", admin); rec.Code != http.StatusInternalServerError {
		t.Fatalf("read status = %d, want 500", rec.Code)
	}
}
