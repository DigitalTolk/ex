package agents

import (
	"context"
	"errors"
	"testing"

	"github.com/DigitalTolk/ex/internal/cliffhub"
	"github.com/DigitalTolk/ex/internal/model"
)

// A screen ex pushed to CliffHub whose local re-key then failed is already
// in CliffHub. The next sync must adopt it: no second upload (a duplicate in
// CliffHub on every retry) and no imported copy beside the local row.
func TestCliffHub_SyncAdoptsAScreenItAlreadyPushed(t *testing.T) {
	for _, failOp := range []string{"putScreen", "deleteScreen"} {
		t.Run("after a failed "+failOp, func(t *testing.T) {
			ctx := context.Background()
			f := newChpFixture(t)
			f.c.systems = []cliffhub.System{{ID: "sys-1", Name: "Shop", ProjectType: "frontend", IsActive: true}}
			p := &model.CodingProject{Key: "k", SystemID: "sys-1", CreatedBy: "u-bob"}
			f.st.projects["k"] = p
			f.img.data["att"] = []byte("screen bytes")
			local := &model.ProjectScreen{ID: "local", ProjectKey: "k", Page: "Home", AttachmentID: "att", UploadedBy: "u-bob"}
			if err := f.st.PutScreen(ctx, local); err != nil {
				t.Fatal(err)
			}

			f.st.fail = chpFailOn(failOp, "", errChpBoom)
			if _, err := f.s.syncScreens(ctx, p, *f.c.find("sys-1")); err == nil {
				t.Fatal("the first sync should report the failed local write")
			}
			f.st.fail = nil
			if _, err := f.s.syncScreens(ctx, p, *f.c.find("sys-1")); err != nil {
				t.Fatalf("second sync: %v", err)
			}

			if got := len(f.c.writesOf("createScreen")); got != 1 {
				t.Fatalf("CliffHub got %d uploads, want 1 (no duplicate)", got)
			}
			if got := len(f.c.find("sys-1").Screens); got != 1 {
				t.Fatalf("CliffHub holds %d screens, want 1", got)
			}
			if len(f.img.imported) != 0 {
				t.Fatalf("the pushed screen must not be imported back as a copy: %+v", f.img.imported)
			}
			rows := f.st.screens["k"]
			if len(rows) != 1 {
				t.Fatalf("ex holds %d screens, want 1: %v", len(rows), chpKeys(rows))
			}
			for id, sc := range rows {
				if id != "scr-new-1" || sc.SourceSHA256 != chpSHA([]byte("screen bytes")) || sc.AttachmentID != "att" {
					t.Fatalf("the local row must take CliffHub's id and hash: %s %+v", id, sc)
				}
			}
			if !f.img.has("att", model.ScreenAttachmentRef("scr-new-1")) {
				t.Fatal("the image reference must follow the new id")
			}
		})
	}
}

// The edges of settling: what doesn't match is left for the normal sync, and
// every failure stops the sync with the error.
func TestCliffHub_SettlePushedScreensEdges(t *testing.T) {
	ctx := context.Background()
	img := []byte("screen bytes")
	sum := chpSHA(img)
	home := cliffhub.Screen{ID: "scr-1", Page: "Home", Viewport: model.ScreenViewportDesktop, ImageSHA256: sum}
	newFixture := func(t *testing.T) (*chpFixture, *model.CodingProject) {
		t.Helper()
		f := newChpFixture(t)
		p := &model.CodingProject{Key: "k", SystemID: "sys-1", CreatedBy: "u-bob"}
		f.st.projects["k"] = p
		f.img.data["att"] = img
		f.img.data["att-other"] = []byte("other bytes")
		return f, p
	}
	put := func(t *testing.T, f *chpFixture, sc *model.ProjectScreen) {
		t.Helper()
		if err := f.st.PutScreen(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}
	pending := &model.ProjectScreen{ID: "local", ProjectKey: "k", Page: "Home", AttachmentID: "att"}

	t.Run("an unreadable image stops the sync", func(t *testing.T) {
		f, p := newFixture(t)
		put(t, f, pending)
		f.img.fail = chpFailOn("read", "", errChpBoom)
		if _, err := f.s.syncScreens(ctx, p, cliffhub.System{ID: "sys-1", Screens: []cliffhub.Screen{home}}); !errors.Is(err, errChpBoom) {
			t.Fatalf("want the read failure, got %v", err)
		}
	})

	t.Run("other words are not the same screen", func(t *testing.T) {
		f, p := newFixture(t)
		put(t, f, &model.ProjectScreen{ID: "local", ProjectKey: "k", Page: "Checkout", AttachmentID: "att"})
		f.c.systems = []cliffhub.System{{ID: "sys-1", Screens: []cliffhub.Screen{home}}}
		if _, err := f.s.syncScreens(ctx, p, *f.c.find("sys-1")); err != nil {
			t.Fatal(err)
		}
		if got := len(f.c.writesOf("createScreen")); got != 1 {
			t.Fatalf("a different screen must still be pushed, got %d uploads", got)
		}
		if len(f.img.imported) != 1 {
			t.Fatalf("CliffHub's own screen must still be imported: %+v", f.img.imported)
		}
	})

	t.Run("two identical CliffHub screens adopt once", func(t *testing.T) {
		f, p := newFixture(t)
		put(t, f, pending)
		put(t, f, &model.ProjectScreen{ID: "local-b", ProjectKey: "k", Page: "Checkout", AttachmentID: "att-other"})
		twin := home
		twin.ID = "scr-2"
		if _, err := f.s.syncScreens(ctx, p, cliffhub.System{ID: "sys-1", Screens: []cliffhub.Screen{home, twin}}); err != nil {
			t.Fatal(err)
		}
		if f.st.screens["k"]["scr-1"] == nil || f.st.screens["k"]["local"] != nil {
			t.Fatalf("the row must take the first match: %v", chpKeys(f.st.screens["k"]))
		}
		if got := len(f.c.writesOf("createScreen")); got != 1 {
			t.Fatalf("only the unmatched row is uploaded, got %d", got)
		}
	})

	t.Run("a screen another image owns is left alone", func(t *testing.T) {
		f, p := newFixture(t)
		put(t, f, pending)
		put(t, f, &model.ProjectScreen{ID: "scr-1", ProjectKey: "k", Page: "Home", AttachmentID: "att-other", SourceSHA256: sum})
		if _, err := f.s.syncScreens(ctx, p, cliffhub.System{ID: "sys-1", Screens: []cliffhub.Screen{home}}); err != nil {
			t.Fatal(err)
		}
		if f.st.screens["k"]["scr-1"].AttachmentID != "att-other" {
			t.Fatal("the owning row must keep its image")
		}
		if len(f.c.writesOf("createScreen")) != 1 {
			t.Fatal("the unmatched row is pushed as its own screen")
		}
	})

	t.Run("a failed re-key stops the sync", func(t *testing.T) {
		f, p := newFixture(t)
		put(t, f, pending)
		f.img.fail = chpFailOn("addRef", "", errChpBoom)
		if _, err := f.s.syncScreens(ctx, p, cliffhub.System{ID: "sys-1", Screens: []cliffhub.Screen{home}}); !errors.Is(err, errChpBoom) {
			t.Fatalf("want the re-key failure, got %v", err)
		}
	})

	t.Run("a failed removal of the leftover row stops the sync", func(t *testing.T) {
		f, p := newFixture(t)
		put(t, f, pending)
		put(t, f, &model.ProjectScreen{ID: "scr-1", ProjectKey: "k", Page: "Home", AttachmentID: "att", SourceSHA256: sum})
		f.st.fail = chpFailOn("deleteScreen", "", errChpBoom)
		if _, err := f.s.syncScreens(ctx, p, cliffhub.System{ID: "sys-1", Screens: []cliffhub.Screen{home}}); !errors.Is(err, errChpBoom) {
			t.Fatalf("want the removal failure, got %v", err)
		}
	})
}
