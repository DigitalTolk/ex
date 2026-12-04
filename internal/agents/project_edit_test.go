package agents

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
)

// Who may change a project, across every edit (details, theme, screens):
// for a CliffHub project, the people on its dev access list (admins and its
// creator only if listed); for a project only ex holds, its creator or an
// admin. Everyone else gets a 403 that says which rule refused them.

// editOp is one way of changing project "acme" as caller.
type editOp func(ctx context.Context, f *projectFixture, caller ProjectCaller) error

// editSeedScreen is the screen the screen edits work on.
const editSeedScreen = "sc-seed"

var editOps = map[string]editOp{
	"details": func(ctx context.Context, f *projectFixture, c ProjectCaller) error {
		_, err := f.svc.Update(ctx, c, "acme", ProjectInput{Name: sp(f.store.projects["acme"].Name)})
		return err
	},
	"theme": func(ctx context.Context, f *projectFixture, c ProjectCaller) error {
		_, err := f.svc.Update(ctx, c, "acme", ProjectInput{ThemeCSS: sp(sampleTheme)})
		return err
	},
	"add screen": func(ctx context.Context, f *projectFixture, c ProjectCaller) error {
		att := "img-" + c.ID
		f.atts.add(att, c.ID, "image/png", 100)
		_, err := f.svc.AddScreen(ctx, c, "acme", ScreenInput{Page: sp("Settings"), Description: sp("d"), AttachmentID: sp(att)})
		return err
	},
	"update screen": func(ctx context.Context, f *projectFixture, c ProjectCaller) error {
		_, err := f.svc.UpdateScreen(ctx, c, "acme", editSeedScreen, ScreenInput{Page: sp("Start")})
		return err
	},
	"delete screen": func(ctx context.Context, f *projectFixture, c ProjectCaller) error {
		return f.svc.DeleteScreen(ctx, c, "acme", editSeedScreen)
	},
}

// editFixture is a project fixture with CliffHub wired in and project "acme"
// (created by alice, linked to a system when linked) holding one screen.
func editFixture(t *testing.T, linked bool) (*projectFixture, *upsFakeUpstream) {
	t.Helper()
	f, up := upsProjectFixture(t)
	f.store.projects["acme"] = &model.CodingProject{Key: "acme", Name: "Acme", CreatedBy: f.alice.ID}
	if linked {
		f.upsLinked("acme", "Acme")
	}
	f.atts.add("img-seed", f.alice.ID, "image/png", 100)
	f.store.screens["acme"] = map[string]*model.ProjectScreen{
		editSeedScreen: {ID: editSeedScreen, ProjectKey: "acme", Page: "Home", Description: "d", AttachmentID: "img-seed"},
	}
	return f, up
}

// editRefused asserts op was refused with a 403 naming want, and changed
// nothing here or in CliffHub.
func editRefused(t *testing.T, f *projectFixture, up *upsFakeUpstream, err error, want string) {
	t.Helper()
	if !errors.Is(err, service.ErrForbidden) || !strings.Contains(err.Error(), want) {
		t.Fatalf("want a 403 saying %q, got %v", want, err)
	}
	if len(up.calls) != 0 {
		t.Fatalf("a refused edit must not reach CliffHub: %v", up.calls)
	}
	if len(f.store.screens["acme"]) != 1 || f.store.screens["acme"][editSeedScreen].Page != "Home" {
		t.Fatalf("a refused edit must leave the screens alone: %+v", f.store.screens["acme"])
	}
	if _, ok := f.store.themes["acme"]; ok {
		t.Fatal("a refused edit must store no theme")
	}
	if p := f.store.projects["acme"]; p.UpdatedBy != "" {
		t.Fatalf("a refused edit must not touch the project: %+v", p)
	}
}

const (
	editListRefusal    = "you're not on this project's access list, so it's read-only for you"
	editCreatorRefusal = "only the project's creator or an admin can edit it"
)

func TestProjectEdit_LinkedProjectFollowsTheAccessList(t *testing.T) {
	ctx := context.Background()
	for name, op := range editOps {
		t.Run(name, func(t *testing.T) {
			t.Run("a member on the list may edit", func(t *testing.T) {
				f, _ := editFixture(t, true)
				if err := op(ctx, f, f.bob); err != nil {
					t.Fatalf("bob is on the list: %v", err)
				}
			})
			t.Run("its creator off the list may not", func(t *testing.T) {
				f, up := editFixture(t, true)
				up.denied["acme/u-alice"] = true
				editRefused(t, f, up, op(ctx, f, f.alice), editListRefusal)
			})
			t.Run("an admin off the list may not", func(t *testing.T) {
				f, up := editFixture(t, true)
				up.denied["acme/u-admin"] = true
				editRefused(t, f, up, op(ctx, f, f.admin), editListRefusal)
			})
			t.Run("a failed list lookup surfaces", func(t *testing.T) {
				f, up := editFixture(t, true)
				up.listErr = errUpsUpstream
				if err := op(ctx, f, f.bob); !errors.Is(err, errUpsUpstream) {
					t.Fatalf("want the lookup failure surfaced, got %v", err)
				}
				if len(up.calls) != 0 {
					t.Fatalf("nothing may reach CliffHub when the list can't be read: %v", up.calls)
				}
			})
			t.Run("with CliffHub off it is edited like any ex project", func(t *testing.T) {
				f, up := editFixture(t, true)
				up.enabled = false
				up.denied["acme/u-alice"] = true // the list no longer applies
				editRefused(t, f, up, op(ctx, f, f.bob), editCreatorRefusal)
				if err := op(ctx, f, f.alice); err != nil {
					t.Fatalf("the creator edits it: %v", err)
				}
			})
		})
	}
}

func TestProjectEdit_ExProjectNeedsCreatorOrAdmin(t *testing.T) {
	ctx := context.Background()
	for name, op := range editOps {
		t.Run(name, func(t *testing.T) {
			t.Run("its creator may edit", func(t *testing.T) {
				f, _ := editFixture(t, false)
				if err := op(ctx, f, f.alice); err != nil {
					t.Fatalf("creator: %v", err)
				}
			})
			t.Run("an admin may edit", func(t *testing.T) {
				f, _ := editFixture(t, false)
				if err := op(ctx, f, f.admin); err != nil {
					t.Fatalf("admin: %v", err)
				}
			})
			t.Run("another member may not", func(t *testing.T) {
				f, up := editFixture(t, false)
				editRefused(t, f, up, op(ctx, f, f.bob), editCreatorRefusal)
			})
			t.Run("a guest may not", func(t *testing.T) {
				f, up := editFixture(t, false)
				if err := op(ctx, f, f.guest); !errors.Is(err, service.ErrForbidden) {
					t.Fatalf("guest: want forbidden, got %v", err)
				}
				if len(up.calls) != 0 {
					t.Fatalf("a guest's edit must not reach CliffHub: %v", up.calls)
				}
			})
		})
	}
}

// The detail page learns whether the caller may edit (CanEdit) apart from
// whether they may delete (CanManage).
func TestProjectEdit_GetReportsCanEdit(t *testing.T) {
	ctx := context.Background()
	f, up := editFixture(t, true)
	up.denied["acme/u-alice"] = true
	up.denied["acme/u-admin"] = true
	cases := []struct {
		name              string
		caller            ProjectCaller
		canEdit, canManag bool
	}{
		{"member on the list", f.bob, true, false},
		{"creator off the list", f.alice, false, true},
		{"admin off the list", f.admin, false, true},
	}
	for _, tc := range cases {
		d, err := f.svc.Get(ctx, tc.caller, "acme")
		if err != nil || d.CanEdit != tc.canEdit || d.CanManage != tc.canManag {
			t.Fatalf("%s: canEdit %v canManage %v (%v), want %v / %v", tc.name, d != nil && d.CanEdit, d != nil && d.CanManage, err, tc.canEdit, tc.canManag)
		}
	}
	up.listErr = errUpsUpstream
	if _, err := f.svc.Get(ctx, f.bob, "acme"); !errors.Is(err, errUpsUpstream) {
		t.Fatalf("a failed list lookup must fail the detail, got %v", err)
	}
}
