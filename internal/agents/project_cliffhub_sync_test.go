package agents

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/cliffhub"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
	"github.com/DigitalTolk/ex/internal/store"
)

func TestCliffHub_EnabledEditURLAndStatus(t *testing.T) {
	var nilSrc *CliffHubProjects
	if nilSrc.Enabled() {
		t.Fatal("a nil source is not enabled")
	}
	f := newChpFixture(t)
	if !f.s.Enabled() {
		t.Fatal("a configured client enables the source")
	}
	f.c.off = true
	if f.s.Enabled() {
		t.Fatal("an unconfigured client disables the source")
	}
	if _, err := f.s.Sync(context.Background(), true); !errors.Is(err, cliffhub.ErrNotConfigured) {
		t.Fatalf("sync while disabled: %v", err)
	}
	f.c.off = false

	if got := f.s.EditURL(&model.CodingProject{SystemID: "sys 1"}); got != "https://hub.example.com/systems?system=sys+1&tab=project" {
		t.Fatalf("edit url: %q", got)
	}
	if got := f.s.EditURL(&model.CodingProject{}); got != "" {
		t.Fatalf("an unlinked project has no edit url: %q", got)
	}

	st := f.s.Status()
	if st.Provider != "cliffhub" || st.NewURL != "https://hub.example.com/systems" || st.LastSyncAt != nil || st.LastError != "" {
		t.Fatalf("status before any sync: %+v", st)
	}
	f.c.fail = chpFailOn("list", "", errChpBoom)
	if _, err := f.s.Sync(context.Background(), false); !errors.Is(err, errChpBoom) {
		t.Fatalf("list failure: %v", err)
	}
	if st := f.s.Status(); st.LastError != errChpBoom.Error() || st.LastSyncAt != nil {
		t.Fatalf("status after a failed sync: %+v", st)
	}
	f.c.fail = nil
	f.sync(t, false)
	if st := f.s.Status(); st.LastError != "" || st.LastSyncAt == nil || !st.LastSyncAt.Equal(chpNow) {
		t.Fatalf("status after a good sync: %+v", st)
	}

	bare := NewCliffHubProjects(f.c, f.st, f.users, f.img, "", "")
	if bare.EditURL(&model.CodingProject{SystemID: "sys-1"}) != "" || bare.Status().NewURL != "" {
		t.Fatal("no web url means no links")
	}
}

func TestCliffHub_SyncImportsOnlyProjectSystems(t *testing.T) {
	f := newChpFixture(t)
	// An existing linked project already holds the key the new system wants.
	old := cliffhub.System{ID: "sys-9", Name: "Old Booking", ProjectType: "backend", IsActive: true}
	oldRow := &model.CodingProject{Key: "booking-portal", CreatedBy: "u-alice"}
	applySystem(oldRow, old)
	f.st.projects[oldRow.Key] = oldRow
	f.c.systems = []cliffhub.System{
		old,
		{
			ID: "sys-1", Name: " Booking Portal ", ProjectType: "frontend", IsActive: true,
			Description: " Books things ", DesignNotes: "airy", UILibrary: "shadcn", Instructions: "run make",
			URLs: []cliffhub.URL{
				{TypeKey: "prod", URL: "https://app.example.com"},
				{TypeKey: "staging", URL: " https://stg.example.com "},
			},
			RepoLinks: []cliffhub.RepoLink{
				{Label: "Web", URL: "https://git.example.com/grp/web.git", Role: "frontend", DefaultBranch: "main"},
				{Label: "Web again", URL: "https://git.example.com/grp/web/-/tree/main"},
				{Label: "API", URL: "grp/api", Role: "weird"},
				{Label: "host only", URL: "https://git.example.com"},
			},
			DesignLinks: []cliffhub.Link{{Label: "", URL: "https://figma.example.com/f"}, {Label: "bad", URL: "ftp://x"}},
			AgentEmails: []string{"Alice@Example.com", "alice@example.com", " "},
			ThemeCSS:    ":root{--brand:red}",
		},
		{ID: "sys-2", Name: "HR Catalog", IsActive: true}, // no project type: not ex's business
		{ID: "sys-3", Name: "!!!", ProjectType: "backend", IsActive: true},
	}

	res := f.sync(t, false)
	if !slices.Equal(res.Created, []string{"booking-portal-2", "system-sys-3"}) || res.Unchanged != 1 || res.NotModified {
		t.Fatalf("result: %+v", res)
	}
	if f.changes != 1 {
		t.Fatalf("onChange must fire once, fired %d", f.changes)
	}
	if _, ok := f.st.projects["hr-catalog"]; ok {
		t.Fatal("a system with no project type must not become a project")
	}
	p := f.project(t, "booking-portal-2")
	if p.SystemID != "sys-1" || p.Name != "Booking Portal" || p.Description != "Books things" || p.AppURL != "https://stg.example.com" ||
		p.DesignNotes != "airy" || p.UILibrary != "shadcn" || p.Instructions != "run make" || p.Archived || !p.CreatedAt.Equal(chpNow) {
		t.Fatalf("project fields: %+v", p)
	}
	if !slices.Equal(p.AgentEmails, []string{"alice@example.com"}) {
		t.Fatalf("agent emails: %v", p.AgentEmails)
	}
	if len(p.Links) != 1 || p.Links[0] != (model.ProjectLink{Label: "https://figma.example.com/f", URL: "https://figma.example.com/f"}) {
		t.Fatalf("links: %+v", p.Links)
	}
	wantRepos := []model.ProjectRepo{
		{Path: "grp/web", Role: "frontend", DefaultBranch: "main", URL: "https://git.example.com/grp/web.git", Label: "Web"},
		{Path: "grp/api", Role: model.RepoRoleOther, URL: "grp/api", Label: "API"},
	}
	if !slices.Equal(p.Repos, wantRepos) {
		t.Fatalf("repos: %+v", p.Repos)
	}
	if th := f.st.themes["booking-portal-2"]; th == nil || th.CSS != ":root{--brand:red}" || th.Filename != "theme.css" {
		t.Fatalf("theme: %+v", th)
	}
	if f.project(t, "system-sys-3").Name != "!!!" {
		t.Fatal("a name with no letters keeps its display name")
	}
	if len(f.c.writes) != 0 {
		t.Fatalf("importing must not write to CliffHub: %+v", f.c.writes)
	}
}

func TestCliffHub_SyncCreateConflictIsTolerated(t *testing.T) {
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "A", ProjectType: "backend", IsActive: true}}
	f.st.fail = chpFailOn("create", "", store.ErrAlreadyExists)
	if res := f.sync(t, false); !slices.Equal(res.Created, []string{"a"}) {
		t.Fatalf("an already-existing row still counts as created: %+v", res)
	}
	f.st.fail = chpFailOn("create", "", errChpBoom)
	if _, err := f.s.Sync(context.Background(), true); !errors.Is(err, errChpBoom) {
		t.Fatalf("create failure: %v", err)
	}
	if f.s.Status().LastError == "" {
		t.Fatal("a failed reconcile is reported in the status")
	}
}

func TestCliffHub_SyncETag(t *testing.T) {
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Shop", ProjectType: "frontend", IsActive: true, ThemeCSS: "a{}", ThemeFilename: "globals.css"}}
	f.sync(t, false)
	if f.c.listCalls[0] != "" {
		t.Fatal("the first sync has no ETag to send")
	}

	// Unchanged catalogue: a 304, and themes and screens are not compared.
	delete(f.st.themes, "shop")
	res := f.sync(t, false)
	if f.c.listCalls[1] != f.c.tag() || !res.NotModified || res.changed() || res.Unchanged != 1 || f.changes != 1 {
		t.Fatalf("304 sync: calls=%v res=%+v changes=%d", f.c.listCalls, res, f.changes)
	}
	if f.st.themes["shop"] != nil {
		t.Fatal("a 304 must not re-sync references")
	}

	// force skips the ETag and compares references again.
	res = f.sync(t, true)
	if f.c.listCalls[2] != "" || !slices.Equal(res.Updated, []string{"shop"}) || res.Unchanged != 0 || res.NotModified {
		t.Fatalf("forced sync: calls=%v res=%+v", f.c.listCalls, res)
	}
	if th := f.st.themes["shop"]; th == nil || th.Filename != "globals.css" {
		t.Fatalf("theme restored: %+v", th)
	}

	// A 304 still repairs a cached row edited behind the sync's back.
	f.st.projects["shop"].Description = "local edit"
	res = f.sync(t, false)
	if !slices.Equal(res.Updated, []string{"shop"}) || res.NotModified || f.project(t, "shop").Description != "" {
		t.Fatalf("304 with a drifted row: %+v", res)
	}

	// A changed catalogue has a new ETag: the full list comes back.
	f.c.systems[0].Description = "Now described"
	res = f.sync(t, false)
	if !slices.Equal(res.Updated, []string{"shop"}) || f.project(t, "shop").Description != "Now described" {
		t.Fatalf("changed catalogue: %+v", res)
	}
}

func TestCliffHub_SyncListProjectsFailure(t *testing.T) {
	f := newChpFixture(t)
	f.st.fail = chpFailOn("list", "", errChpBoom)
	if _, err := f.s.Sync(context.Background(), true); !errors.Is(err, errChpBoom) {
		t.Fatalf("list projects failure: %v", err)
	}
	if f.changes != 0 || f.s.Status().LastError != errChpBoom.Error() {
		t.Fatal("a failed sync changes nothing and is reported")
	}
}

func TestCliffHub_SyncLinksByNameAppendOnly(t *testing.T) {
	f := newChpFixture(t)
	f.st.projects["booking"] = &model.CodingProject{
		Key: "booking", Name: "Booking Portal", CreatedBy: "u-alice",
		Description: "ex desc", DesignNotes: "ex notes",
		AppURL: "https://stg.example.com",
		Repos: []model.ProjectRepo{
			{Path: "grp/web", Role: "frontend", DefaultBranch: "main"},
			{Path: "grp/api", Role: "backend"},
		},
		Links: []model.ProjectLink{{URL: "https://figma.example.com/f"}},
	}
	f.c.systems = []cliffhub.System{{
		ID: "sys-1", Name: " booking PORTAL ", IsActive: true, Description: "hub desc",
		URLs:      []cliffhub.URL{{TypeKey: "docs", URL: "not a url"}},
		RepoLinks: []cliffhub.RepoLink{{Label: "web", URL: "https://git.example.com/grp/web.git"}},
		Screens:   []cliffhub.Screen{{ID: "scr-1", Page: "Home", ImageSHA256: chpSHA([]byte("home"))}},
	}}
	f.c.images["scr-1"] = []byte("home")

	res := f.sync(t, false)
	if !slices.Equal(res.Linked, []string{"booking"}) || len(res.Created)+len(res.Pushed) != 0 {
		t.Fatalf("result: %+v", res)
	}
	ups := f.c.writesOf("update")
	if len(ups) != 1 || ups[0].actor != "alice@example.com" || ups[0].id != "sys-1" {
		t.Fatalf("one append as the project's creator: %+v", ups)
	}
	in := ups[0].in
	if in.Name != nil || in.Description != nil {
		t.Fatal("what CliffHub already holds is never overwritten")
	}
	if in.DesignNotes == nil || *in.DesignNotes != "ex notes" || in.ProjectType == nil || *in.ProjectType != "fullstack" {
		t.Fatalf("empty fields are filled: %+v", in)
	}
	if in.URLs == nil || !slices.Equal(*in.URLs, []cliffhub.URL{{TypeKey: "docs", URL: "not a url"}, {TypeKey: "staging", URL: "https://stg.example.com"}}) {
		t.Fatalf("urls keep every existing entry and append the app link: %+v", in.URLs)
	}
	wantLinks := []cliffhub.RepoLink{
		{Label: "web", URL: "https://git.example.com/grp/web.git", Role: "frontend", DefaultBranch: "main"},
		{Label: "grp/api", URL: "https://git.example.com/grp/api", Role: "backend"},
	}
	if in.RepoLinks == nil || !slices.Equal(*in.RepoLinks, wantLinks) {
		t.Fatalf("repo links: %+v", in.RepoLinks)
	}
	if in.DesignLinks == nil || len(*in.DesignLinks) != 1 || (*in.DesignLinks)[0].Label != "https://figma.example.com/f" {
		t.Fatalf("design links: %+v", in.DesignLinks)
	}
	p := f.project(t, "booking")
	if p.SystemID != "sys-1" || p.Description != "hub desc" || p.Archived || len(p.Repos) != 2 {
		t.Fatalf("the row takes the system's values once linked: %+v", p)
	}
	// The linked project's screens came along (the write response had none).
	if scr := f.st.screens["booking"]["scr-1"]; scr == nil || scr.AttachmentID == "" {
		t.Fatalf("screens imported on link: %+v", f.st.screens["booking"])
	}
}

func TestCliffHub_SyncLinkRefusedIsRetried(t *testing.T) {
	f := newChpFixture(t)
	f.st.projects["shop"] = &model.CodingProject{Key: "shop", Name: "Shop", UpdatedBy: "u-bob", Description: "d"}
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Shop", ProjectType: "frontend", IsActive: true}}
	refusal := &cliffhub.Error{Status: 422, Message: "nope"}
	f.c.fail = chpFailOn("update", "", refusal)

	for range 2 {
		res := f.sync(t, true)
		if len(res.Linked)+len(res.Pushed)+len(res.Created) != 0 {
			t.Fatalf("a refused link leaves the project alone: %+v", res)
		}
	}
	if f.project(t, "shop").SystemID != "" || len(f.c.writesOf("create")) != 0 {
		t.Fatal("refused link: no system id, and no second system is created")
	}
	if !strings.Contains(f.s.pushErrs["shop"], "nope") || len(f.c.writesOf("update")) != 2 {
		t.Fatalf("the failure is remembered and retried: %v", f.s.pushErrs)
	}
	f.c.fail = nil
	if res := f.sync(t, true); !slices.Equal(res.Linked, []string{"shop"}) {
		t.Fatalf("retry links: %+v", res)
	}
	if _, ok := f.s.pushErrs["shop"]; ok {
		t.Fatal("a success forgets the failure")
	}
}

func TestCliffHub_SyncLinkWithNothingToAdd(t *testing.T) {
	f := newChpFixture(t)
	f.st.projects["shop"] = &model.CodingProject{Key: "shop", Name: "Shop"}
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Shop", ProjectType: "frontend", IsActive: true}}
	res := f.sync(t, false)
	if !slices.Equal(res.Linked, []string{"shop"}) || len(f.c.writes) != 0 {
		t.Fatalf("link without a write: %+v writes=%+v", res, f.c.writes)
	}
	if f.project(t, "shop").SystemID != "sys-1" {
		t.Fatal("linked")
	}
}

func TestCliffHub_SyncUpdateFailure(t *testing.T) {
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Shop", ProjectType: "frontend", IsActive: true}}
	f.sync(t, false)
	f.c.systems[0].Description = "changed"
	f.st.fail = chpFailOn("update", "shop", errChpBoom)
	if _, err := f.s.Sync(context.Background(), false); !errors.Is(err, errChpBoom) {
		t.Fatalf("update failure: %v", err)
	}
}

func TestCliffHub_SyncArchiveRules(t *testing.T) {
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{
		{ID: "sys-1", Name: "Keep", ProjectType: "frontend", IsActive: true},
		{ID: "sys-2", Name: "Gone", ProjectType: "frontend", IsActive: true},
		{ID: "sys-3", Name: "Off", ProjectType: "frontend", IsActive: true},
		{ID: "sys-4", Name: "Untyped", ProjectType: "backend", IsActive: true},
	}
	f.sync(t, false)
	f.st.projects["already"] = &model.CodingProject{Key: "already", Name: "Already", SystemID: "sys-x", Archived: true}

	// sys-2 deleted, sys-3 archived, sys-4 no longer a project.
	f.c.systems = []cliffhub.System{
		f.c.systems[0],
		{ID: "sys-3", Name: "Off", ProjectType: "frontend", IsActive: false},
		{ID: "sys-4", Name: "Untyped", IsActive: true},
	}
	res := f.sync(t, false)
	if !slices.Equal(res.Archived, []string{"gone"}) {
		t.Fatalf("only the deleted system's project is retired (not one already archived): %+v", res)
	}
	slices.Sort(res.Updated)
	if !slices.Equal(res.Updated, []string{"off", "untyped"}) {
		t.Fatalf("archived or untyped systems archive their projects: %+v", res)
	}
	for _, k := range []string{"gone", "off", "untyped", "already"} {
		if !f.project(t, k).Archived {
			t.Fatalf("%s must be archived", k)
		}
	}
	if f.project(t, "keep").Archived {
		t.Fatal("a present system keeps its project")
	}
	if p := f.project(t, "gone"); p.SystemID != "sys-2" || !p.UpdatedAt.Equal(chpNow) {
		t.Fatalf("the retired row stays linked: %+v", p)
	}

	// An empty list is never read as "everything was deleted".
	f.c.systems = []cliffhub.System{}
	res = f.sync(t, false)
	if len(res.Archived) != 0 || f.project(t, "keep").Archived {
		t.Fatalf("an empty catalogue archives nothing: %+v", res)
	}
}

func TestCliffHub_SyncArchiveFailure(t *testing.T) {
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{
		{ID: "sys-1", Name: "Keep", ProjectType: "frontend", IsActive: true},
		{ID: "sys-2", Name: "Gone", ProjectType: "frontend", IsActive: true},
	}
	f.sync(t, false)
	f.c.systems = f.c.systems[:1]
	f.st.fail = chpFailOn("update", "gone", errChpBoom)
	if _, err := f.s.Sync(context.Background(), false); !errors.Is(err, errChpBoom) {
		t.Fatalf("archive failure: %v", err)
	}
}

func TestCliffHub_SyncPushesLocalProjects(t *testing.T) {
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Other", ProjectType: "backend", IsActive: true}}
	f.st.projects["ex-only"] = &model.CodingProject{Key: "ex-only", Name: "Ex Only", UpdatedBy: "u-bob",
		Repos: []model.ProjectRepo{{Path: "grp/infra", Role: "infra", URL: "https://git.example.com/grp/infra"}}}
	f.st.projects["retired"] = &model.CodingProject{Key: "retired", Name: "Retired", CreatedBy: "u-bob", Archived: true}
	f.st.themes["ex-only"] = &model.ProjectTheme{ProjectKey: "ex-only", CSS: "b{}", Filename: "globals.css", UpdatedBy: "u-alice"}
	f.img.data["att-1"] = []byte("png")
	f.img.refs["att-1"] = map[string]bool{model.ScreenAttachmentRef("local-1"): true}
	f.st.screens["ex-only"] = map[string]*model.ProjectScreen{
		"local-1": {ID: "local-1", ProjectKey: "ex-only", Page: "Dash", Viewport: model.ScreenViewportDesktop,
			AttachmentID: "att-1", UploadedBy: "u-alice", CreatedAt: chpNow, UpdatedAt: chpNow},
	}

	res := f.sync(t, false)
	if !slices.Equal(res.Pushed, []string{"ex-only"}) || len(res.Updated) != 0 {
		t.Fatalf("result: %+v", res)
	}
	creates := f.c.writesOf("create")
	if len(creates) != 1 || creates[0].actor != "bob@example.com" || *creates[0].in.Name != "Ex Only" || *creates[0].in.ProjectType != "infra" {
		t.Fatalf("the archived project stays; the other is created as its author: %+v", creates)
	}
	if rl := *creates[0].in.RepoLinks; len(rl) != 1 || rl[0].URL != "https://git.example.com/grp/infra" {
		t.Fatalf("a repo keeps its own link when it matches its path: %+v", rl)
	}
	p := f.project(t, "ex-only")
	if p.SystemID != "sys-new-1" || p.Archived || !slices.Equal(p.AgentEmails, []string{"bob@example.com"}) {
		t.Fatalf("pushed row: %+v", p)
	}
	if f.project(t, "retired").SystemID != "" {
		t.Fatal("an archived local project is not pushed")
	}
	// ex's own theme and screen went to the new system.
	themeUps := f.c.writesOf("update")
	if len(themeUps) != 1 || themeUps[0].actor != "alice@example.com" || *themeUps[0].in.ThemeCSS != "b{}" || *themeUps[0].in.ThemeFilename != "globals.css" {
		t.Fatalf("theme pushed as whoever last set it: %+v", themeUps)
	}
	scrs := f.c.writesOf("createScreen")
	if len(scrs) != 1 || scrs[0].actor != "alice@example.com" || string(scrs[0].image) != "png" || scrs[0].screen.Page != "Dash" {
		t.Fatalf("screen pushed as its uploader: %+v", scrs)
	}
	rows := f.st.screens["ex-only"]
	moved := rows["scr-new-2"]
	if len(rows) != 1 || moved == nil || moved.SourceSHA256 != chpSHA([]byte("png")) || moved.AttachmentID != "att-1" {
		t.Fatalf("the screen row takes CliffHub's id: %+v", rows)
	}
	if !f.img.has("att-1", model.ScreenAttachmentRef("scr-new-2")) || f.img.has("att-1", model.ScreenAttachmentRef("local-1")) {
		t.Fatalf("the image reference moves with the screen: %+v", f.img.refs)
	}
	if sys := f.s.cached("sys-new-1"); sys.ThemeCSS != "b{}" {
		t.Fatalf("the cache remembers the theme write: %+v", sys)
	}

	// Next full sync: everything already agrees.
	res = f.sync(t, true)
	if res.changed() {
		t.Fatalf("a second sync has nothing to do: %+v", res)
	}
}

func TestCliffHub_SyncPushFailures(t *testing.T) {
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Other", ProjectType: "backend", IsActive: true}}
	f.st.projects["ex-only"] = &model.CodingProject{Key: "ex-only", Name: "Ex Only", CreatedBy: "u-bob"}
	f.c.fail = chpFailOn("create", "", &cliffhub.Error{Status: 500, Message: "down"})
	for range 2 {
		if res := f.sync(t, true); len(res.Pushed) != 0 {
			t.Fatalf("a refused push is not reported as pushed: %+v", res)
		}
	}
	if !strings.Contains(f.s.pushErrs["ex-only"], "down") || len(f.c.writesOf("create")) != 2 {
		t.Fatal("the failure is remembered and retried every sync")
	}

	f.c.fail = nil
	f.st.fail = chpFailOn("update", "ex-only", errChpBoom)
	if _, err := f.s.Sync(context.Background(), true); !errors.Is(err, errChpBoom) {
		t.Fatalf("saving the pushed row fails the sync: %v", err)
	}
	if _, ok := f.s.pushErrs["ex-only"]; ok {
		t.Fatal("the push itself succeeded")
	}
}

func TestCliffHub_SyncRefsFailureIsLoggedNotFatal(t *testing.T) {
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Shop", ProjectType: "frontend", IsActive: true}}
	f.st.fail = chpFailOn("getTheme", "", errChpBoom)
	res := f.sync(t, false)
	if !slices.Equal(res.Created, []string{"shop"}) {
		t.Fatalf("the row is synced even when its references are not: %+v", res)
	}
}

func TestCliffHub_SyncOnceAndRunSync(t *testing.T) {
	f := newChpFixture(t)
	ctx := context.Background()

	f.c.fail = chpFailOn("list", "", errChpBoom)
	f.s.syncOnce(ctx, true)
	if f.s.Status().LastError == "" {
		t.Fatal("a failing pass is recorded")
	}
	f.c.fail = nil
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Shop", ProjectType: "frontend", IsActive: true}}
	f.s.syncOnce(ctx, true)
	if f.st.projects["shop"] == nil || f.changes != 1 {
		t.Fatal("a changing pass creates the project")
	}
	f.s.syncOnce(ctx, false)
	if f.changes != 1 {
		t.Fatal("a quiet pass changes nothing")
	}

	// RunSync: one forced pass at once, then one per tick until ctx ends.
	f2 := newChpFixture(t)
	f2.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Catalogue only", IsActive: true}}
	runCtx, cancel := context.WithCancel(ctx)
	f2.c.onList = func(n int) {
		if n == 3 {
			cancel()
		}
	}
	done := make(chan struct{})
	go func() {
		f2.s.RunSync(runCtx, time.Millisecond)
		close(done)
	}()
	<-done
	// The loop may take one more tick before it sees the cancellation.
	if len(f2.c.listCalls) < 3 || f2.c.listCalls[0] != "" || f2.c.listCalls[1] == "" {
		t.Fatalf("boot pass is forced, ticks use the ETag: %v", f2.c.listCalls)
	}
}

func TestCliffHub_SyncThemeArms(t *testing.T) {
	ctx := context.Background()
	f := newChpFixture(t)
	p := &model.CodingProject{Key: "k", CreatedBy: "u-bob"}
	sys := cliffhub.System{ID: "sys-1"}
	f.c.systems = []cliffhub.System{sys}

	if changed, err := f.s.syncTheme(ctx, p, sys, true); changed || err != nil {
		t.Fatalf("no theme anywhere: %v %v", changed, err)
	}
	f.st.fail = chpFailOn("getTheme", "", errChpBoom)
	if _, err := f.s.syncTheme(ctx, p, sys, false); !errors.Is(err, errChpBoom) {
		t.Fatalf("read failure: %v", err)
	}
	f.st.fail = nil

	// fresh: ex's theme goes to a system without one, as p's creator when no
	// one is named on the theme.
	f.st.themes["k"] = &model.ProjectTheme{ProjectKey: "k", CSS: "x{}", Filename: "a.css"}
	f.c.fail = chpFailOn("update", "", &cliffhub.Error{Status: 500, Message: "down"})
	if _, err := f.s.syncTheme(ctx, p, sys, true); err == nil {
		t.Fatal("a refused theme push fails")
	}
	f.c.fail = nil
	if changed, err := f.s.syncTheme(ctx, p, sys, true); changed || err != nil {
		t.Fatalf("theme push: %v %v", changed, err)
	}
	if w := f.c.writesOf("update"); w[len(w)-1].actor != "bob@example.com" || f.s.cached("sys-1").ThemeCSS != "x{}" {
		t.Fatalf("pushed as the creator and cached: %+v", w)
	}

	// Not fresh: a system without a theme removes ex's copy.
	if changed, err := f.s.syncTheme(ctx, p, sys, false); !changed || err != nil || f.st.themes["k"] != nil {
		t.Fatalf("theme removed: %v %v", changed, err)
	}
	// A system theme replaces a missing, different or renamed local one.
	sys.ThemeCSS = "y{}"
	if changed, err := f.s.syncTheme(ctx, p, sys, false); !changed || err != nil || f.st.themes["k"].Filename != "theme.css" {
		t.Fatalf("theme imported: %v %v %+v", changed, err, f.st.themes["k"])
	}
	sys.ThemeFilename = "globals.css"
	if changed, _ := f.s.syncTheme(ctx, p, sys, false); !changed || f.st.themes["k"].Filename != "globals.css" {
		t.Fatal("a renamed theme is rewritten")
	}
	if changed, err := f.s.syncTheme(ctx, p, sys, false); changed || err != nil {
		t.Fatal("an equal theme is left alone")
	}
}

func TestCliffHub_SyncScreensImportUpdateDelete(t *testing.T) {
	ctx := context.Background()
	f := newChpFixture(t)
	p := &model.CodingProject{Key: "k", CreatedBy: "u-bob"}
	f.c.images = map[string][]byte{"s-new": []byte("new"), "s-img": []byte("v2"), "s-blank": []byte("b")}
	sys := cliffhub.System{ID: "sys-1", Screens: []cliffhub.Screen{
		{ID: "s-new", Page: "Booking detail", Viewport: "mobile", State: "default", ImageSHA256: chpSHA([]byte("new")),
			CreatedAt: "2026-01-02T03:04:05Z", UpdatedAt: "bad"},
		{ID: "s-same", Page: "Same", Viewport: "desktop", ImageSHA256: "h-same", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"},
		{ID: "s-meta", Page: "Meta", Viewport: "tablet", State: "empty", ImageSHA256: "h-meta"},
		{ID: "s-img", Page: "Img", ImageSHA256: chpSHA([]byte("v2"))},
		{ID: "s-blank", Page: "???", ImageSHA256: chpSHA([]byte("b"))},
	}}
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.st.screens["k"] = map[string]*model.ProjectScreen{
		"s-same": {ID: "s-same", ProjectKey: "k", Page: "Same", Viewport: "desktop", SourceSHA256: "h-same", AttachmentID: "att-same", CreatedAt: day, UpdatedAt: day},
		"s-meta": {ID: "s-meta", ProjectKey: "k", Page: "Old meta", Viewport: "desktop", SourceSHA256: "h-meta", AttachmentID: "att-meta", UploadedBy: "u-alice"},
		"s-img":  {ID: "s-img", ProjectKey: "k", Page: "Img", SourceSHA256: "h-v1", AttachmentID: "att-v1", UploadedBy: "u-alice"},
		"s-gone": {ID: "s-gone", ProjectKey: "k", Page: "Gone", SourceSHA256: "h-gone", AttachmentID: "att-gone"},
	}
	f.img.refs["att-v1"] = map[string]bool{model.ScreenAttachmentRef("s-img"): true}
	f.img.refs["att-gone"] = map[string]bool{model.ScreenAttachmentRef("s-gone"): true}

	changed, err := f.s.syncScreens(ctx, p, sys)
	if !changed || err != nil {
		t.Fatalf("screens: %v %v", changed, err)
	}
	rows := f.st.screens["k"]
	if len(rows) != 5 || rows["s-gone"] != nil {
		t.Fatalf("rows: %v", chpKeys(rows))
	}
	nw := rows["s-new"]
	if nw.Viewport != "mobile" || nw.State != "" || !nw.CreatedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) ||
		!nw.UpdatedAt.Equal(chpNow) || nw.SourceSHA256 != chpSHA([]byte("new")) || nw.AttachmentID == "" {
		t.Fatalf("new screen: %+v", nw)
	}
	if !f.img.has(nw.AttachmentID, model.ScreenAttachmentRef("s-new")) {
		t.Fatal("an imported screen holds a reference on its image")
	}
	if m := rows["s-meta"]; m.Page != "Meta" || m.Viewport != "desktop" || m.State != "empty" || m.AttachmentID != "att-meta" || m.UploadedBy != "u-alice" {
		t.Fatalf("a metadata change keeps the image and uploader: %+v", m)
	}
	if im := rows["s-img"]; im.AttachmentID == "att-v1" || f.img.has("att-v1", model.ScreenAttachmentRef("s-img")) || im.SourceSHA256 != chpSHA([]byte("v2")) {
		t.Fatalf("a changed image is re-imported and the old one released: %+v", im)
	}
	if f.img.has("att-gone", model.ScreenAttachmentRef("s-gone")) {
		t.Fatal("a screen deleted in CliffHub releases its image")
	}
	names := []string{}
	for _, imp := range f.img.imported {
		names = append(names, imp.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"booking-detail", "img", "screen"}) {
		t.Fatalf("imported image names: %v", names)
	}
	if f.img.imported[1].Name != "img" || f.img.imported[1].CreatedBy != "u-alice" {
		t.Fatalf("a re-imported image keeps its uploader: %+v", f.img.imported)
	}

	// Everything agrees now: nothing changes.
	if changed, err := f.s.syncScreens(ctx, p, sys); changed || err != nil {
		t.Fatalf("second pass: %v %v", changed, err)
	}
}

func TestCliffHub_SyncScreensFailures(t *testing.T) {
	ctx := context.Background()
	p := &model.CodingProject{Key: "k", CreatedBy: "u-bob"}
	newSys := cliffhub.System{ID: "sys-1", Screens: []cliffhub.Screen{{ID: "s-1", Page: "P", ImageSHA256: "h1"}}}

	cases := []struct {
		name  string
		setup func(f *chpFixture)
		sys   cliffhub.System
	}{
		{"list screens", func(f *chpFixture) { f.st.fail = chpFailOn("listScreens", "", errChpBoom) }, newSys},
		{"download", func(f *chpFixture) { f.c.fail = chpFailOn("image", "", errChpBoom) }, newSys},
		{"import", func(f *chpFixture) { f.img.fail = chpFailOn("import", "", errChpBoom) }, newSys},
		{"add ref", func(f *chpFixture) { f.img.fail = chpFailOn("addRef", "", errChpBoom) }, newSys},
		{"put after import", func(f *chpFixture) { f.st.fail = chpFailOn("putScreen", "", errChpBoom) }, newSys},
		{"put metadata", func(f *chpFixture) {
			f.st.screens["k"] = map[string]*model.ProjectScreen{"s-1": {ID: "s-1", ProjectKey: "k", Page: "Old", SourceSHA256: "h1"}}
			f.st.fail = chpFailOn("putScreen", "", errChpBoom)
		}, newSys},
		{"delete gone", func(f *chpFixture) {
			f.st.screens["k"] = map[string]*model.ProjectScreen{"s-x": {ID: "s-x", ProjectKey: "k", SourceSHA256: "hx"}}
			f.st.fail = chpFailOn("deleteScreen", "", errChpBoom)
		}, cliffhub.System{ID: "sys-1"}},
		{"push local", func(f *chpFixture) {
			f.st.screens["k"] = map[string]*model.ProjectScreen{"s-x": {ID: "s-x", ProjectKey: "k", AttachmentID: "att"}}
			f.img.fail = chpFailOn("open", "", errChpBoom)
		}, cliffhub.System{ID: "sys-1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newChpFixture(t)
			tc.setup(f)
			if _, err := f.s.syncScreens(ctx, p, tc.sys); !errors.Is(err, errChpBoom) {
				t.Fatalf("want the failure, got %v", err)
			}
		})
	}

	// A failed row write releases the reference the import just took.
	f := newChpFixture(t)
	f.st.fail = chpFailOn("putScreen", "", errChpBoom)
	_, _ = f.s.syncScreens(ctx, p, newSys)
	if f.img.has("att-imp-1", model.ScreenAttachmentRef("s-1")) {
		t.Fatal("the new image reference must be released")
	}
}

func TestCliffHub_PushScreenFailures(t *testing.T) {
	ctx := context.Background()
	p := &model.CodingProject{Key: "k", CreatedBy: "u-bob"}
	ls := &model.ProjectScreen{ID: "local", ProjectKey: "k", Page: "P", AttachmentID: "att"}
	cases := []struct {
		name  string
		setup func(f *chpFixture)
	}{
		{"read image", func(f *chpFixture) { f.img.fail = chpFailOn("read", "", errChpBoom) }},
		{"create upstream", func(f *chpFixture) { f.c.fail = chpFailOn("createScreen", "", errChpBoom) }},
		{"add ref", func(f *chpFixture) { f.img.fail = chpFailOn("addRef", "", errChpBoom) }},
		{"put row", func(f *chpFixture) { f.st.fail = chpFailOn("putScreen", "", errChpBoom) }},
		{"delete old row", func(f *chpFixture) { f.st.fail = chpFailOn("deleteScreen", "", errChpBoom) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newChpFixture(t)
			f.img.data["att"] = []byte("img")
			tc.setup(f)
			if err := f.s.pushScreen(ctx, p, "sys-1", ls); !errors.Is(err, errChpBoom) {
				t.Fatalf("want the failure, got %v", err)
			}
		})
	}
	// No uploader named: the project's creator acts.
	f := newChpFixture(t)
	f.img.data["att"] = []byte("img")
	if err := f.s.pushScreen(ctx, p, "sys-1", ls); err != nil || f.c.writes[0].actor != "bob@example.com" {
		t.Fatalf("push: %v %+v", err, f.c.writes)
	}
}

func TestCliffHub_SyncValidationOnMissingSystem(t *testing.T) {
	f := newChpFixture(t)
	if _, err := f.s.current(context.Background(), "nope"); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("missing system: %v", err)
	}
}
