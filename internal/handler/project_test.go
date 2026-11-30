package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/agents"
	"github.com/DigitalTolk/ex/internal/middleware"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/store"
)

// ---------------------------------------------------------------- fakes

type hProjectStore struct {
	projects map[string]*model.CodingProject
	screens  map[string]*model.ProjectScreen
	failList bool
}

func newHProjectStore() *hProjectStore {
	return &hProjectStore{projects: map[string]*model.CodingProject{}, screens: map[string]*model.ProjectScreen{}}
}

func (s *hProjectStore) CreateProject(_ context.Context, p *model.CodingProject) error {
	if _, ok := s.projects[p.Key]; ok {
		return store.ErrAlreadyExists
	}
	s.projects[p.Key] = p
	return nil
}
func (s *hProjectStore) UpdateProject(_ context.Context, p *model.CodingProject) error {
	s.projects[p.Key] = p
	return nil
}
func (s *hProjectStore) GetProject(_ context.Context, key string) (*model.CodingProject, error) {
	if p, ok := s.projects[key]; ok {
		cp := *p
		return &cp, nil
	}
	return nil, store.ErrNotFound
}
func (s *hProjectStore) ListProjects(context.Context) ([]*model.CodingProject, error) {
	if s.failList {
		return nil, errors.New("dynamo down")
	}
	var out []*model.CodingProject
	for _, p := range s.projects {
		out = append(out, p)
	}
	return out, nil
}
func (s *hProjectStore) DeleteProject(_ context.Context, key string) error {
	delete(s.projects, key)
	return nil
}
func (s *hProjectStore) PutScreen(_ context.Context, sc *model.ProjectScreen) error {
	cp := *sc
	s.screens[sc.ID] = &cp
	return nil
}
func (s *hProjectStore) GetScreen(_ context.Context, key, id string) (*model.ProjectScreen, error) {
	if sc, ok := s.screens[id]; ok && sc.ProjectKey == key {
		cp := *sc
		return &cp, nil
	}
	return nil, store.ErrNotFound
}
func (s *hProjectStore) ListScreens(_ context.Context, key string) ([]*model.ProjectScreen, error) {
	var out []*model.ProjectScreen
	for _, sc := range s.screens {
		if sc.ProjectKey == key {
			out = append(out, sc)
		}
	}
	return out, nil
}
func (s *hProjectStore) DeleteScreen(_ context.Context, _, id string) error {
	delete(s.screens, id)
	return nil
}
func (s *hProjectStore) PutProjectTheme(context.Context, *model.ProjectTheme) error { return nil }
func (s *hProjectStore) GetProjectTheme(context.Context, string) (*model.ProjectTheme, error) {
	return nil, store.ErrNotFound
}
func (s *hProjectStore) DeleteProjectTheme(context.Context, string) error { return nil }

type hProjectAtts struct{ byID map[string]*model.Attachment }

func (a *hProjectAtts) Get(_ context.Context, id string) (*model.Attachment, error) {
	if x, ok := a.byID[id]; ok {
		return x, nil
	}
	return nil, store.ErrNotFound
}
func (a *hProjectAtts) ValidateForUse(context.Context, string) error { return nil }
func (a *hProjectAtts) AddRef(context.Context, string, string) error { return nil }
func (a *hProjectAtts) RemoveRef(context.Context, string, string) error {
	return nil
}
func (a *hProjectAtts) LoadForPreview(_ context.Context, ids []string) []*model.Attachment {
	var out []*model.Attachment
	for _, id := range ids {
		if x, ok := a.byID[id]; ok {
			out = append(out, x)
		}
	}
	return out
}

func projectHandlerFixture() (*ProjectHandler, *hProjectStore) {
	st := newHProjectStore()
	atts := &hProjectAtts{byID: map[string]*model.Attachment{
		"img": {ID: "img", CreatedBy: "u-alice", ContentType: "image/png", Size: 10, URL: "/m/img"},
	}}
	return NewProjectHandler(agents.NewProjectService(st, atts)), st
}

func projectReq(t *testing.T, h http.HandlerFunc, method, body string, role model.SystemRole, path map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, "/x", rd)
	if role != "" {
		req = req.WithContext(middleware.ContextWithClaims(req.Context(), &model.TokenClaims{UserID: "u-alice", SystemRole: role}))
	}
	for k, v := range path {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func wantProjectStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d: %s", rec.Code, status, rec.Body.String())
	}
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return m
}

// The whole Projects page flow through the handlers, as the admin who adds
// the project: create → add screen → get → patch → edit screen → delete
// screen → delete project.
func TestProjectHandler_Lifecycle(t *testing.T) {
	h, st := projectHandlerFixture()
	admin := model.SystemRoleAdmin
	key := map[string]string{"key": "acme"}

	m := wantProjectStatus(t, projectReq(t, h.Create, http.MethodPost, `{"name":"Acme","appURL":"https://acme.example.com"}`, admin, nil), http.StatusCreated)
	if m["project"].(map[string]any)["key"] != "acme" {
		t.Fatalf("create: %v", m)
	}
	m = wantProjectStatus(t, projectReq(t, h.AddScreen, http.MethodPost, `{"page":"Home","description":"Landing","attachmentID":"img"}`, admin, key), http.StatusCreated)
	screenID := m["screen"].(map[string]any)["id"].(string)

	m = wantProjectStatus(t, projectReq(t, h.Get, http.MethodGet, "", admin, key), http.StatusOK)
	if m["canManage"] != true || m["canEdit"] != true || len(m["screens"].([]any)) != 1 || m["screens"].([]any)[0].(map[string]any)["imageURL"] != "/m/img" {
		t.Fatalf("get: %v", m)
	}
	m = wantProjectStatus(t, projectReq(t, h.List, http.MethodGet, "", admin, nil), http.StatusOK)
	if p := m["projects"].([]any)[0].(map[string]any); p["screenCount"] != float64(1) {
		t.Fatalf("list: %v", m)
	}
	m = wantProjectStatus(t, projectReq(t, h.Update, http.MethodPatch, `{"designNotes":"Font: Inter"}`, admin, key), http.StatusOK)
	if m["project"].(map[string]any)["designNotes"] != "Font: Inter" {
		t.Fatalf("update: %v", m)
	}
	sk := map[string]string{"key": "acme", "id": screenID}
	m = wantProjectStatus(t, projectReq(t, h.UpdateScreen, http.MethodPatch, `{"viewport":"mobile"}`, admin, sk), http.StatusOK)
	if m["screen"].(map[string]any)["viewport"] != "mobile" {
		t.Fatalf("update screen: %v", m)
	}
	wantProjectStatus(t, projectReq(t, h.DeleteScreen, http.MethodDelete, "", admin, sk), http.StatusNoContent)
	if len(st.screens) != 0 {
		t.Fatal("screen not deleted")
	}
	wantProjectStatus(t, projectReq(t, h.Delete, http.MethodDelete, "", admin, key), http.StatusNoContent)
	if len(st.projects) != 0 {
		t.Fatal("project not deleted")
	}
}

func TestProjectHandler_Errors(t *testing.T) {
	h, st := projectHandlerFixture()
	admin, member, guest := model.SystemRoleAdmin, model.SystemRoleMember, model.SystemRoleGuest
	key := map[string]string{"key": "acme"}
	sk := map[string]string{"key": "acme", "id": "nope"}
	wantProjectStatus(t, projectReq(t, h.Create, http.MethodPost, `{"name":"Acme"}`, admin, nil), http.StatusCreated)

	cases := []struct {
		name   string
		h      http.HandlerFunc
		method string
		body   string
		role   model.SystemRole
		path   map[string]string
		status int
	}{
		{"list as guest", h.List, http.MethodGet, "", guest, nil, http.StatusForbidden},
		{"get missing", h.Get, http.MethodGet, "", member, map[string]string{"key": "nope"}, http.StatusNotFound},
		{"create bad json", h.Create, http.MethodPost, `{`, admin, nil, http.StatusBadRequest},
		{"create unknown field", h.Create, http.MethodPost, `{"name":"X","bogus":1}`, admin, nil, http.StatusBadRequest},
		{"create duplicate", h.Create, http.MethodPost, `{"name":"ACME"}`, admin, nil, http.StatusConflict},
		{"create as member", h.Create, http.MethodPost, `{"name":"Other"}`, member, nil, http.StatusForbidden},
		{"create invalid", h.Create, http.MethodPost, `{"name":"X","appURL":"nope"}`, admin, nil, http.StatusBadRequest},
		{"update bad json", h.Update, http.MethodPatch, `[`, admin, key, http.StatusBadRequest},
		{"update missing", h.Update, http.MethodPatch, `{}`, admin, map[string]string{"key": "nope"}, http.StatusNotFound},
		{"delete as guest", h.Delete, http.MethodDelete, "", guest, key, http.StatusForbidden},
		{"add screen bad json", h.AddScreen, http.MethodPost, `x`, admin, key, http.StatusBadRequest},
		{"add screen invalid", h.AddScreen, http.MethodPost, `{"page":"P"}`, admin, key, http.StatusBadRequest},
		{"update screen bad json", h.UpdateScreen, http.MethodPatch, `x`, admin, sk, http.StatusBadRequest},
		{"update screen missing", h.UpdateScreen, http.MethodPatch, `{}`, admin, sk, http.StatusNotFound},
		{"delete screen missing", h.DeleteScreen, http.MethodDelete, "", admin, sk, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantProjectStatus(t, projectReq(t, tc.h, tc.method, tc.body, tc.role, tc.path), tc.status)
		})
	}

	st.failList = true
	wantProjectStatus(t, projectReq(t, h.List, http.MethodGet, "", member, nil), http.StatusInternalServerError)
	// No claims at all: the service refuses the anonymous caller.
	wantProjectStatus(t, projectReq(t, h.List, http.MethodGet, "", "", nil), http.StatusForbidden)
}

// Who may change a project, through the handlers: only an admin adds one; a
// project only ex holds is edited by its creator or an admin; a CliffHub
// project by the people on its access list. Each refusal is a 403 that says
// why, and the detail tells the page whether to offer editing (canEdit).
func TestProjectHandler_EditPermissions(t *testing.T) {
	admin, member := model.SystemRoleAdmin, model.SystemRoleMember
	key := map[string]string{"key": "acme"}
	sk := map[string]string{"key": "acme", "id": "sc1"}
	// Alice (every request's user) is a member; bob created the project.
	seed := func(t *testing.T, systemID string) (*ProjectHandler, *hProjectStore) {
		t.Helper()
		h, st := projectHandlerFixture()
		st.projects["acme"] = &model.CodingProject{Key: "acme", Name: "Acme", CreatedBy: "u-bob", SystemID: systemID}
		st.screens["sc1"] = &model.ProjectScreen{ID: "sc1", ProjectKey: "acme", Page: "Home", Description: "d", AttachmentID: "img"}
		return h, st
	}
	edits := func(h *ProjectHandler) map[string]func(role model.SystemRole) *httptest.ResponseRecorder {
		return map[string]func(role model.SystemRole) *httptest.ResponseRecorder{
			"update": func(role model.SystemRole) *httptest.ResponseRecorder {
				return projectReq(t, h.Update, http.MethodPatch, `{"name":"Acme"}`, role, key)
			},
			"add screen": func(role model.SystemRole) *httptest.ResponseRecorder {
				return projectReq(t, h.AddScreen, http.MethodPost, `{"page":"Settings","description":"d","attachmentID":"img"}`, role, key)
			},
			"update screen": func(role model.SystemRole) *httptest.ResponseRecorder {
				return projectReq(t, h.UpdateScreen, http.MethodPatch, `{"page":"Start"}`, role, sk)
			},
			"delete screen": func(role model.SystemRole) *httptest.ResponseRecorder {
				return projectReq(t, h.DeleteScreen, http.MethodDelete, "", role, sk)
			},
		}
	}
	wantRefused := func(t *testing.T, rec *httptest.ResponseRecorder, msg string) {
		t.Helper()
		m := wantProjectStatus(t, rec, http.StatusForbidden)
		if e, _ := m["error"].(map[string]any); e["code"] != "forbidden" || !strings.Contains(fmt.Sprint(e["message"]), msg) {
			t.Fatalf("refusal = %v, want a message with %q", m, msg)
		}
	}

	t.Run("only an admin adds a project", func(t *testing.T) {
		h, st := projectHandlerFixture()
		wantRefused(t, projectReq(t, h.Create, http.MethodPost, `{"name":"Acme"}`, member, nil), "only an admin can add a project")
		if len(st.projects) != 0 {
			t.Fatal("a refused create must store nothing")
		}
	})

	t.Run("an ex project: another member may not edit, an admin may", func(t *testing.T) {
		for name := range edits(nil) {
			t.Run(name, func(t *testing.T) {
				h, st := seed(t, "")
				wantRefused(t, edits(h)[name](member), "only the project's creator or an admin can edit it")
				if len(st.screens) != 1 || st.screens["sc1"].Page != "Home" {
					t.Fatalf("a refused edit must change nothing: %+v", st.screens)
				}
				if rec := edits(h)[name](admin); rec.Code >= 300 {
					t.Fatalf("admin %s = %d %s", name, rec.Code, rec.Body.String())
				}
			})
		}
		h, _ := seed(t, "")
		if m := wantProjectStatus(t, projectReq(t, h.Get, http.MethodGet, "", member, key), http.StatusOK); m["canEdit"] != false || m["canManage"] != false {
			t.Fatalf("member detail: %v", m)
		}
		if m := wantProjectStatus(t, projectReq(t, h.Get, http.MethodGet, "", admin, key), http.StatusOK); m["canEdit"] != true || m["canManage"] != true {
			t.Fatalf("admin detail: %v", m)
		}
	})

	t.Run("a CliffHub project: the access list decides, admins included", func(t *testing.T) {
		off := &hProjSrcUpstream{enabled: true, accessErr: fmt.Errorf("%w: not listed", agents.ErrNoDevAccess)}
		for name := range edits(nil) {
			t.Run(name, func(t *testing.T) {
				h, st := seed(t, "sys-acme")
				h.projects.SetUpstream(off)
				wantRefused(t, edits(h)[name](admin), "you're not on this project's access list")
				if len(st.screens) != 1 || st.screens["sc1"].Page != "Home" {
					t.Fatalf("a refused edit must change nothing: %+v", st.screens)
				}
				h.projects.SetUpstream(&hProjSrcUpstream{enabled: true})
				if rec := edits(h)[name](member); rec.Code >= 300 {
					t.Fatalf("listed member %s = %d %s", name, rec.Code, rec.Body.String())
				}
			})
		}
		h, _ := seed(t, "sys-acme")
		h.projects.SetUpstream(off)
		if m := wantProjectStatus(t, projectReq(t, h.Get, http.MethodGet, "", admin, key), http.StatusOK); m["canEdit"] != false || m["canManage"] != true {
			t.Fatalf("unlisted admin detail: %v", m)
		}
		h.projects.SetUpstream(&hProjSrcUpstream{enabled: true})
		if m := wantProjectStatus(t, projectReq(t, h.Get, http.MethodGet, "", member, key), http.StatusOK); m["canEdit"] != true || m["canManage"] != false {
			t.Fatalf("listed member detail: %v", m)
		}
	})
}

// A run about a project may download that project's reference screenshots —
// files that live on the Projects page, not in any message the invoker sees.
// Other runs still get 404 for the same file.
func TestAgentAttachment_DownloadProjectScreen(t *testing.T) {
	var fx *hrunnerCovFix
	setup := func(t *testing.T, projectKey string) *httptest.ResponseRecorder {
		t.Helper()
		fx = hrunnerCovNewFix(t)
		_, st, signer := withAttachments(fx)
		pst := newHProjectStore()
		pst.projects["acme"] = &model.CodingProject{Key: "acme", Name: "Acme"}
		pst.screens["sc1"] = &model.ProjectScreen{ID: "sc1", ProjectKey: "acme", AttachmentID: "shot"}
		fx.orch.SetProjects(agents.NewProjectService(pst, &hProjectAtts{}))
		fx.addRun(&model.Run{ProjectKey: projectKey})
		signer.objects["attachments/shot"] = []byte("png-bytes")
		st.byID["shot"] = &model.Attachment{ID: "shot", S3Key: "attachments/shot", CreatedBy: "someone-else",
			MessageIDs: []string{model.ScreenAttachmentRef("sc1")}, Filename: "home.png", ContentType: "image/png", Size: 9}
		return hrunnerCovDo(t, fx.toolH.DownloadAttachment, http.MethodGet, "", hrunnerCovToolClaims(hrunnerCovRunID), map[string]string{"id": "shot"})
	}
	rec := setup(t, "acme")
	hrunnerCovWantStatus(t, rec, http.StatusOK)
	if rec.Body.String() != "png-bytes" || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("screen download: %q %v", rec.Body.String(), rec.Header())
	}
	// The drawer learns what the agent looked at: one file_fetched event.
	var fetched []map[string]any
	for _, e := range fx.runs.events {
		if e.Type == "workspace.file_fetched" {
			fetched = append(fetched, e.Payload)
		}
	}
	if len(fetched) != 1 || fetched[0]["attachmentID"] != "shot" || fetched[0]["source"] != "project_screen" || fetched[0]["filename"] != "home.png" {
		t.Fatalf("fetch not recorded for the drawer: %+v", fetched)
	}
	hrunnerCovWantStatus(t, setup(t, ""), http.StatusNotFound)
	hrunnerCovWantStatus(t, setup(t, "other"), http.StatusNotFound)
}
