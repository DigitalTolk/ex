package agents

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/cliffhub"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
	"github.com/DigitalTolk/ex/internal/store"
)

func TestCliffHub_SaveRefusalIsValidation(t *testing.T) {
	ctx := context.Background()
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Shop", ProjectType: "frontend", IsActive: true}}
	f.sync(t, false)

	// Someone CliffHub has no employee for, with no fallback: refused as a
	// validation error the Projects page can show, and p keeps its values.
	p := f.project(t, "shop")
	p.Description = "Sells"
	f.c.fail = chpFailOn("update", "", &cliffhub.Error{Status: 422, Code: "unknown_actor", Message: "who?"})
	err := f.s.Save(ctx, "u-bob", p)
	if !errors.Is(err, service.ErrValidation) || !strings.Contains(err.Error(), "who?") {
		t.Fatalf("unknown actor: %v", err)
	}
	if p.SystemID != "sys-1" || p.Description != "Sells" || f.s.cached("sys-1").Description != "" {
		t.Fatalf("a refused save changes neither p nor the cache: %+v", p)
	}
}

func TestCliffHub_SaveAppendsOnly(t *testing.T) {
	ctx := context.Background()
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{
		ID: "sys-1", Name: "Shop", ProjectType: "backend", IsActive: true, Description: "hub",
		URLs:        []cliffhub.URL{{TypeKey: "prod", URL: "https://shop.example.com"}},
		RepoLinks:   []cliffhub.RepoLink{{Label: "api", URL: "https://git.example.com/grp/api", Role: "backend"}, {Label: "dup", URL: "grp/api"}, {Label: "wiki", URL: "https://wiki.example.com"}},
		DesignLinks: []cliffhub.Link{{Label: "Figma", URL: "https://figma.example.com"}},
		Screens:     []cliffhub.Screen{{ID: "scr-1", Page: "Home"}},
	}}
	f.sync(t, false)

	// The cached row learns a default branch, a repo and a link, and someone
	// cleared the description and app link locally: only additions go out.
	p := f.project(t, "shop")
	p.Description, p.AppURL = "", "https://other.example.com"
	p.Repos = []model.ProjectRepo{
		{Path: "grp/api", Role: model.RepoRoleOther, DefaultBranch: "develop"},
		{Path: "grp/web", Role: "frontend", URL: "https://elsewhere.example.com/x/y", Label: "Web"},
	}
	p.Links = append(p.Links, model.ProjectLink{URL: "https://figma.example.com"}, model.ProjectLink{Label: " ", URL: " "}, model.ProjectLink{Label: "Style", URL: "https://style.example.com"})
	if err := f.s.Save(ctx, "u-bob", p); err != nil {
		t.Fatal(err)
	}
	w := f.c.writesOf("update")
	if len(w) != 1 || w[0].actor != "bob@example.com" {
		t.Fatalf("one update as bob: %+v", w)
	}
	in := w[0].in
	if in.Description != nil || in.URLs != nil || in.ProjectType != nil || in.Name != nil {
		t.Fatalf("nothing CliffHub holds is cleared or replaced: %+v", in)
	}
	wantRepos := []cliffhub.RepoLink{
		{Label: "api", URL: "https://git.example.com/grp/api", Role: "backend", DefaultBranch: "develop"},
		{Label: "dup", URL: "grp/api"},
		{Label: "wiki", URL: "https://wiki.example.com"},
		{Label: "Web", URL: "https://git.example.com/grp/web", Role: "frontend"},
	}
	if in.RepoLinks == nil || !slices.Equal(*in.RepoLinks, wantRepos) {
		t.Fatalf("repo links: %+v", in.RepoLinks)
	}
	if in.DesignLinks == nil || !slices.Equal(*in.DesignLinks, []cliffhub.Link{{Label: "Figma", URL: "https://figma.example.com"}, {Label: "Style", URL: "https://style.example.com"}}) {
		t.Fatalf("design links: %+v", in.DesignLinks)
	}
	if p.Description != "hub" || p.AppURL != "https://shop.example.com" {
		t.Fatalf("p takes back what CliffHub holds: %+v", p)
	}
	if sys := f.s.cached("sys-1"); len(sys.Screens) != 1 {
		t.Fatalf("a write keeps the cached screens: %+v", sys)
	}

	// Saving again with nothing new sends nothing.
	if err := f.s.Save(ctx, "u-bob", p); err != nil || len(f.c.writesOf("update")) != 1 {
		t.Fatalf("idempotent save: %v %d", err, len(f.c.writesOf("update")))
	}

	// A refused append fails the save.
	p.UILibrary = "shadcn"
	f.c.fail = chpFailOn("update", "", &cliffhub.Error{Status: 500, Message: "down"})
	if err := f.s.Save(ctx, "u-bob", p); err == nil || errors.Is(err, service.ErrValidation) {
		t.Fatalf("a 5xx is not a validation error: %v", err)
	}
}

func TestCliffHub_SaveUnlinkedAndUncached(t *testing.T) {
	ctx := context.Background()
	f := newChpFixture(t)
	// A project with no system stays in ex alone: Save sends nothing, reads
	// nothing and leaves it unlinked (systems are added in CliffHub only).
	p := &model.CodingProject{Key: "new", Name: "New", Description: "d", Repos: []model.ProjectRepo{{Path: "grp/new", Role: "backend"}}}
	if err := f.s.Save(ctx, "u-alice", p); err != nil || p.SystemID != "" || p.Description != "d" || len(f.c.writes) != 0 || len(f.c.listCalls) != 0 {
		t.Fatalf("an unlinked project is not written to CliffHub: %v %+v writes=%+v lists=%v", err, p, f.c.writes, f.c.listCalls)
	}

	// Linked to a system the cache does not have: the list is read afresh.
	f.c.systems = append(f.c.systems, cliffhub.System{ID: "sys-x", Name: "X", ProjectType: "backend", IsActive: true})
	f.s.systems = nil
	q := &model.CodingProject{Key: "x", Name: "X", SystemID: "sys-x", Description: "d"}
	if err := f.s.Save(ctx, "u-alice", q); err != nil {
		t.Fatal(err)
	}
	if f.c.listCalls[len(f.c.listCalls)-1] != "" || f.s.etag != "" || q.Description != "d" {
		t.Fatalf("refetched then appended: %v %+v", f.c.listCalls, q)
	}

	gone := &model.CodingProject{Key: "g", SystemID: "sys-gone"}
	if err := f.s.Save(ctx, "u-alice", gone); !errors.Is(err, service.ErrValidation) || !strings.Contains(err.Error(), "sys-gone") {
		t.Fatalf("a system CliffHub no longer has: %v", err)
	}
	f.c.fail = chpFailOn("list", "", errChpBoom)
	if err := f.s.Save(ctx, "u-alice", gone); !errors.Is(err, errChpBoom) {
		t.Fatalf("list failure: %v", err)
	}
}

func TestCliffHub_SaveScreen(t *testing.T) {
	ctx := context.Background()
	f := newChpFixture(t)
	f.img.data["att"] = []byte("img")
	linked := &model.CodingProject{Key: "k", SystemID: "sys-1"}

	if err := f.s.SaveScreen(ctx, "u-alice", &model.CodingProject{Key: "k"}, &model.ProjectScreen{}, true, true); err != nil || len(f.c.writes) != 0 {
		t.Fatal("an unlinked project's screen stays in ex")
	}
	if err := f.s.SaveScreen(ctx, "u-alice", linked, &model.ProjectScreen{ID: "local"}, false, true); err != nil || len(f.c.writes) != 0 {
		t.Fatal("an existing screen CliffHub never had is left for the sync")
	}

	f.s.etag = "e"
	sc := &model.ProjectScreen{ID: "local", Page: "Home", Viewport: "mobile", AttachmentID: "att"}
	if err := f.s.SaveScreen(ctx, "u-alice", linked, sc, true, false); err != nil {
		t.Fatal(err)
	}
	if sc.ID != "scr-new-1" || sc.SourceSHA256 != chpSHA([]byte("img")) || f.s.etag != "" {
		t.Fatalf("a new screen takes CliffHub's id: %+v", sc)
	}
	if w := f.c.writes[0]; w.op != "createScreen" || w.actor != "alice@example.com" || string(w.image) != "img" || w.screen.Viewport != "mobile" {
		t.Fatalf("create: %+v", w)
	}

	if err := f.s.SaveScreen(ctx, "u-alice", linked, sc, false, false); err != nil {
		t.Fatal(err)
	}
	if w := f.c.writes[1]; w.op != "updateScreen" || w.image != nil || w.id != "sys-1/scr-new-1" {
		t.Fatalf("a metadata update sends no image: %+v", w)
	}
	if err := f.s.SaveScreen(ctx, "u-alice", linked, sc, false, true); err != nil || string(f.c.writes[2].image) != "img" {
		t.Fatalf("an image change sends the image: %v", err)
	}

	f.img.fail = chpFailOn("open", "", errChpBoom)
	if err := f.s.SaveScreen(ctx, "u-alice", linked, sc, false, true); !errors.Is(err, errChpBoom) {
		t.Fatalf("image read failure: %v", err)
	}
	f.img.fail = nil
	f.c.fail = chpFailOn("updateScreen", "", errChpBoom)
	if err := f.s.SaveScreen(ctx, "u-alice", linked, sc, false, false); !errors.Is(err, errChpBoom) {
		t.Fatalf("upstream failure: %v", err)
	}
}

func TestCliffHub_DeleteScreenUpstream(t *testing.T) {
	ctx := context.Background()
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{ID: "sys-1", Screens: []cliffhub.Screen{{ID: "scr-1"}, {ID: "scr-2"}}}}
	linked := &model.CodingProject{Key: "k", SystemID: "sys-1"}

	if err := f.s.DeleteScreenUpstream(ctx, "u-alice", &model.CodingProject{}, &model.ProjectScreen{SourceSHA256: "h"}); err != nil ||
		f.s.DeleteScreenUpstream(ctx, "u-alice", linked, &model.ProjectScreen{ID: "scr-1"}) != nil || len(f.c.writes) != 0 {
		t.Fatal("unlinked projects and screens CliffHub never had are not deleted upstream")
	}
	f.s.etag = "e"
	if err := f.s.DeleteScreenUpstream(ctx, "u-bob", linked, &model.ProjectScreen{ID: "scr-1", SourceSHA256: "h"}); err != nil {
		t.Fatal(err)
	}
	if len(f.c.systems[0].Screens) != 1 || f.c.writes[0].actor != "bob@example.com" || f.s.etag != "" {
		t.Fatalf("deleted upstream as bob: %+v", f.c.writes)
	}
	f.c.fail = chpFailOn("deleteScreen", "", &cliffhub.Error{Status: 403, Message: "not yours"})
	if err := f.s.DeleteScreenUpstream(ctx, "u-bob", linked, &model.ProjectScreen{ID: "scr-2", SourceSHA256: "h"}); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("a 403 reads as validation: %v", err)
	}
}

func TestCliffHub_SaveTheme(t *testing.T) {
	ctx := context.Background()
	f := newChpFixture(t)
	f.c.systems = []cliffhub.System{{ID: "sys-1", ThemeCSS: "old{}", ThemeFilename: "old.css", Screens: []cliffhub.Screen{{ID: "scr-1"}}}}
	f.s.systems = chpClone(f.c.systems)
	linked := &model.CodingProject{Key: "k", SystemID: "sys-1"}

	if err := f.s.SaveTheme(ctx, "u-alice", &model.CodingProject{}, "a{}", "a.css"); err != nil || len(f.c.writes) != 0 {
		t.Fatal("an unlinked project's theme stays in ex")
	}
	if err := f.s.SaveTheme(ctx, "u-alice", linked, "new{}", "globals.css"); err != nil {
		t.Fatal(err)
	}
	if sys := f.s.cached("sys-1"); sys.ThemeCSS != "new{}" || sys.ThemeFilename != "globals.css" || len(sys.Screens) != 1 {
		t.Fatalf("cached theme (screens kept): %+v", sys)
	}
	if err := f.s.SaveTheme(ctx, "u-alice", linked, "", "ignored.css"); err != nil {
		t.Fatal(err)
	}
	if w := f.c.writes[1].in; *w.ThemeCSS != "" || *w.ThemeFilename != "" {
		t.Fatalf("removing the theme clears its filename too: %+v", w)
	}
	f.c.fail = chpFailOn("update", "", errChpBoom)
	if err := f.s.SaveTheme(ctx, "u-alice", linked, "x{}", "x.css"); !errors.Is(err, errChpBoom) {
		t.Fatalf("upstream failure: %v", err)
	}
}

func TestCliffHub_AsActorFallback(t *testing.T) {
	ctx := context.Background()
	f := newChpFixture(t)
	var seen []string
	call := func(err error) func(string) error {
		return func(email string) error {
			seen = append(seen, email)
			return err
		}
	}

	// No fallback configured.
	if err := f.s.asActor(ctx, "", call(nil)); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("no one to act as: %v", err)
	}
	if err := f.s.asActor(ctx, "u-noemail", call(nil)); !errors.Is(err, service.ErrValidation) || !strings.Contains(err.Error(), "Nomail") {
		t.Fatalf("no email: %v", err)
	}
	if len(seen) != 0 {
		t.Fatal("nothing is sent without someone to act as")
	}

	f.s.SetFallbackActor("  bot@example.com ")
	seen = nil
	if err := f.s.asActor(ctx, "", call(nil)); err != nil || !slices.Equal(seen, []string{"bot@example.com"}) {
		t.Fatalf("nobody named acts as the fallback: %v %v", err, seen)
	}
	seen = nil
	if err := f.s.asActor(ctx, "u-noemail", call(nil)); err != nil || !slices.Equal(seen, []string{"bot@example.com"}) {
		t.Fatalf("no email acts as the fallback: %v %v", err, seen)
	}
	// A failed user lookup is not covered by the fallback.
	seen = nil
	if err := f.s.asActor(ctx, "u-ghost", call(nil)); !errors.Is(err, store.ErrNotFound) || len(seen) != 0 {
		t.Fatalf("lookup failure: %v %v", err, seen)
	}

	unknown := &cliffhub.Error{Status: 422, Code: "unknown_actor", Message: "unknown"}
	seen = nil
	retried := 0
	err := f.s.asActor(ctx, "u-alice", func(email string) error {
		seen = append(seen, email)
		if email == "alice@example.com" {
			return unknown
		}
		retried++
		return nil
	})
	if err != nil || retried != 1 || !slices.Equal(seen, []string{"alice@example.com", "bot@example.com"}) {
		t.Fatalf("an unknown actor is retried as the fallback: %v %v", err, seen)
	}
	// The fallback itself unknown: no loop, the refusal comes back.
	seen = nil
	if err := f.s.asActor(ctx, "", call(unknown)); !errors.Is(err, service.ErrValidation) || len(seen) != 1 {
		t.Fatalf("the fallback is tried once: %v %v", err, seen)
	}
}

func TestCliffHub_EmailMap(t *testing.T) {
	f := newChpFixture(t)
	f.s.SetEmailMap(" Alice@Example.com = Alice@Hub.example.com ,bad,=x@y,z@y=,")
	if len(f.s.emailMap) != 1 {
		t.Fatalf("only complete pairs count: %v", f.s.emailMap)
	}
	if got := f.s.cliffhubEmail(&model.User{Email: "ALICE@example.com"}); got != "alice@hub.example.com" {
		t.Fatalf("mapped: %q", got)
	}
	if got := f.s.cliffhubEmail(&model.User{Email: " Bob@Example.com"}); got != "bob@example.com" {
		t.Fatalf("unmapped is lowercased: %q", got)
	}
	var seen string
	_ = f.s.asActor(context.Background(), "u-alice", func(e string) error { seen = e; return nil })
	if seen != "alice@hub.example.com" {
		t.Fatalf("writes act as the mapped employee: %q", seen)
	}
}

func TestCliffHub_UpstreamError(t *testing.T) {
	conflict := upstreamError(&cliffhub.Error{Status: http.StatusConflict, Message: "name taken"})
	if !errors.Is(conflict, service.ErrValidation) || !strings.HasPrefix(conflict.Error(), "CliffHub: name taken") {
		t.Fatalf("4xx: %v", conflict)
	}
	for _, err := range []error{
		&cliffhub.Error{Status: http.StatusUnauthorized, Message: "bad key"},
		&cliffhub.Error{Status: 500, Message: "down"},
		&cliffhub.Error{Status: 399},
		errChpBoom,
	} {
		if got := upstreamError(err); got != err {
			t.Fatalf("%v must pass through, got %v", err, got)
		}
	}
	if upstreamError(nil) != nil {
		t.Fatal("nil stays nil")
	}
}

// OnAccessList answers for a user ID (the Projects page edit rule): the
// same list CheckDevAccess reads, after looking the user up.
func TestCliffHub_OnAccessList(t *testing.T) {
	f := newChpFixture(t)
	ctx := context.Background()
	linked := &model.CodingProject{SystemID: "sys-1", AgentEmails: []string{"alice@example.com"}}

	if ok, err := f.s.OnAccessList(ctx, "u-alice", linked); err != nil || !ok {
		t.Fatalf("alice is listed: %v, %v", ok, err)
	}
	if ok, err := f.s.OnAccessList(ctx, "u-bob", linked); err != nil || ok {
		t.Fatalf("bob is not listed: %v, %v", ok, err)
	}
	if ok, err := f.s.OnAccessList(ctx, "u-noemail", linked); err != nil || ok {
		t.Fatalf("someone without an email is never listed: %v, %v", ok, err)
	}
	if ok, err := f.s.OnAccessList(ctx, "u-ghost", linked); !errors.Is(err, store.ErrNotFound) || ok {
		t.Fatalf("a failed user lookup must surface, got %v, %v", ok, err)
	}
}

func TestCliffHub_CheckDevAccess(t *testing.T) {
	f := newChpFixture(t)
	alice := &model.User{DisplayName: "Alice", Email: "Alice@example.com"}
	carol := &model.User{DisplayName: "Carol", Email: "carol@example.com"}
	linked := &model.CodingProject{SystemID: "sys-1", AgentEmails: []string{"alice@example.com"}}

	if err := f.s.CheckDevAccess(&model.CodingProject{}, carol); err != nil {
		t.Fatal("a project ex holds alone is open")
	}
	if f.s.CheckDevAccess(nil, carol) != nil || f.s.CheckDevAccess(linked, nil) != nil {
		t.Fatal("nothing to check")
	}
	if err := f.s.CheckDevAccess(linked, alice); err != nil {
		t.Fatalf("listed people may: %v", err)
	}
	err := f.s.CheckDevAccess(linked, carol)
	if !errors.Is(err, ErrNoDevAccess) || !strings.Contains(err.Error(), "Carol, you're not on this project's access list") ||
		!strings.Contains(err.Error(), "add you: https://hub.example.com/systems?system=sys-1&tab=project") {
		t.Fatalf("refusal names the user and links CliffHub: %v", err)
	}
	if err := f.s.CheckDevAccess(&model.CodingProject{SystemID: "sys-2"}, alice); !errors.Is(err, ErrNoDevAccess) {
		t.Fatal("an empty list means nobody")
	}

	// The email map decides who someone is in CliffHub.
	f.s.SetEmailMap("carol@example.com=alice@example.com")
	if err := f.s.CheckDevAccess(linked, carol); err != nil {
		t.Fatalf("mapped email: %v", err)
	}

	bare := NewCliffHubProjects(f.c, f.st, f.users, f.img, "", "")
	if err := bare.CheckDevAccess(linked, &model.User{DisplayName: "Dan"}); err == nil || !strings.HasSuffix(err.Error(), "Ask whoever manages the project to add you.") {
		t.Fatalf("no web url, no link: %v", err)
	}
	f.c.off = true
	if err := f.s.CheckDevAccess(linked, &model.User{DisplayName: "Dan"}); err != nil {
		t.Fatal("projects not from CliffHub are open")
	}
}
