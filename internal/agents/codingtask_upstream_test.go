package agents

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
)

// upsTaskStore is the task fake with a project listing that can fail.
type upsTaskStore struct {
	*fakeTaskStore
	listErr error
}

func (s *upsTaskStore) ListProjects(ctx context.Context) ([]*model.CodingProject, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.fakeTaskStore.ListProjects(ctx)
}

// upsTaskFixture is the task fixture with the fake CliffHub wired into the
// task service.
func upsTaskFixture(t *testing.T) (*taskFixture, *upsFakeUpstream) {
	t.Helper()
	fx := newTaskFixture(t)
	up := newUpsFakeUpstream()
	fx.svc.SetProjectUpstream(up)
	return fx, up
}

// upsAdminTaskFixture is upsTaskFixture with alice an admin, who without
// CliffHub may add a project that doesn't exist yet (with it, nobody may).
func upsAdminTaskFixture(t *testing.T) (*taskFixture, *upsFakeUpstream) {
	t.Helper()
	fx, up := upsTaskFixture(t)
	fx.makeAdmin("u-alice")
	return fx, up
}

// upsNothingCreated asserts a call left no project, channel, post or run.
func upsNothingCreated(t *testing.T, fx *taskFixture, key string) {
	t.Helper()
	if _, err := fx.tasks.GetProject(context.Background(), key); err == nil {
		t.Fatalf("project %q must not be recorded", key)
	}
	if len(fx.tasks.tasks) != 0 || len(fx.chans.channels) != 0 || len(fx.tmsgs.posts) != 0 || len(fx.runsByMode(model.RunModeTask)) != 0 {
		t.Fatalf("nothing may be created: tasks=%d channels=%d posts=%d", len(fx.tasks.tasks), len(fx.chans.channels), len(fx.tmsgs.posts))
	}
}

// upsSeedPortal records a CliffHub-linked project with one repo.
func upsSeedPortal(fx *taskFixture) {
	_ = fx.tasks.CreateProject(context.Background(), &model.CodingProject{Key: "portal", Name: "Portal", CreatedBy: "u-alice", SystemID: "sys-portal",
		Repos: []model.ProjectRepo{{Path: "dt/portal-api", Role: model.RepoRoleBackend}}})
}

func TestUps_TaskCheckDryRunCreatesNothing(t *testing.T) {
	ctx := context.Background()

	t.Run("new project with CliffHub off: reports the repos, records nothing", func(t *testing.T) {
		fx, up := upsAdminTaskFixture(t)
		up.enabled = false
		res, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{
			Project: "Booking Portal", Repos: bookingRepos, Title: "T", Goal: "g", BaseBranch: "develop", Check: true,
		})
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if !res.Checked || !res.ProjectCreated || res.Task != nil || res.Project == nil || res.Project.Key != "booking-portal" {
			t.Fatalf("check result = %+v", res)
		}
		if len(res.Repos) != 2 || res.Repos[0].Path != "dt/booking-portal-frontend" || res.Repos[0].BaseBranch != "develop" || res.Repos[1].Path != "dt/booking-portal-api" {
			t.Fatalf("check must report the repos the task would use: %+v", res.Repos)
		}
		if len(up.calls) != 0 {
			t.Fatalf("a check must not write CliffHub: %v", up.calls)
		}
		if len(up.checked) != 1 || up.checked[0] != "booking-portal/u-alice" {
			t.Fatalf("a check must still check dev access: %v", up.checked)
		}
		upsNothingCreated(t, fx, "booking-portal")
	})

	t.Run("new project with CliffHub on: a check is refused like a create", func(t *testing.T) {
		fx, up := upsAdminTaskFixture(t)
		_, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{
			Project: "Booking Portal", Repos: bookingRepos, Title: "T", Goal: "g", Check: true,
		})
		if !errors.Is(err, ErrProjectNotInCliffHub) || !strings.Contains(err.Error(), "Projects come from CliffHub here") {
			t.Fatalf("want ErrProjectNotInCliffHub, got %v", err)
		}
		if len(up.calls) != 0 || len(up.checked) != 0 {
			t.Fatalf("nothing may reach CliffHub: calls %v checked %v", up.calls, up.checked)
		}
		upsNothingCreated(t, fx, "booking-portal")
	})

	t.Run("known project: extra repos are not merged", func(t *testing.T) {
		fx, up := upsTaskFixture(t)
		_ = fx.tasks.CreateProject(ctx, &model.CodingProject{Key: "portal", Name: "Portal", CreatedBy: "u-alice",
			Repos: []model.ProjectRepo{{Path: "dt/portal-api", Role: model.RepoRoleBackend}}})
		res, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{
			Project: "Portal", Repos: []RepoInput{{Path: "dt/portal-web", Role: model.RepoRoleFrontend}}, Title: "T", Goal: "g", Check: true,
		})
		if err != nil || !res.Checked || res.ProjectCreated {
			t.Fatalf("check = %+v, %v", res, err)
		}
		if len(res.Repos) != 1 || res.Repos[0].Path != "dt/portal-web" {
			t.Fatalf("check must report the repos asked for: %+v", res.Repos)
		}
		p, _ := fx.tasks.GetProject(ctx, "portal")
		if len(p.Repos) != 1 || up.callCount("save:u-alice") != 0 {
			t.Fatalf("a check must not grow the project: %+v (calls %v)", p.Repos, up.calls)
		}
		if len(fx.tasks.tasks) != 0 || len(fx.tmsgs.posts) != 0 || len(fx.runsByMode(model.RunModeTask)) != 0 {
			t.Fatal("a check must create no task, post or run")
		}
	})

	t.Run("an active task still blocks a check", func(t *testing.T) {
		fx, _ := upsTaskFixture(t)
		upsSeedPortal(fx)
		if _, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{Project: "Portal", Title: "T", Goal: "g"}); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask2"), CreateTaskInput{Project: "Portal", Title: "T2", Goal: "g", Check: true}); !errors.Is(err, ErrTaskActive) {
			t.Fatalf("a check must report what a create would: want ErrTaskActive, got %v", err)
		}
	})

	t.Run("a check refuses without dev access", func(t *testing.T) {
		fx, up := upsTaskFixture(t)
		upsSeedPortal(fx)
		up.denied["portal/u-alice"] = true
		if _, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{Project: "Portal", Title: "T", Goal: "g", Check: true}); !errors.Is(err, ErrNoDevAccess) {
			t.Fatalf("want ErrNoDevAccess, got %v", err)
		}
		if len(fx.tasks.tasks) != 0 || len(fx.chans.channels) != 0 || len(fx.tmsgs.posts) != 0 || len(fx.runsByMode(model.RunModeTask)) != 0 {
			t.Fatal("a refused check must create nothing")
		}
	})
}

func TestUps_TaskCreateNeverRegistersProjectUpstream(t *testing.T) {
	ctx := context.Background()

	cases := map[string]struct {
		admin, check bool
		repos        []RepoInput
	}{
		"an admin with repos":    {admin: true, repos: bookingRepos},
		"an admin without repos": {admin: true},
		"a member with repos":    {repos: bookingRepos},
		"a member without repos": {},
		"a member's check":       {check: true, repos: bookingRepos},
	}
	for name, tc := range cases {
		t.Run(name+": an unknown project is refused, pointing at CliffHub", func(t *testing.T) {
			fx, up := upsTaskFixture(t)
			if tc.admin {
				fx.makeAdmin("u-alice")
			}
			_, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{Project: "Booking Portal", Repos: tc.repos, Title: "T", Goal: "g", Check: tc.check})
			// Its own error, not project_unknown: that one has the agent
			// collect repos and retry, which can never work here.
			if !errors.Is(err, ErrProjectNotInCliffHub) || errors.Is(err, ErrProjectUnknown) || errors.Is(err, ErrNoDevAccess) ||
				!strings.Contains(err.Error(), `no project "Booking Portal" exists. Projects come from CliffHub here`) {
				t.Fatalf("want ErrProjectNotInCliffHub, got %v", err)
			}
			if len(up.calls) != 0 || len(up.checked) != 0 {
				t.Fatalf("nothing may reach CliffHub: calls %v checked %v", up.calls, up.checked)
			}
			upsNothingCreated(t, fx, "booking-portal")
		})
	}

	t.Run("a disabled upstream lets an admin's task add the project in ex", func(t *testing.T) {
		fx, up := upsAdminTaskFixture(t)
		up.enabled = false
		res, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{Project: "Booking Portal", Repos: bookingRepos, Title: "T", Goal: "g"})
		if err != nil || !res.ProjectCreated || res.Task == nil {
			t.Fatalf("create = %+v, %v", res, err)
		}
		if len(up.calls) != 0 {
			t.Fatalf("a disabled CliffHub must not be written: %v", up.calls)
		}
		if p, _ := fx.tasks.GetProject(ctx, "booking-portal"); p == nil || p.SystemID != "" || len(p.Repos) != 2 {
			t.Fatalf("the ex-only project has no system: %+v", p)
		}
	})
}

func TestUps_TaskCreateRefusesWithoutDevAccess(t *testing.T) {
	ctx := context.Background()
	fx, up := upsTaskFixture(t)
	_ = fx.tasks.CreateProject(ctx, &model.CodingProject{Key: "acme", Name: "Acme", SystemID: "sys-acme",
		Repos: []model.ProjectRepo{{Path: "dt/acme", Role: model.RepoRoleBackend}}})
	_ = fx.tasks.CreateProject(ctx, &model.CodingProject{Key: "empty", Name: "Empty", SystemID: "sys-empty"})
	up.denied["acme/u-alice"] = true
	up.denied["empty/u-alice"] = true

	_, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{Project: "Acme", Title: "T", Goal: "g"})
	if !errors.Is(err, ErrNoDevAccess) {
		t.Fatalf("someone off the access list must be refused, got %v", err)
	}
	if len(fx.tasks.tasks) != 0 || len(fx.chans.channels) != 0 || len(fx.tmsgs.posts) != 0 || len(fx.runsByMode(model.RunModeTask)) != 0 {
		t.Fatal("a refused task must leave no channel, card or run")
	}
	// The repos check comes first: a project with none says so.
	if _, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask2"), CreateTaskInput{Project: "Empty", Title: "T", Goal: "g"}); !errors.Is(err, ErrProjectUnknown) {
		t.Fatalf("a project without repos must be reported before the access check, got %v", err)
	}
	// Someone on the list gets their task.
	res, err := fx.svc.Create(ctx, fx.intakeRunAs(t, testDevID, "ask3", "u-bob"), CreateTaskInput{Project: "Acme", Title: "T", Goal: "g"})
	if err != nil || res.Task == nil || res.Task.RequesterID != "u-bob" {
		t.Fatalf("an allowed requester must get the task: %+v, %v", res, err)
	}
}

func TestUps_TaskProjectChangesSaveUpstream(t *testing.T) {
	ctx := context.Background()
	seed := upsSeedPortal

	t.Run("merged repos are written to CliffHub", func(t *testing.T) {
		fx, up := upsTaskFixture(t)
		seed(fx)
		if _, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{Project: "Portal", Repos: []RepoInput{{Path: "dt/portal-web", Role: model.RepoRoleFrontend}}, Title: "T", Goal: "g"}); err != nil {
			t.Fatal(err)
		}
		if len(up.saved) != 1 || len(up.saved[0].Repos) != 2 || up.callCount("save:u-alice") != 1 {
			t.Fatalf("the grown repo list must reach CliffHub as the requester: %+v", up.saved)
		}
		if p, _ := fx.tasks.GetProject(ctx, "portal"); len(p.Repos) != 2 {
			t.Fatalf("the cache must hold the grown list: %+v", p.Repos)
		}
	})

	t.Run("a CliffHub refusal is best effort", func(t *testing.T) {
		fx, up := upsTaskFixture(t)
		seed(fx)
		up.saveErr = errUpsUpstream
		res, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{Project: "Portal", Repos: []RepoInput{{Path: "dt/portal-web", Role: model.RepoRoleFrontend}}, Title: "T", Goal: "g"})
		if err != nil || res.Task == nil {
			t.Fatalf("a failed write-through must not fail the task: %v", err)
		}
		if p, _ := fx.tasks.GetProject(ctx, "portal"); len(p.Repos) != 2 {
			t.Fatalf("the cache is updated either way: %+v", p.Repos)
		}
	})

	t.Run("a disabled upstream is not written", func(t *testing.T) {
		fx, up := upsTaskFixture(t)
		seed(fx)
		up.enabled = false
		if _, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), CreateTaskInput{Project: "Portal", Repos: []RepoInput{{Path: "dt/portal-web", Role: model.RepoRoleFrontend}}, Title: "T", Goal: "g"}); err != nil {
			t.Fatal(err)
		}
		if up.callCount("save:u-alice") != 0 {
			t.Fatal("a disabled CliffHub must not be written")
		}
	})

	t.Run("a learned default branch is written to CliffHub", func(t *testing.T) {
		fx, up := upsTaskFixture(t)
		seed(fx)
		fx.svc.learnDefaultBranch(ctx, "u-alice", "portal", "dt/portal-api", "develop")
		if len(up.saved) != 1 || up.saved[0].Repos[0].DefaultBranch != "develop" {
			t.Fatalf("the learned branch must reach CliffHub: %+v", up.saved)
		}
		if p, _ := fx.tasks.GetProject(ctx, "portal"); p.Repos[0].DefaultBranch != "develop" {
			t.Fatalf("the cache must learn it too: %+v", p.Repos)
		}
	})
}

func TestUps_TaskListProjectsSkipsArchived(t *testing.T) {
	ctx := context.Background()
	fx, _ := upsTaskFixture(t)
	_ = fx.tasks.CreateProject(ctx, &model.CodingProject{Key: "live", Name: "Live"})
	_ = fx.tasks.CreateProject(ctx, &model.CodingProject{Key: "gone", Name: "Gone", Archived: true})
	got, err := fx.svc.ListProjects(ctx)
	if err != nil || len(got) != 1 || got[0].Key != "live" {
		t.Fatalf("archived projects must never be listed: %+v, %v", got, err)
	}

	boom := errors.New("dynamo down")
	fx.svc.tasks = &upsTaskStore{fakeTaskStore: fx.tasks, listErr: boom}
	if _, err := fx.svc.ListProjects(ctx); !errors.Is(err, boom) {
		t.Fatalf("a listing failure must surface, got %v", err)
	}
}

// Without CliffHub only an admin adds a project, from a dev task too: anyone
// else's task for a project that doesn't exist yet is refused before the
// repos are asked for, in a check as in a real create. (With CliffHub on,
// nobody adds one from ex: see TestUps_TaskCreateNeverRegistersProjectUpstream.)
func TestUps_TaskNewProjectNeedsAnAdmin(t *testing.T) {
	ctx := context.Background()
	asks := map[string]CreateTaskInput{
		"with repos":    {Project: "Booking Portal", Repos: bookingRepos, Title: "T", Goal: "g"},
		"without repos": {Project: "Booking Portal", Title: "T", Goal: "g"},
		"a check":       {Project: "Booking Portal", Repos: bookingRepos, Title: "T", Goal: "g", Check: true},
	}
	for name, in := range asks {
		t.Run(name, func(t *testing.T) {
			fx, up := upsTaskFixture(t)
			up.enabled = false
			_, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), in)
			if !errors.Is(err, ErrNoDevAccess) || !strings.Contains(err.Error(), `no project "Booking Portal" exists yet and only an admin can add one`) {
				t.Fatalf("a member's task for a new project must be refused, got %v", err)
			}
			if len(up.calls) != 0 || len(up.checked) != 0 {
				t.Fatalf("a refused task must not reach CliffHub: calls %v, checked %v", up.calls, up.checked)
			}
			upsNothingCreated(t, fx, "booking-portal")
		})
	}

	t.Run("without CliffHub too", func(t *testing.T) {
		fx := newTaskFixture(t)
		if _, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), asks["with repos"]); !errors.Is(err, ErrNoDevAccess) {
			t.Fatalf("want ErrNoDevAccess, got %v", err)
		}
		upsNothingCreated(t, fx, "booking-portal")
	})

	t.Run("an existing project still takes a member's task", func(t *testing.T) {
		fx, _ := upsTaskFixture(t)
		_ = fx.tasks.CreateProject(ctx, &model.CodingProject{Key: "booking-portal", Name: "Booking Portal",
			Repos: []model.ProjectRepo{{Path: "dt/booking-portal-api", Role: model.RepoRoleBackend}}})
		res, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), asks["without repos"])
		if err != nil || res.Task == nil || res.ProjectCreated {
			t.Fatalf("a member's task on a known project must go ahead: %+v, %v", res, err)
		}
	})
}

// A linked project's repo list grows only from a task whose requester is on
// its dev access list (the Projects page edit rule); being its creator or an
// admin does not count.
func TestUps_TaskLinkedProjectGrowsOnlyFromTheAccessList(t *testing.T) {
	ctx := context.Background()
	fx, up := upsAdminTaskFixture(t)
	_ = fx.tasks.CreateProject(ctx, &model.CodingProject{Key: "portal", Name: "Portal", CreatedBy: "u-alice", SystemID: "sys-portal",
		Repos: []model.ProjectRepo{{Path: "dt/portal-api", Role: model.RepoRoleBackend}}})
	up.denied["portal/u-alice"] = true
	extra := CreateTaskInput{Project: "Portal", Repos: []RepoInput{{Path: "dt/portal-web", Role: model.RepoRoleFrontend}}, Title: "T", Goal: "g"}

	if _, err := fx.svc.Create(ctx, fx.intakeRun(t, testDevID, "ask1"), extra); !errors.Is(err, ErrNoDevAccess) {
		t.Fatalf("an admin off the access list must be refused, got %v", err)
	}
	if p, _ := fx.tasks.GetProject(ctx, "portal"); len(p.Repos) != 1 || up.callCount("save:u-alice") != 0 {
		t.Fatalf("someone off the access list must not grow the project: %+v (calls %v)", p.Repos, up.calls)
	}

	// Bob (a plain member, not the creator) is on the list: his repos land.
	if _, err := fx.svc.Create(ctx, fx.intakeRunAs(t, testDevID, "ask2", "u-bob"), extra); err != nil {
		t.Fatal(err)
	}
	if p, _ := fx.tasks.GetProject(ctx, "portal"); len(p.Repos) != 2 || up.callCount("save:u-bob") != 1 {
		t.Fatalf("someone on the access list grows the project: %+v (calls %v)", p.Repos, up.calls)
	}
}
