package agents

import (
	"slices"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/cliffhub"
	"github.com/DigitalTolk/ex/internal/model"
)

func TestCliffHub_ApplySystemKeepsNameWhenBlank(t *testing.T) {
	p := &model.CodingProject{Name: "Kept", Archived: true}
	applySystem(p, cliffhub.System{ID: "sys-1", Name: "  ", ProjectType: "frontend", IsActive: true})
	if p.Name != "Kept" || p.SystemID != "sys-1" || p.Archived || p.Links == nil || p.Repos == nil || p.AgentEmails == nil {
		t.Fatalf("applied: %+v", p)
	}
	applySystem(p, cliffhub.System{ID: "sys-1", IsActive: true})
	if !p.Archived {
		t.Fatal("a system no longer marked as a project archives it")
	}
}

func TestCliffHub_AgentEmailsOf(t *testing.T) {
	got := agentEmailsOf(cliffhub.System{
		AgentEmails:    []string{" A@x.com", "a@x.com", "", "b@x.com"},
		AgentEmployees: []cliffhub.AgentEmployee{{Email: "ignored@x.com"}},
	})
	if !slices.Equal(got, []string{"a@x.com", "b@x.com"}) {
		t.Fatalf("the list wins, lowercased and deduplicated: %v", got)
	}
	got = agentEmailsOf(cliffhub.System{AgentEmployees: []cliffhub.AgentEmployee{{Email: "C@x.com"}, {Email: "c@x.com"}}})
	if !slices.Equal(got, []string{"c@x.com"}) {
		t.Fatalf("a write response names employees: %v", got)
	}
	if got := agentEmailsOf(cliffhub.System{}); got == nil || len(got) != 0 {
		t.Fatalf("nobody is an empty list: %v", got)
	}
}

func TestCliffHub_AppURLOf(t *testing.T) {
	cases := []struct {
		urls []cliffhub.URL
		want string
	}{
		{[]cliffhub.URL{{TypeKey: "prod", URL: "https://p.example.com"}, {TypeKey: "staging", URL: "https://s.example.com"}}, "https://s.example.com"},
		{[]cliffhub.URL{{TypeKey: "docs", URL: "https://d.example.com"}, {TypeKey: "prod", URL: " https://p.example.com "}}, "https://p.example.com"},
		{[]cliffhub.URL{{TypeKey: "staging", URL: "nope"}, {TypeKey: "docs", URL: "https://d.example.com"}}, "https://d.example.com"},
		{[]cliffhub.URL{{TypeKey: "staging", URL: "mailto:x@example.com"}}, ""},
		{nil, ""},
	}
	for _, tc := range cases {
		if got := appURLOf(tc.urls); got != tc.want {
			t.Fatalf("%+v: got %q, want %q", tc.urls, got, tc.want)
		}
	}
}

func TestCliffHub_RepoPathOf(t *testing.T) {
	cases := map[string]string{
		"https://git.example.com/grp/sub/repo.git":     "grp/sub/repo",
		"https://git.example.com/grp/repo/-/tree/main": "grp/repo",
		" grp/repo/ ":                      "grp/repo",
		"https://git.example.com":          "",
		"https://git.example.com/solo":     "",
		"repo":                             "",
		"grp/has space":                    "",
		"git@git.example.com:grp/repo.git": "git@git.example.com:grp/repo",
	}
	for in, want := range cases {
		if got := repoPathOf(in); got != want {
			t.Fatalf("repoPathOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCliffHub_GuessProjectType(t *testing.T) {
	repos := func(roles ...string) []model.ProjectRepo {
		out := []model.ProjectRepo{}
		for _, r := range roles {
			out = append(out, model.ProjectRepo{Path: "g/" + r, Role: r})
		}
		return out
	}
	cases := []struct {
		p    model.CodingProject
		want string
	}{
		{model.CodingProject{Repos: repos("frontend", "backend")}, "fullstack"},
		{model.CodingProject{Repos: repos("frontend", "infra")}, "frontend"},
		{model.CodingProject{Repos: repos("mobile", "backend")}, "mobile"},
		{model.CodingProject{Repos: repos("backend"), DesignNotes: "airy"}, "frontend"},
		{model.CodingProject{UILibrary: "shadcn"}, "frontend"},
		{model.CodingProject{Links: []model.ProjectLink{{URL: "https://f.example.com"}}}, "frontend"},
		{model.CodingProject{Repos: repos("backend", "infra")}, "backend"},
		{model.CodingProject{Repos: repos("infra")}, "infra"},
		{model.CodingProject{Repos: repos("other")}, "other"},
		{model.CodingProject{}, "other"},
	}
	for i, tc := range cases {
		if got := guessProjectType(&tc.p); got != tc.want {
			t.Fatalf("case %d: got %q, want %q", i, got, tc.want)
		}
	}
}

func TestCliffHub_RepoLink(t *testing.T) {
	for host, want := range map[string]string{
		"":                        "grp/repo",
		"git.example.com":         "https://git.example.com/grp/repo",
		"http://git.example.com/": "http://git.example.com/grp/repo",
	} {
		s := NewCliffHubProjects(newChpClient(), nil, nil, nil, host, "")
		if got := s.repoLink("grp/repo"); got != want {
			t.Fatalf("host %q: got %q, want %q", host, got, want)
		}
	}
}

func TestCliffHub_SameSyncedFields(t *testing.T) {
	a := &model.CodingProject{Key: "a", Name: "A", Links: []model.ProjectLink{}, Repos: []model.ProjectRepo{}, AgentEmails: []string{}, CreatedBy: "u-1"}
	b := &model.CodingProject{Key: "b", Name: "A", UpdatedAt: chpNow}
	if !sameSyncedFields(a, b) {
		t.Fatal("empty and nil lists agree, and fields CliffHub does not own are ignored")
	}
	b.AgentEmails = []string{"x@example.com"}
	if sameSyncedFields(a, b) {
		t.Fatal("agent emails are synced")
	}
	b.AgentEmails, b.Archived = nil, true
	if sameSyncedFields(a, b) {
		t.Fatal("archived is synced")
	}
}

func TestCliffHub_UniqueProjectKey(t *testing.T) {
	taken := map[string]bool{"shop": true, "shop-2": true, "system-sys-1": true}
	if got := uniqueProjectKey("shop", "sys-9", taken); got != "shop-3" {
		t.Fatalf("got %q", got)
	}
	if got := uniqueProjectKey("fresh", "sys-9", taken); got != "fresh" {
		t.Fatalf("got %q", got)
	}
	if got := uniqueProjectKey("", "sys-1", taken); got != "system-sys-1-2" {
		t.Fatalf("a name with no letters uses the system id: %q", got)
	}
}

func TestCliffHub_ScreenHelpers(t *testing.T) {
	now := chpNow
	sc := screenFromSystem("k", cliffhub.Screen{ID: "s", Page: "P", Viewport: "mobile", State: "loading",
		CreatedAt: "2026-02-03T04:05:06.123Z", UpdatedAt: ""}, now)
	if sc.Viewport != model.ScreenViewportMobile || sc.State != "loading" || sc.ProjectKey != "k" ||
		!sc.CreatedAt.Equal(time.Date(2026, 2, 3, 4, 5, 6, 123e6, time.UTC)) || !sc.UpdatedAt.Equal(now) {
		t.Fatalf("screen: %+v", sc)
	}
	if got := screenFileName(cliffhub.Screen{Page: "Booking Detail!"}); got != "booking-detail" {
		t.Fatalf("file name: %q", got)
	}
	if got := screenFileName(cliffhub.Screen{}); got != "screen" {
		t.Fatalf("fallback file name: %q", got)
	}
	in := screenInputOf(&model.ProjectScreen{Page: "P", Description: "D", Viewport: "mobile", State: "S", SeenBy: "admin", Route: "/r"})
	if in != (cliffhub.ScreenInput{Page: "P", Description: "D", Viewport: "mobile", State: "S", SeenBy: "admin", Route: "/r"}) {
		t.Fatalf("screen input: %+v", in)
	}
	other := *sc
	other.Route = "/x"
	if sameScreen(sc, &other) || !sameScreen(sc, sc) {
		t.Fatal("sameScreen compares the synced fields")
	}
}

func TestCliffHub_CachedAndRemember(t *testing.T) {
	s := NewCliffHubProjects(newChpClient(), nil, nil, nil, "", "")
	if got := s.cached("sys-1"); got.ID != "sys-1" || got.Name != "" {
		t.Fatalf("an unknown system is a zero one with its id: %+v", got)
	}
	s.etag = "e"
	s.remember(cliffhub.System{ID: "sys-1", Name: "A", Screens: []cliffhub.Screen{{ID: "s1"}}})
	if s.etag != "" || len(s.systems) != 1 {
		t.Fatal("remember appends and drops the ETag")
	}
	s.remember(cliffhub.System{ID: "sys-1", Name: "B"})
	if got := s.cached("sys-1"); got.Name != "B" || len(got.Screens) != 1 {
		t.Fatalf("a write response keeps the listed screens: %+v", got)
	}
	s.remember(cliffhub.System{ID: "sys-1", Name: "C", Screens: []cliffhub.Screen{}})
	if got := s.cached("sys-1"); got.Name != "C" || len(got.Screens) != 0 {
		t.Fatalf("a response with screens replaces them: %+v", got)
	}
	if !contains([]string{"a", "b"}, "b") || contains(nil, "a") {
		t.Fatal("contains")
	}
}
