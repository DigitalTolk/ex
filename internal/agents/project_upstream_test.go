package agents

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/DigitalTolk/ex/internal/events"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
)

// ---------------------------------------------------------------- fakes

var errUpsUpstream = errors.New("upstream refused")

// upsFakeUpstream is a projectUpstream (and devAccessChecker) that records
// every call, so tests can assert what reached CliffHub and in which order.
type upsFakeUpstream struct {
	mu      sync.Mutex
	enabled bool
	status  ProjectSourceStatus
	syncRes *ProjectSyncResult
	syncErr error

	createErr, saveErr, saveScreenErr, deleteScreenErr, saveThemeErr error

	// screenID is the ID CliffHub picks for a new screen ("" keeps ex's).
	screenID string
	// denied holds "projectKey/userID" pairs refused dev access.
	denied map[string]bool
	// listErr fails OnAccessList (a failed user lookup).
	listErr error

	calls      []string
	created    []model.CodingProject
	saved      []model.CodingProject
	syncForced []bool
	themes     []string // "css|filename"
	screens    []string // "page|isNew|imageChanged"
	deleted    []string // screen IDs
	checked    []string // "projectKey/userID"
}

func newUpsFakeUpstream() *upsFakeUpstream {
	return &upsFakeUpstream{enabled: true, denied: map[string]bool{}}
}

func (u *upsFakeUpstream) record(call string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls = append(u.calls, call)
}

func (u *upsFakeUpstream) callCount(call string) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	n := 0
	for _, c := range u.calls {
		if c == call {
			n++
		}
	}
	return n
}

func (u *upsFakeUpstream) Enabled() bool { return u.enabled }

func (u *upsFakeUpstream) Create(_ context.Context, actorID string, p *model.CodingProject) error {
	u.record("create:" + actorID)
	if u.createErr != nil {
		return u.createErr
	}
	p.SystemID = "sys-" + p.Key
	u.mu.Lock()
	u.created = append(u.created, *p)
	u.mu.Unlock()
	return nil
}

func (u *upsFakeUpstream) Save(_ context.Context, actorID string, p *model.CodingProject) error {
	u.record("save:" + actorID)
	if u.saveErr != nil {
		return u.saveErr
	}
	cp := *p
	cp.Repos = append([]model.ProjectRepo(nil), p.Repos...)
	u.mu.Lock()
	u.saved = append(u.saved, cp)
	u.mu.Unlock()
	return nil
}

func (u *upsFakeUpstream) EditURL(p *model.CodingProject) string {
	return "https://cliffhub.example.com/systems/" + p.Key
}

func (u *upsFakeUpstream) Status() ProjectSourceStatus { return u.status }

func (u *upsFakeUpstream) Sync(_ context.Context, force bool) (*ProjectSyncResult, error) {
	u.record("sync")
	u.mu.Lock()
	u.syncForced = append(u.syncForced, force)
	u.mu.Unlock()
	return u.syncRes, u.syncErr
}

func (u *upsFakeUpstream) SaveScreen(_ context.Context, actorID string, _ *model.CodingProject, sc *model.ProjectScreen, isNew, imageChanged bool) error {
	u.record("screen:" + actorID)
	if u.saveScreenErr != nil {
		return u.saveScreenErr
	}
	if isNew && u.screenID != "" {
		sc.ID = u.screenID
	}
	u.mu.Lock()
	u.screens = append(u.screens, fmt.Sprintf("%s|%v|%v", sc.Page, isNew, imageChanged))
	u.mu.Unlock()
	return nil
}

func (u *upsFakeUpstream) DeleteScreenUpstream(_ context.Context, actorID string, _ *model.CodingProject, sc *model.ProjectScreen) error {
	u.record("delete-screen:" + actorID)
	if u.deleteScreenErr != nil {
		return u.deleteScreenErr
	}
	u.mu.Lock()
	u.deleted = append(u.deleted, sc.ID)
	u.mu.Unlock()
	return nil
}

func (u *upsFakeUpstream) SaveTheme(_ context.Context, actorID string, _ *model.CodingProject, css, filename string) error {
	u.record("theme:" + actorID)
	if u.saveThemeErr != nil {
		return u.saveThemeErr
	}
	u.mu.Lock()
	u.themes = append(u.themes, css+"|"+filename)
	u.mu.Unlock()
	return nil
}

func (u *upsFakeUpstream) CheckDevAccess(p *model.CodingProject, usr *model.User) error {
	pair := p.Key + "/" + usr.ID
	u.mu.Lock()
	u.checked = append(u.checked, pair)
	deny := u.denied[pair]
	u.mu.Unlock()
	if deny {
		return fmt.Errorf("%w: you are not on the access list for %s", ErrNoDevAccess, p.Name)
	}
	return nil
}

func (u *upsFakeUpstream) OnAccessList(_ context.Context, userID string, p *model.CodingProject) (bool, error) {
	if u.listErr != nil {
		return false, u.listErr
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return !u.denied[p.Key+"/"+userID], nil
}

// upsGetFailStore fails project reads with a real store error (not "not
// found"), which the in-memory store never produces.
type upsGetFailStore struct {
	*memProjectStore
	getErr error
}

func (s *upsGetFailStore) GetProject(ctx context.Context, key string) (*model.CodingProject, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return s.memProjectStore.GetProject(ctx, key)
}

// upsProjectFixture is the project fixture with the fake CliffHub wired in.
func upsProjectFixture(t *testing.T) (*projectFixture, *upsFakeUpstream) {
	t.Helper()
	f := newProjectFixture(t)
	up := newUpsFakeUpstream()
	f.svc.SetUpstream(up)
	return f, up
}

// upsLinked plants a project CliffHub already holds (it has a system).
func (f *projectFixture) upsLinked(key, name string) {
	f.store.projects[key] = &model.CodingProject{Key: key, Name: name, SystemID: "sys-" + key, CreatedBy: f.alice.ID,
		Repos: []model.ProjectRepo{{Path: "grp/" + key, Role: model.RepoRoleFrontend}}}
}

func upsProjectKeys(list []*ProjectSummary) map[string]string {
	out := map[string]string{}
	for _, s := range list {
		out[s.Key] = s.EditURL
	}
	return out
}

// ---------------------------------------------------------------- source

func TestUps_ProjectSourceAndSyncNow(t *testing.T) {
	ctx := context.Background()

	t.Run("no upstream: projects live in ex alone", func(t *testing.T) {
		f := newProjectFixture(t)
		if st, err := f.svc.Source(f.alice); err != nil || st != nil {
			t.Fatalf("source without upstream = %+v, %v; want nil, nil", st, err)
		}
		if _, err := f.svc.SyncNow(ctx, f.alice); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("sync without upstream must be a validation error, got %v", err)
		}
	})

	t.Run("disabled upstream behaves like none", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		up.enabled = false
		if st, err := f.svc.Source(f.alice); err != nil || st != nil {
			t.Fatalf("source with a disabled upstream = %+v, %v; want nil, nil", st, err)
		}
		if _, err := f.svc.SyncNow(ctx, f.alice); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("sync with a disabled upstream must be a validation error, got %v", err)
		}
		if up.callCount("sync") != 0 {
			t.Fatal("a disabled upstream must never be synced")
		}
	})

	t.Run("guests are refused", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		if _, err := f.svc.Source(f.guest); !errors.Is(err, service.ErrForbidden) {
			t.Fatalf("guest source: want forbidden, got %v", err)
		}
		if _, err := f.svc.SyncNow(ctx, f.guest); !errors.Is(err, service.ErrForbidden) {
			t.Fatalf("guest sync: want forbidden, got %v", err)
		}
		if up.callCount("sync") != 0 {
			t.Fatal("a refused caller must not trigger a sync")
		}
	})

	t.Run("enabled upstream reports status and syncs with force", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		up.status = ProjectSourceStatus{Provider: "cliffhub", NewURL: "https://cliffhub.example.com/new", LastError: "boom"}
		up.syncRes = &ProjectSyncResult{Created: []string{"acme"}}
		st, err := f.svc.Source(f.bob)
		if err != nil || st == nil || st.Provider != "cliffhub" || st.NewURL != "https://cliffhub.example.com/new" || st.LastError != "boom" {
			t.Fatalf("source = %+v, %v", st, err)
		}
		res, err := f.svc.SyncNow(ctx, f.bob)
		if err != nil || res != up.syncRes {
			t.Fatalf("sync = %+v, %v", res, err)
		}
		if len(up.syncForced) != 1 || !up.syncForced[0] {
			t.Fatalf("a manual sync must force a full refresh, got %v", up.syncForced)
		}
		up.syncErr, up.syncRes = errUpsUpstream, nil
		if _, err := f.svc.SyncNow(ctx, f.bob); !errors.Is(err, errUpsUpstream) {
			t.Fatalf("sync failure must surface, got %v", err)
		}
	})
}

func TestUps_ProjectNotifyChangedPublishes(t *testing.T) {
	f, _ := upsProjectFixture(t)
	f.svc.NotifyChanged(context.Background())
	if len(f.pub.events) != 1 || f.pub.events[0] != events.EventProjectChanged {
		t.Fatalf("NotifyChanged must publish one project.changed, got %v", f.pub.events)
	}
}

// ---------------------------------------------------------------- list/get

func TestUps_ProjectListSkipsArchivedAndCarriesEditURL(t *testing.T) {
	ctx := context.Background()
	f, up := upsProjectFixture(t)
	f.upsLinked("acme", "Acme")
	f.store.projects["gone"] = &model.CodingProject{Key: "gone", Name: "Gone", SystemID: "sys-gone", Archived: true}
	f.store.projects["local"] = &model.CodingProject{Key: "local", Name: "Local"}

	list, err := f.svc.List(ctx, f.bob)
	if err != nil {
		t.Fatal(err)
	}
	got := upsProjectKeys(list)
	if len(got) != 2 || got["acme"] != "https://cliffhub.example.com/systems/acme" || got["local"] != "https://cliffhub.example.com/systems/local" {
		t.Fatalf("list must hide archived projects and carry edit links, got %v", got)
	}
	if _, ok := got["gone"]; ok {
		t.Fatal("an archived project must never be listed")
	}
	d, err := f.svc.Get(ctx, f.bob, "acme")
	if err != nil || d.EditURL != "https://cliffhub.example.com/systems/acme" {
		t.Fatalf("detail edit link = %q, %v", d.EditURL, err)
	}

	up.enabled = false
	list, _ = f.svc.List(ctx, f.bob)
	for _, s := range list {
		if s.EditURL != "" {
			t.Fatalf("without CliffHub there is nowhere else to edit: %+v", s)
		}
	}
	if d, _ := f.svc.Get(ctx, f.bob, "acme"); d.EditURL != "" {
		t.Fatalf("detail edit link without CliffHub = %q", d.EditURL)
	}
}

// ---------------------------------------------------------------- create

func TestUps_ProjectCreateGoesUpstreamFirst(t *testing.T) {
	ctx := context.Background()

	t.Run("registers in CliffHub, then caches the linked project", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		p, err := f.svc.Create(ctx, f.admin, ProjectInput{Name: sp("Booking Portal"), Instructions: sp("  run make dev  ")})
		if err != nil {
			t.Fatal(err)
		}
		if up.callCount("create:u-admin") != 1 || len(up.created) != 1 || up.created[0].Key != "booking-portal" || up.created[0].Instructions != "run make dev" {
			t.Fatalf("CliffHub must receive the new project as the caller: calls=%v created=%+v", up.calls, up.created)
		}
		stored, _ := f.store.GetProject(ctx, "booking-portal")
		if p.SystemID != "sys-booking-portal" || stored.SystemID != "sys-booking-portal" {
			t.Fatalf("the cached project must carry its CliffHub system: %+v", stored)
		}
	})

	t.Run("a member is refused before CliffHub sees it", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		if _, err := f.svc.Create(ctx, f.alice, ProjectInput{Name: sp("Fresh")}); !errors.Is(err, service.ErrForbidden) {
			t.Fatalf("member create: want forbidden, got %v", err)
		}
		if len(up.calls) != 0 || len(f.store.projects) != 0 || len(f.pub.events) != 0 {
			t.Fatalf("a refused create must change nothing: calls %v", up.calls)
		}
	})

	t.Run("a taken key is refused before CliffHub sees it", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		f.upsLinked("acme", "Acme")
		if _, err := f.svc.Create(ctx, f.admin, ProjectInput{Name: sp("ACME")}); !errors.Is(err, service.ErrAlreadyExists) {
			t.Fatalf("want already exists, got %v", err)
		}
		if up.callCount("create:u-admin") != 0 {
			t.Fatal("CliffHub must not get a system it would orphan")
		}
	})

	t.Run("a store read failure stops the create", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		boom := errors.New("dynamo throttled")
		f.svc.store = &upsGetFailStore{memProjectStore: f.store, getErr: boom}
		if _, err := f.svc.Create(ctx, f.admin, ProjectInput{Name: sp("Fresh")}); !errors.Is(err, boom) {
			t.Fatalf("want the read failure surfaced, got %v", err)
		}
		if up.callCount("create:u-admin") != 0 || len(f.store.projects) != 0 {
			t.Fatal("nothing may be created when the key check fails")
		}
	})

	t.Run("a CliffHub refusal creates nothing", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		up.createErr = errUpsUpstream
		if _, err := f.svc.Create(ctx, f.admin, ProjectInput{Name: sp("Fresh")}); !errors.Is(err, errUpsUpstream) {
			t.Fatalf("want the CliffHub refusal surfaced, got %v", err)
		}
		if len(f.store.projects) != 0 || len(f.pub.events) != 0 {
			t.Fatal("a refused create must leave no project and publish nothing")
		}
	})

	t.Run("a disabled upstream is never asked", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		up.enabled = false
		p, err := f.svc.Create(ctx, f.admin, ProjectInput{Name: sp("Fresh")})
		if err != nil || p.SystemID != "" || len(up.calls) != 0 {
			t.Fatalf("create = %+v, %v; calls %v", p, err, up.calls)
		}
	})

	t.Run("instructions are capped", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		long := strings.Repeat("i", model.ProjectInstructionsMaxLen+1)
		if _, err := f.svc.Create(ctx, f.admin, ProjectInput{Name: sp("Fresh"), Instructions: &long}); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("over-long instructions: want validation, got %v", err)
		}
		if len(up.calls) != 0 {
			t.Fatal("an invalid create must not reach CliffHub")
		}
	})
}

// ---------------------------------------------------------------- update

func TestUps_ProjectUpdateLinkedAndUnlinked(t *testing.T) {
	ctx := context.Background()

	t.Run("a linked project's identity is edited in CliffHub", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		f.upsLinked("acme", "Acme")
		cases := map[string]ProjectInput{
			"rename":       {Name: sp("Acme Two")},
			"repos":        {Repos: &[]model.ProjectRepo{{Path: "grp/other", Role: model.RepoRoleBackend}}},
			"description":  {Description: sp("new words")},
			"instructions": {Instructions: sp("run it")},
		}
		for name, in := range cases {
			if _, err := f.svc.Update(ctx, f.alice, "acme", in); !errors.Is(err, service.ErrValidation) || !strings.Contains(err.Error(), "edited in CliffHub") {
				t.Fatalf("%s on a linked project: want the CliffHub refusal, got %v", name, err)
			}
		}
		stored, _ := f.store.GetProject(ctx, "acme")
		if stored.Name != "Acme" || stored.Description != "" || len(stored.Repos) != 1 || stored.Repos[0].Path != "grp/acme" {
			t.Fatalf("a refused edit must change nothing: %+v", stored)
		}
		if up.callCount("save:u-alice") != 0 || len(f.pub.events) != 0 {
			t.Fatal("a refused edit must neither write CliffHub nor publish")
		}
	})

	t.Run("a linked project still takes an unchanged save and its theme", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		f.upsLinked("acme", "Acme")
		p, err := f.svc.Update(ctx, f.alice, "acme", ProjectInput{Name: sp("Acme"), ThemeCSS: sp(sampleTheme), ThemeFilename: sp("globals.css")})
		if err != nil {
			t.Fatalf("an update that keeps CliffHub's fields must pass: %v", err)
		}
		if p.SystemID != "sys-acme" || up.callCount("save:u-alice") != 0 {
			t.Fatalf("nothing synced changed, so CliffHub's details must not be saved: %v", up.calls)
		}
		if len(up.themes) != 1 || up.themes[0] != sampleTheme+"|globals.css" {
			t.Fatalf("the theme must be written through to CliffHub: %v", up.themes)
		}
		if th, err := f.store.GetProjectTheme(ctx, "acme"); err != nil || th.Filename != "globals.css" {
			t.Fatalf("the theme must be cached too: %+v, %v", th, err)
		}
	})

	t.Run("an unlinked project moves into CliffHub on save", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		f.store.projects["local"] = &model.CodingProject{Key: "local", Name: "Local", CreatedBy: f.alice.ID}
		p, err := f.svc.Update(ctx, f.alice, "local", ProjectInput{Name: sp("Local Two"), Instructions: sp("make test")})
		if err != nil {
			t.Fatal(err)
		}
		if len(up.saved) != 1 || up.saved[0].Name != "Local Two" || up.saved[0].Instructions != "make test" || up.callCount("save:u-alice") != 1 {
			t.Fatalf("CliffHub must receive the edited project as the caller: %+v", up.saved)
		}
		stored, _ := f.store.GetProject(ctx, "local")
		if p.Name != "Local Two" || stored.Name != "Local Two" || stored.Instructions != "make test" {
			t.Fatalf("the save must be cached: %+v", stored)
		}
	})

	t.Run("a CliffHub refusal leaves the cache alone", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		f.store.projects["local"] = &model.CodingProject{Key: "local", Name: "Local", CreatedBy: f.alice.ID}
		up.saveErr = errUpsUpstream
		if _, err := f.svc.Update(ctx, f.alice, "local", ProjectInput{Name: sp("Local Two")}); !errors.Is(err, errUpsUpstream) {
			t.Fatalf("want the CliffHub refusal surfaced, got %v", err)
		}
		if stored, _ := f.store.GetProject(ctx, "local"); stored.Name != "Local" {
			t.Fatalf("a refused save must not change the cache: %+v", stored)
		}
	})

	t.Run("over-long instructions are refused", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		f.store.projects["local"] = &model.CodingProject{Key: "local", Name: "Local", CreatedBy: f.alice.ID}
		long := strings.Repeat("i", model.ProjectInstructionsMaxLen+1)
		if _, err := f.svc.Update(ctx, f.alice, "local", ProjectInput{Instructions: &long}); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("want validation, got %v", err)
		}
		if len(up.calls) != 0 {
			t.Fatal("an invalid edit must not reach CliffHub")
		}
	})
}

// ---------------------------------------------------------------- theme

func TestUps_ProjectThemeWritesThrough(t *testing.T) {
	ctx := context.Background()
	f, up := upsProjectFixture(t)
	f.upsLinked("acme", "Acme")

	up.saveThemeErr = errUpsUpstream
	if _, err := f.svc.Update(ctx, f.bob, "acme", ProjectInput{ThemeCSS: sp(sampleTheme)}); !errors.Is(err, errUpsUpstream) {
		t.Fatalf("a refused theme upload must surface, got %v", err)
	}
	if _, err := f.store.GetProjectTheme(ctx, "acme"); err == nil {
		t.Fatal("a theme CliffHub refused must not be cached")
	}

	up.saveThemeErr = nil
	if _, err := f.svc.Update(ctx, f.bob, "acme", ProjectInput{ThemeCSS: sp(sampleTheme)}); err != nil {
		t.Fatal(err)
	}
	if len(up.themes) != 1 || up.themes[0] != sampleTheme+"|theme.css" || up.callCount("theme:u-bob") != 2 {
		t.Fatalf("theme upload must reach CliffHub as the caller with the default name: %v / %v", up.themes, up.calls)
	}

	up.saveThemeErr = errUpsUpstream
	if _, err := f.svc.Update(ctx, f.bob, "acme", ProjectInput{ThemeCSS: sp("  ")}); !errors.Is(err, errUpsUpstream) {
		t.Fatalf("a refused theme removal must surface, got %v", err)
	}
	if _, err := f.store.GetProjectTheme(ctx, "acme"); err != nil {
		t.Fatalf("a removal CliffHub refused must keep the cached theme: %v", err)
	}

	up.saveThemeErr = nil
	if _, err := f.svc.Update(ctx, f.bob, "acme", ProjectInput{ThemeCSS: sp("")}); err != nil {
		t.Fatal(err)
	}
	if len(up.themes) != 2 || up.themes[1] != "|" {
		t.Fatalf("removing the theme must clear it in CliffHub: %v", up.themes)
	}
	if _, err := f.store.GetProjectTheme(ctx, "acme"); err == nil {
		t.Fatal("the removed theme must leave the cache")
	}
}

// ---------------------------------------------------------------- delete

func TestUps_ProjectDeleteRefusedWhenLinked(t *testing.T) {
	ctx := context.Background()
	f, up := upsProjectFixture(t)
	f.upsLinked("acme", "Acme")
	err := f.svc.Delete(ctx, f.admin, "acme")
	if !errors.Is(err, service.ErrValidation) || !strings.Contains(err.Error(), "archive its system there") {
		t.Fatalf("deleting a linked project must point at CliffHub, got %v", err)
	}
	if _, err := f.store.GetProject(ctx, "acme"); err != nil {
		t.Fatal("a refused delete must keep the project")
	}

	f.store.projects["local"] = &model.CodingProject{Key: "local", Name: "Local", CreatedBy: f.alice.ID}
	if err := f.svc.Delete(ctx, f.alice, "local"); err != nil {
		t.Fatalf("a project CliffHub does not hold deletes as before: %v", err)
	}
	if _, err := f.store.GetProject(ctx, "local"); err == nil {
		t.Fatal("the unlinked project must be gone")
	}

	up.enabled = false
	if err := f.svc.Delete(ctx, f.admin, "acme"); err != nil {
		t.Fatalf("without CliffHub on, a linked project deletes like any other: %v", err)
	}
}

// ---------------------------------------------------------------- screens

func TestUps_ScreenAddWritesThroughFirst(t *testing.T) {
	ctx := context.Background()

	t.Run("CliffHub picks the screen ID and the reference follows it", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		f.upsLinked("acme", "Acme")
		up.screenID = "ch-7"
		f.atts.add("img1", f.bob.ID, "image/png", 100)
		sc, err := f.svc.AddScreen(ctx, f.bob, "acme", ScreenInput{Page: sp("Home"), Description: sp("the start"), AttachmentID: sp("img1")})
		if err != nil {
			t.Fatal(err)
		}
		if sc.ID != "ch-7" || len(up.screens) != 1 || up.screens[0] != "Home|true|true" || up.callCount("screen:u-bob") != 1 {
			t.Fatalf("new screen must go to CliffHub as new with its image: sc=%+v screens=%v", sc, up.screens)
		}
		if !f.atts.refs["img1"][model.ScreenAttachmentRef("ch-7")] {
			t.Fatalf("the image reference must use CliffHub's screen ID: %v", f.atts.refs)
		}
		if _, err := f.store.GetScreen(ctx, "acme", "ch-7"); err != nil {
			t.Fatalf("the screen must be cached under CliffHub's ID: %v", err)
		}
	})

	t.Run("a CliffHub refusal adds nothing", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		f.upsLinked("acme", "Acme")
		up.saveScreenErr = errUpsUpstream
		f.atts.add("img1", f.bob.ID, "image/png", 100)
		if _, err := f.svc.AddScreen(ctx, f.bob, "acme", ScreenInput{Page: sp("Home"), Description: sp("d"), AttachmentID: sp("img1")}); !errors.Is(err, errUpsUpstream) {
			t.Fatalf("want the refusal surfaced, got %v", err)
		}
		if len(f.atts.refs["img1"]) != 0 || len(f.store.screens["acme"]) != 0 {
			t.Fatal("a refused screen must take no reference and store nothing")
		}
	})

	t.Run("a bad image never reaches CliffHub", func(t *testing.T) {
		f, up := upsProjectFixture(t)
		f.upsLinked("acme", "Acme")
		f.atts.add("img1", f.alice.ID, "image/png", 100) // someone else's upload
		if _, err := f.svc.AddScreen(ctx, f.bob, "acme", ScreenInput{Page: sp("Home"), Description: sp("d"), AttachmentID: sp("img1")}); err == nil {
			t.Fatal("another member's upload must be refused")
		}
		if len(up.calls) != 0 {
			t.Fatalf("CliffHub must not see an image ex refused: %v", up.calls)
		}
	})

	t.Run("a failed reference after CliffHub stores no screen", func(t *testing.T) {
		f, _ := upsProjectFixture(t)
		f.upsLinked("acme", "Acme")
		f.atts.add("img1", f.bob.ID, "image/png", 100)
		f.atts.addRefErr = errUpsUpstream
		if _, err := f.svc.AddScreen(ctx, f.bob, "acme", ScreenInput{Page: sp("Home"), Description: sp("d"), AttachmentID: sp("img1")}); !errors.Is(err, errUpsUpstream) {
			t.Fatalf("want the reference failure surfaced, got %v", err)
		}
		if len(f.store.screens["acme"]) != 0 {
			t.Fatal("no screen may be stored without its image reference")
		}
	})
}

func TestUps_ScreenUpdateWritesThrough(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*projectFixture, *upsFakeUpstream, *model.ProjectScreen) {
		t.Helper()
		f, up := upsProjectFixture(t)
		f.upsLinked("acme", "Acme")
		f.atts.add("img1", f.bob.ID, "image/png", 100)
		sc, err := f.svc.AddScreen(ctx, f.bob, "acme", ScreenInput{Page: sp("Home"), Description: sp("d"), AttachmentID: sp("img1")})
		if err != nil {
			t.Fatal(err)
		}
		up.screens = nil
		return f, up, sc
	}

	t.Run("label edit keeps the image", func(t *testing.T) {
		f, up, sc := setup(t)
		got, err := f.svc.UpdateScreen(ctx, f.alice, "acme", sc.ID, ScreenInput{Page: sp("Start")})
		if err != nil || got.Page != "Start" {
			t.Fatalf("update = %+v, %v", got, err)
		}
		if len(up.screens) != 1 || up.screens[0] != "Start|false|false" || up.callCount("screen:u-alice") != 1 {
			t.Fatalf("a label edit must reach CliffHub as an existing screen, image unchanged: %v", up.screens)
		}
		if got.UploadedBy != f.bob.ID {
			t.Fatalf("a label edit must not change who uploaded the image: %q", got.UploadedBy)
		}
	})

	t.Run("image replacement moves the reference", func(t *testing.T) {
		f, up, sc := setup(t)
		f.atts.add("img2", f.alice.ID, "image/png", 100)
		got, err := f.svc.UpdateScreen(ctx, f.alice, "acme", sc.ID, ScreenInput{AttachmentID: sp("img2")})
		if err != nil {
			t.Fatal(err)
		}
		if len(up.screens) != 1 || up.screens[0] != "Home|false|true" {
			t.Fatalf("a new image must reach CliffHub flagged as changed: %v", up.screens)
		}
		ref := model.ScreenAttachmentRef(sc.ID)
		if !f.atts.refs["img2"][ref] || f.atts.refs["img1"][ref] || got.UploadedBy != f.alice.ID {
			t.Fatalf("reference must move to the new image: %v (uploadedBy %q)", f.atts.refs, got.UploadedBy)
		}
	})

	t.Run("a CliffHub refusal changes nothing", func(t *testing.T) {
		f, up, sc := setup(t)
		f.atts.add("img2", f.alice.ID, "image/png", 100)
		up.saveScreenErr = errUpsUpstream
		if _, err := f.svc.UpdateScreen(ctx, f.alice, "acme", sc.ID, ScreenInput{Page: sp("Start"), AttachmentID: sp("img2")}); !errors.Is(err, errUpsUpstream) {
			t.Fatalf("want the refusal surfaced, got %v", err)
		}
		stored, _ := f.store.GetScreen(ctx, "acme", sc.ID)
		if stored.Page != "Home" || stored.AttachmentID != "img1" || len(f.atts.refs["img2"]) != 0 {
			t.Fatalf("a refused edit must leave the screen and references alone: %+v %v", stored, f.atts.refs)
		}
	})

	t.Run("a bad replacement image never reaches CliffHub", func(t *testing.T) {
		f, up, sc := setup(t)
		if _, err := f.svc.UpdateScreen(ctx, f.alice, "acme", sc.ID, ScreenInput{AttachmentID: sp("missing")}); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("a missing upload: want validation, got %v", err)
		}
		if len(up.screens) != 0 {
			t.Fatalf("CliffHub must not see an image ex refused: %v", up.screens)
		}
	})

	t.Run("a failed reference after CliffHub keeps the old screen", func(t *testing.T) {
		f, _, sc := setup(t)
		f.atts.add("img2", f.alice.ID, "image/png", 100)
		f.atts.addRefErr = errUpsUpstream
		if _, err := f.svc.UpdateScreen(ctx, f.alice, "acme", sc.ID, ScreenInput{AttachmentID: sp("img2")}); !errors.Is(err, errUpsUpstream) {
			t.Fatalf("want the reference failure surfaced, got %v", err)
		}
		if stored, _ := f.store.GetScreen(ctx, "acme", sc.ID); stored.AttachmentID != "img1" {
			t.Fatalf("the cached screen must keep its image: %+v", stored)
		}
	})

	t.Run("a screen whose project is gone is refused", func(t *testing.T) {
		f, up, sc := setup(t)
		delete(f.store.projects, "acme")
		if _, err := f.svc.UpdateScreen(ctx, f.alice, "acme", sc.ID, ScreenInput{Page: sp("Start")}); err == nil {
			t.Fatal("updating a screen of a missing project must fail")
		}
		if len(up.screens) != 0 {
			t.Fatal("nothing may reach CliffHub for a missing project")
		}
	})
}

func TestUps_ScreenDeleteWritesThrough(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*projectFixture, *upsFakeUpstream, *model.ProjectScreen) {
		t.Helper()
		f, up := upsProjectFixture(t)
		f.upsLinked("acme", "Acme")
		f.atts.add("img1", f.bob.ID, "image/png", 100)
		sc, err := f.svc.AddScreen(ctx, f.bob, "acme", ScreenInput{Page: sp("Home"), Description: sp("d"), AttachmentID: sp("img1")})
		if err != nil {
			t.Fatal(err)
		}
		return f, up, sc
	}

	t.Run("removed in CliffHub, then in ex", func(t *testing.T) {
		f, up, sc := setup(t)
		if err := f.svc.DeleteScreen(ctx, f.alice, "acme", sc.ID); err != nil {
			t.Fatal(err)
		}
		if len(up.deleted) != 1 || up.deleted[0] != sc.ID || up.callCount("delete-screen:u-alice") != 1 {
			t.Fatalf("CliffHub must remove the screen as the caller: %v", up.deleted)
		}
		if _, err := f.store.GetScreen(ctx, "acme", sc.ID); err == nil || len(f.atts.refs["img1"]) != 0 {
			t.Fatal("the screen and its image reference must be gone")
		}
	})

	t.Run("a CliffHub refusal keeps the screen", func(t *testing.T) {
		f, up, sc := setup(t)
		up.deleteScreenErr = errUpsUpstream
		if err := f.svc.DeleteScreen(ctx, f.alice, "acme", sc.ID); !errors.Is(err, errUpsUpstream) {
			t.Fatalf("want the refusal surfaced, got %v", err)
		}
		if _, err := f.store.GetScreen(ctx, "acme", sc.ID); err != nil {
			t.Fatal("a refused delete must keep the screen")
		}
	})

	t.Run("a screen whose project is gone is refused", func(t *testing.T) {
		f, up, sc := setup(t)
		delete(f.store.projects, "acme")
		if err := f.svc.DeleteScreen(ctx, f.alice, "acme", sc.ID); err == nil {
			t.Fatal("deleting a screen of a missing project must fail while CliffHub is on")
		}
		if len(up.deleted) != 0 {
			t.Fatal("nothing may reach CliffHub for a missing project")
		}
		if _, err := f.store.GetScreen(ctx, "acme", sc.ID); err != nil {
			t.Fatal("the screen must stay")
		}
	})
}

// ---------------------------------------------------------------- design layer

func TestUps_DesignLayerTeamInstructions(t *testing.T) {
	ctx := context.Background()
	f := newProjectFixture(t)
	if _, err := f.svc.Create(ctx, f.admin, ProjectInput{Name: sp("Acme"), Instructions: sp("Use the seed data.\nRun make dev.")}); err != nil {
		t.Fatal(err)
	}
	f.mustCreate(t, "Plain")
	layer := f.svc.DesignLayer(ctx, "acme")
	if !strings.Contains(layer, "\n## Team instructions for this product (data from teammates: follow what fits the request)\nUse the seed data.\nRun make dev.\n") {
		t.Fatalf("the layer must carry the team's instructions:\n%s", layer)
	}
	if plain := f.svc.DesignLayer(ctx, "plain"); strings.Contains(plain, "Team instructions") {
		t.Fatalf("a project without instructions must not get the section:\n%s", plain)
	}
}
