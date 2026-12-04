package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/agents"
	"github.com/DigitalTolk/ex/internal/model"
)

// hProjSrcUpstream stands in for CliffHub behind ProjectService and
// CodingTaskService.
type hProjSrcUpstream struct {
	enabled   bool
	status    agents.ProjectSourceStatus
	syncRes   *agents.ProjectSyncResult
	syncErr   error
	syncForce []bool
	accessErr error
}

func (u *hProjSrcUpstream) Enabled() bool                                            { return u.enabled }
func (u *hProjSrcUpstream) Save(context.Context, string, *model.CodingProject) error { return nil }
func (u *hProjSrcUpstream) EditURL(*model.CodingProject) string                      { return "" }
func (u *hProjSrcUpstream) Status() agents.ProjectSourceStatus                       { return u.status }
func (u *hProjSrcUpstream) Sync(_ context.Context, force bool) (*agents.ProjectSyncResult, error) {
	u.syncForce = append(u.syncForce, force)
	return u.syncRes, u.syncErr
}
func (u *hProjSrcUpstream) SaveScreen(context.Context, string, *model.CodingProject, *model.ProjectScreen, bool, bool) error {
	return nil
}
func (u *hProjSrcUpstream) DeleteScreenUpstream(context.Context, string, *model.CodingProject, *model.ProjectScreen) error {
	return nil
}
func (u *hProjSrcUpstream) SaveTheme(context.Context, string, *model.CodingProject, string, string) error {
	return nil
}
func (u *hProjSrcUpstream) CheckDevAccess(*model.CodingProject, *model.User) error {
	return u.accessErr
}

func (u *hProjSrcUpstream) OnAccessList(context.Context, string, *model.CodingProject) (bool, error) {
	return u.accessErr == nil, nil
}

func TestProjectHandler_Source(t *testing.T) {
	member, guest := model.SystemRoleMember, model.SystemRoleGuest

	t.Run("projects in ex alone", func(t *testing.T) {
		h, _ := projectHandlerFixture()
		rec := projectReq(t, h.Source, http.MethodGet, "", member, nil)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"source":null}` {
			t.Fatalf("source = %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("a disabled upstream counts as none", func(t *testing.T) {
		h, _ := projectHandlerFixture()
		h.projects.SetUpstream(&hProjSrcUpstream{})
		rec := projectReq(t, h.Source, http.MethodGet, "", member, nil)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"source":null}` {
			t.Fatalf("source = %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("CliffHub status", func(t *testing.T) {
		h, _ := projectHandlerFixture()
		at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
		h.projects.SetUpstream(&hProjSrcUpstream{enabled: true, status: agents.ProjectSourceStatus{
			Provider: "cliffhub", NewURL: "https://app.example.com/systems", LastSyncAt: &at, LastError: "timeout",
		}})
		rec := projectReq(t, h.Source, http.MethodGet, "", member, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("source = %d %s", rec.Code, rec.Body.String())
		}
		out := htaskCovDecode(t, rec)
		src, _ := out["source"].(map[string]any)
		if src["provider"] != "cliffhub" || src["newURL"] != "https://app.example.com/systems" ||
			src["lastSyncAt"] != "2026-11-30T09:00:00Z" || src["lastError"] != "timeout" {
			t.Fatalf("source = %v", out)
		}
	})
	t.Run("guests may not read it", func(t *testing.T) {
		h, _ := projectHandlerFixture()
		rec := projectReq(t, h.Source, http.MethodGet, "", guest, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("guest source = %d %s", rec.Code, rec.Body.String())
		}
	})
}

func TestProjectHandler_Sync(t *testing.T) {
	member, guest := model.SystemRoleMember, model.SystemRoleGuest

	t.Run("forced sync result", func(t *testing.T) {
		h, _ := projectHandlerFixture()
		up := &hProjSrcUpstream{enabled: true, syncRes: &agents.ProjectSyncResult{Created: []string{"shop"}, Unchanged: 2}}
		h.projects.SetUpstream(up)
		rec := projectReq(t, h.Sync, http.MethodPost, "", member, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("sync = %d %s", rec.Code, rec.Body.String())
		}
		out := htaskCovDecode(t, rec)
		res, _ := out["result"].(map[string]any)
		if created, _ := res["created"].([]any); len(created) != 1 || created[0] != "shop" || res["unchanged"] != float64(2) {
			t.Fatalf("result = %v", out)
		}
		if len(up.syncForce) != 1 || !up.syncForce[0] {
			t.Fatalf("Sync calls = %v, want one forced", up.syncForce)
		}
	})
	t.Run("projects in ex alone cannot sync", func(t *testing.T) {
		h, _ := projectHandlerFixture()
		rec := projectReq(t, h.Sync, http.MethodPost, "", member, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("sync without upstream = %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("upstream failure", func(t *testing.T) {
		h, _ := projectHandlerFixture()
		h.projects.SetUpstream(&hProjSrcUpstream{enabled: true, syncErr: errors.New("cliffhub down")})
		rec := projectReq(t, h.Sync, http.MethodPost, "", member, nil)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("failing sync = %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("guests may not sync", func(t *testing.T) {
		h, _ := projectHandlerFixture()
		up := &hProjSrcUpstream{enabled: true}
		h.projects.SetUpstream(up)
		rec := projectReq(t, h.Sync, http.MethodPost, "", guest, nil)
		if rec.Code != http.StatusForbidden || len(up.syncForce) != 0 {
			t.Fatalf("guest sync = %d %s (calls %v)", rec.Code, rec.Body.String(), up.syncForce)
		}
	})
}

func TestHtaskCovCreateCheck(t *testing.T) {
	const url = "/api/v1/agent/run/coding-task"
	body := `{"check": true, "project": "Booking Portal", "title": "T", "goal": "g",
		"repos": [{"path": "dt/portal-web", "role": "frontend"}, {"path": "dt/portal-api", "role": "backend"}]}`

	t.Run("CliffHub off: reports the repos and creates nothing", func(t *testing.T) {
		fx := newHtaskCovFixture(t)
		fx.seedRun(t, "run-1", "u-alice", "")
		fx.makeAdmin("u-alice") // without CliffHub only an admin may add a new project
		fx.svc.SetProjectUpstream(&hProjSrcUpstream{})
		rec := httptest.NewRecorder()
		fx.h.Create(rec, htaskCovReq(http.MethodPost, url, body, "u-alice", "run-1"))
		if rec.Code != http.StatusOK {
			t.Fatalf("check = %d %s", rec.Code, rec.Body.String())
		}
		out := htaskCovDecode(t, rec)
		repos, _ := out["repos"].([]any)
		if out["check"] != true || out["project_key"] != "booking-portal" || len(repos) != 2 {
			t.Fatalf("check response = %v", out)
		}
		if got := fmt.Sprint(repos); got != "[map[path:dt/portal-web role:frontend] map[path:dt/portal-api role:backend]]" {
			t.Fatalf("repos = %s", got)
		}
		if len(fx.tasks.tasks) != 0 || len(fx.tasks.projects) != 0 || len(fx.chans.channels) != 0 {
			t.Fatalf("a check created something: tasks %v, projects %v, channels %v",
				fx.tasks.tasks, fx.tasks.projects, fx.chans.channels)
		}
	})

	t.Run("CliffHub off: a member may not check a new project", func(t *testing.T) {
		fx := newHtaskCovFixture(t)
		fx.seedRun(t, "run-1", "u-alice", "")
		fx.svc.SetProjectUpstream(&hProjSrcUpstream{})
		rec := httptest.NewRecorder()
		fx.h.Create(rec, htaskCovReq(http.MethodPost, url, body, "u-alice", "run-1"))
		resp := rec.Body.String() // htaskCovErrCode drains it
		if rec.Code != http.StatusForbidden || htaskCovErrCode(t, rec) != "no_dev_access" ||
			!strings.Contains(resp, "only an admin can add one") {
			t.Fatalf("member check of a new project = %d %s", rec.Code, resp)
		}
		if len(fx.tasks.projects) != 0 {
			t.Fatal("a refused check must create nothing")
		}
	})

	for _, admin := range []bool{true, false} {
		t.Run(fmt.Sprintf("CliffHub on: a new project is refused (admin %v)", admin), func(t *testing.T) {
			fx := newHtaskCovFixture(t)
			fx.seedRun(t, "run-1", "u-alice", "")
			if admin {
				fx.makeAdmin("u-alice")
			}
			fx.svc.SetProjectUpstream(&hProjSrcUpstream{enabled: true})
			rec := httptest.NewRecorder()
			fx.h.Create(rec, htaskCovReq(http.MethodPost, url, body, "u-alice", "run-1"))
			resp := rec.Body.String() // htaskCovErrCode drains it
			if rec.Code != http.StatusNotFound || htaskCovErrCode(t, rec) != "project_not_found" ||
				!strings.Contains(resp, "Projects come from CliffHub here") {
				t.Fatalf("check of a project CliffHub lacks = %d %s", rec.Code, resp)
			}
			if len(fx.tasks.tasks) != 0 || len(fx.tasks.projects) != 0 || len(fx.chans.channels) != 0 {
				t.Fatal("a refused check must create nothing")
			}
		})
	}

	t.Run("no dev access is refused with its own code", func(t *testing.T) {
		fx := newHtaskCovFixture(t)
		fx.seedRun(t, "run-1", "u-alice", "")
		fx.makeAdmin("u-alice") // so the access list is what refuses her
		fx.tasks.projects["booking-portal"] = &model.CodingProject{Key: "booking-portal", Name: "Booking Portal", SystemID: "sys-bp",
			Repos: []model.ProjectRepo{{Path: "dt/portal-web", Role: model.RepoRoleFrontend}}}
		fx.svc.SetProjectUpstream(&hProjSrcUpstream{enabled: true,
			accessErr: fmt.Errorf("%w: Alice is not on the list, ask the owner", agents.ErrNoDevAccess)})
		rec := httptest.NewRecorder()
		fx.h.Create(rec, htaskCovReq(http.MethodPost, url, body, "u-alice", "run-1"))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("check without access = %d %s", rec.Code, rec.Body.String())
		}
		out := htaskCovDecode(t, rec)
		e, _ := out["error"].(map[string]any)
		if e["code"] != "no_dev_access" || !strings.Contains(fmt.Sprint(e["message"]), "Alice is not on the list") {
			t.Fatalf("error = %v", out)
		}
	})
}
