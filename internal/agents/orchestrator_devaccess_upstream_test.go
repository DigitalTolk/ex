package agents

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
)

// upsThreadMessages records which thread each orchestrator post lands in
// (the shared fake drops that argument).
type upsThreadMessages struct {
	*fakeOrchMessages
	mu    sync.Mutex
	roots []string
}

func (m *upsThreadMessages) SendAsAgentRun(ctx context.Context, agentID, invokerID, parentID, parentType, body, parentMessageID, runID string, attachmentIDs ...string) (*model.Message, error) {
	m.mu.Lock()
	m.roots = append(m.roots, parentMessageID)
	m.mu.Unlock()
	return m.fakeOrchMessages.SendAsAgentRun(ctx, agentID, invokerID, parentID, parentType, body, parentMessageID, runID, attachmentIDs...)
}

// upsDevAccessFixture is the task fixture with the booking-portal project on
// record, the dev access check wired into the orchestrator and thread-aware
// post recording.
func upsDevAccessFixture(t *testing.T) (*taskFixture, *upsFakeUpstream, *upsThreadMessages) {
	t.Helper()
	fx := newTaskFixture(t)
	_ = fx.tasks.CreateProject(context.Background(), &model.CodingProject{Key: "booking-portal", Name: "Booking Portal", SystemID: "sys-bp",
		Repos: []model.ProjectRepo{{Path: "dt/booking-portal-frontend", Role: model.RepoRoleFrontend}}})
	up := newUpsFakeUpstream()
	fx.orch.SetDevAccess(up)
	msgs := &upsThreadMessages{fakeOrchMessages: fx.msgs}
	fx.orch.messages = msgs
	return fx, up, msgs
}

func TestUps_DevAccessStartTaskRun(t *testing.T) {
	ctx := context.Background()
	msg := &model.Message{ID: "kick", ParentID: "chan1", ParentMessageID: "card1", AuthorID: testDevID}

	t.Run("a requester off the list gets no run", func(t *testing.T) {
		fx, up, _ := upsDevAccessFixture(t)
		task := fx.seedTask(model.TaskStateCreated)
		up.denied["booking-portal/u-alice"] = true
		alice, _ := fx.users.GetUser(ctx, "u-alice")
		if err := fx.orch.StartTaskRun(ctx, task, alice, msg, "go"); !errors.Is(err, ErrNoDevAccess) {
			t.Fatalf("want ErrNoDevAccess, got %v", err)
		}
		if runs := fx.runsByMode(model.RunModeTask); len(runs) != 0 {
			t.Fatalf("a refused requester must get no run, got %d", len(runs))
		}
	})

	t.Run("an allowed requester gets the run", func(t *testing.T) {
		fx, up, _ := upsDevAccessFixture(t)
		task := fx.seedTask(model.TaskStateCreated)
		alice, _ := fx.users.GetUser(ctx, "u-alice")
		if err := fx.orch.StartTaskRun(ctx, task, alice, msg, "go"); err != nil {
			t.Fatal(err)
		}
		if runs := fx.runsByMode(model.RunModeTask); len(runs) != 1 || runs[0].TaskID != "t1" {
			t.Fatalf("an allowed requester must get the task run: %+v", runs)
		}
		if len(up.checked) != 1 || up.checked[0] != "booking-portal/u-alice" {
			t.Fatalf("the check must run against the task's project and requester: %v", up.checked)
		}
	})

	t.Run("a project no longer on record is not checked", func(t *testing.T) {
		fx, up, _ := upsDevAccessFixture(t)
		task := fx.seedTask(model.TaskStateCreated)
		task.ProjectKey = "elsewhere"
		up.denied["booking-portal/u-alice"] = true
		alice, _ := fx.users.GetUser(ctx, "u-alice")
		if err := fx.orch.StartTaskRun(ctx, task, alice, msg, "go"); err != nil {
			t.Fatalf("a task whose project is not listed has no access list: %v", err)
		}
		if len(up.checked) != 0 {
			t.Fatalf("no project means nothing to check: %v", up.checked)
		}
	})

	t.Run("a project lookup failure refuses the run", func(t *testing.T) {
		fx, _, _ := upsDevAccessFixture(t)
		task := fx.seedTask(model.TaskStateCreated)
		boom := errors.New("dynamo down")
		fx.orch.SetTaskStore(&upsTaskStore{fakeTaskStore: fx.tasks, listErr: boom})
		alice, _ := fx.users.GetUser(ctx, "u-alice")
		err := fx.orch.StartTaskRun(ctx, task, alice, msg, "go")
		if !errors.Is(err, boom) || !strings.Contains(err.Error(), "project lookup") {
			t.Fatalf("want the lookup failure surfaced, got %v", err)
		}
		if runs := fx.runsByMode(model.RunModeTask); len(runs) != 0 {
			t.Fatal("an unverified requester must get no run")
		}
	})
}

func TestUps_DevAccessDispatchTask(t *testing.T) {
	ctx := context.Background()
	refusal := "⛔ you are not on the access list for Booking Portal"

	t.Run("a thread reply from a refused requester is answered in the thread", func(t *testing.T) {
		fx, up, msgs := upsDevAccessFixture(t)
		fx.seedTask(model.TaskStateAwaitingTest)
		up.denied["booking-portal/u-alice"] = true
		fx.orch.OnMessage(ctx, &model.Message{ID: "m2", ParentID: "chan1", ParentMessageID: "card1", AuthorID: "u-alice", Body: "try again"}, service.ParentChannel, nil)
		if runs := fx.runsByMode(model.RunModeTask); len(runs) != 0 {
			t.Fatalf("a refused requester must get no run, got %d", len(runs))
		}
		if len(msgs.posts) != 1 || msgs.posts[0] != refusal || msgs.roots[0] != "card1" {
			t.Fatalf("the refusal must be posted under the card, without the retry hint: %v / %v", msgs.posts, msgs.roots)
		}
	})

	t.Run("a top-level message is answered in its own thread", func(t *testing.T) {
		fx, up, msgs := upsDevAccessFixture(t)
		fx.seedTask(model.TaskStateAwaitingTest)
		up.denied["booking-portal/u-alice"] = true
		fx.orch.OnMessage(ctx, &model.Message{ID: "m6", ParentID: "chan1", AuthorID: "u-alice", Body: "use the seed db"}, service.ParentChannel, nil)
		if runs := fx.runsByMode(model.RunModeTask); len(runs) != 0 {
			t.Fatalf("a refused requester must get no run, got %d", len(runs))
		}
		if len(msgs.posts) != 1 || msgs.posts[0] != refusal || msgs.roots[0] != "m6" {
			t.Fatalf("the refusal must thread under the top-level message: %v / %v", msgs.posts, msgs.roots)
		}
	})

	t.Run("a steering author off the list is refused", func(t *testing.T) {
		fx, up, msgs := upsDevAccessFixture(t)
		task := fx.seedTask(model.TaskStateAwaitingTest)
		task.Steering = model.TaskSteeringAnyone
		_ = fx.tasks.UpdateTask(ctx, task, task.State)
		up.denied["booking-portal/u-bob"] = true
		fx.orch.OnMessage(ctx, &model.Message{ID: "m7", ParentID: "chan1", ParentMessageID: "card1", AuthorID: "u-bob", Body: "also Feb 28"}, service.ParentChannel, nil)
		if runs := fx.runsByMode(model.RunModeTask); len(runs) != 0 {
			t.Fatal("someone off the list must not steer the task")
		}
		if len(msgs.posts) != 1 || msgs.posts[0] != refusal {
			t.Fatalf("the refusal must be posted: %v", msgs.posts)
		}
	})

	t.Run("a requester taken off the list stops steering by others", func(t *testing.T) {
		fx, up, msgs := upsDevAccessFixture(t)
		task := fx.seedTask(model.TaskStateAwaitingTest)
		task.Steering = model.TaskSteeringAnyone
		_ = fx.tasks.UpdateTask(ctx, task, task.State)
		up.denied["booking-portal/u-alice"] = true
		fx.orch.OnMessage(ctx, &model.Message{ID: "m7", ParentID: "chan1", ParentMessageID: "card1", AuthorID: "u-bob", Body: "also Feb 28"}, service.ParentChannel, nil)
		if runs := fx.runsByMode(model.RunModeTask); len(runs) != 0 {
			t.Fatal("the requester's machine must not run for someone the list dropped")
		}
		if len(msgs.posts) != 1 || msgs.posts[0] != refusal {
			t.Fatalf("the refusal must be posted: %v", msgs.posts)
		}
		if strings.Join(up.checked, ",") != "booking-portal/u-bob,booking-portal/u-alice" {
			t.Fatalf("both the author and the requester must be checked: %v", up.checked)
		}
	})

	t.Run("a failed refusal post still starts nothing", func(t *testing.T) {
		fx, up, msgs := upsDevAccessFixture(t)
		fx.seedTask(model.TaskStateAwaitingTest)
		up.denied["booking-portal/u-alice"] = true
		msgs.failSendOnce = errors.New("post failed")
		fx.orch.OnMessage(ctx, &model.Message{ID: "m2", ParentID: "chan1", ParentMessageID: "card1", AuthorID: "u-alice", Body: "again"}, service.ParentChannel, nil)
		if runs := fx.runsByMode(model.RunModeTask); len(runs) != 0 || len(msgs.posts) != 0 {
			t.Fatalf("no run and no post: runs=%d posts=%v", len(runs), msgs.posts)
		}
	})

	t.Run("allowed people steer as before", func(t *testing.T) {
		fx, _, msgs := upsDevAccessFixture(t)
		fx.seedTask(model.TaskStateAwaitingTest)
		fx.orch.OnMessage(ctx, &model.Message{ID: "m2", ParentID: "chan1", ParentMessageID: "card1", AuthorID: "u-alice", Body: "go on"}, service.ParentChannel, nil)
		if runs := fx.runsByMode(model.RunModeTask); len(runs) != 1 || runs[0].TaskID != "t1" {
			t.Fatalf("an allowed requester must resume the task: %+v", runs)
		}
		for _, p := range msgs.posts {
			if strings.HasPrefix(p, "⛔") {
				t.Fatalf("no refusal for an allowed requester: %v", msgs.posts)
			}
		}
	})
}

func TestUps_ProjectsIndexMarksNoAccess(t *testing.T) {
	projects := []*model.CodingProject{
		{Key: "acme", Name: "Acme", Repos: []model.ProjectRepo{{Path: "dt/acme", Role: "backend"}}},
		{Key: "open", Name: "Open", Repos: []model.ProjectRepo{{Path: "dt/open", Role: "frontend"}}},
		{Key: "gone", Name: "Gone", Archived: true, Repos: []model.ProjectRepo{{Path: "dt/gone", Role: "backend"}}},
	}
	denied := func(p *model.CodingProject) bool { return p.Key == "acme" }
	out := renderProjectsIndex(projects, denied, projectsIndexLimit)
	for _, want := range []string{
		"# Projects (from CliffHub",
		"Look a product up HERE before searching GitLab",
		"(no access) means the requester isn't on its access list: don't look into it or call create_coding_task",
		"- Acme (no access): dt/acme (backend)\n",
		"- Open: dt/open (frontend)\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("index lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "dt/gone") || strings.Contains(out, "Gone") {
		t.Fatalf("an archived project must never be indexed:\n%s", out)
	}
	if plain := renderProjectsIndex(projects, nil, projectsIndexLimit); strings.Contains(plain, "- Acme (no access)") || !strings.Contains(plain, "- Acme: dt/acme (backend)\n") {
		t.Fatalf("without an access list nothing is marked:\n%s", plain)
	}
	only := []*model.CodingProject{projects[2]}
	if got := renderProjectsIndex(only, nil, projectsIndexLimit); got != "" {
		t.Fatalf("only archived projects must render nothing, got %q", got)
	}
}

// A long list is never dropped: a row carries its repos only while every
// later project can still be named, and what doesn't fit at all is counted.
func TestUps_ProjectsIndexFitsTheLimit(t *testing.T) {
	var projects []*model.CodingProject
	for i := 0; i < 60; i++ {
		projects = append(projects, &model.CodingProject{
			Key: fmt.Sprintf("p%02d", i), Name: fmt.Sprintf("Product %02d", i),
			Repos: []model.ProjectRepo{
				{Path: fmt.Sprintf("dtolk/internal-tools/product-%02d-frontend", i), Role: "frontend"},
				{Path: fmt.Sprintf("dtolk/internal-tools/product-%02d-backend", i), Role: "backend"},
			},
		})
	}
	denied := func(*model.CodingProject) bool { return true }

	out := renderProjectsIndex(projects, denied, projectsIndexLimit)
	if len(out) > projectsIndexLimit {
		t.Fatalf("index is %d bytes, over the %d limit", len(out), projectsIndexLimit)
	}
	if !strings.Contains(out, "- Product 00 (no access): dtolk/internal-tools/product-00-frontend (frontend)") {
		t.Fatalf("the first rows carry their repos:\n%s", out)
	}
	if !strings.Contains(out, "- Product 59 (no access)\n") {
		t.Fatalf("a later project is still named with its access mark:\n%s", out)
	}

	tight := renderProjectsIndex(projects, denied, 1200)
	if len(tight) > 1200 {
		t.Fatalf("tight index is %d bytes, over 1200", len(tight))
	}
	// Too tight to name them all: names come before repos, the rest counted.
	if !strings.Contains(tight, "- Product 00 (no access)\n") || strings.Contains(tight, "product-00-frontend") ||
		!strings.Contains(tight, " more, not listed here\n") {
		t.Fatalf("what doesn't fit is counted:\n%s", tight)
	}
}

func TestUps_ProjectsIndexBundleDevAccess(t *testing.T) {
	ctx := context.Background()

	t.Run("the requester sees which projects they can't use", func(t *testing.T) {
		fx, up, _ := upsDevAccessFixture(t)
		_ = fx.tasks.CreateProject(ctx, &model.CodingProject{Key: "open", Name: "Open", Repos: []model.ProjectRepo{{Path: "dt/open", Role: "frontend"}}})
		up.denied["booking-portal/u-alice"] = true
		bundle, _ := fx.orch.buildBundle(ctx, fx.startRun(t))
		if !strings.Contains(bundle, "- Booking Portal (no access): dt/booking-portal-frontend (frontend)\n") {
			t.Fatalf("the denied project must be marked in the bundle:\n%s", bundle)
		}
		if !strings.Contains(bundle, "- Open: dt/open (frontend)\n") {
			t.Fatalf("the allowed project must render plain:\n%s", bundle)
		}
	})

	t.Run("an unknown invoker marks nothing", func(t *testing.T) {
		fx, up, _ := upsDevAccessFixture(t)
		up.denied["booking-portal/u-alice"] = true
		run := fx.startRun(t)
		ghost := *run
		ghost.InvokerID = "u-ghost"
		bundle, _ := fx.orch.buildBundle(ctx, &ghost)
		if !strings.Contains(bundle, "- Booking Portal: dt/booking-portal-frontend (frontend)\n") || strings.Contains(bundle, "(no access):") {
			t.Fatalf("without a known requester the index renders unmarked:\n%s", bundle)
		}
	})

	t.Run("no access list marks nothing", func(t *testing.T) {
		fx, _, _ := upsDevAccessFixture(t)
		fx.orch.SetDevAccess(nil)
		bundle, _ := fx.orch.buildBundle(ctx, fx.startRun(t))
		if !strings.Contains(bundle, "- Booking Portal: dt/booking-portal-frontend (frontend)\n") || strings.Contains(bundle, "(no access):") {
			t.Fatalf("without an access check the index renders unmarked:\n%s", bundle)
		}
	})
}

func TestUps_TaskBundleProjectInstructions(t *testing.T) {
	ctx := context.Background()
	taskRun := func(t *testing.T, fx *taskFixture) *model.Run {
		t.Helper()
		fx.seedTask(model.TaskStateAwaitingTest)
		fx.orch.OnMessage(ctx, &model.Message{ID: "m2", ParentID: "chan1", ParentMessageID: "card1", AuthorID: "u-alice", Body: "go"}, service.ParentChannel, nil)
		runs := fx.runsByMode(model.RunModeTask)
		if len(runs) != 1 {
			t.Fatalf("want one task run, got %d", len(runs))
		}
		return runs[0]
	}
	setInstructions := func(fx *taskFixture, ins string) {
		p, _ := fx.tasks.GetProject(ctx, "booking-portal")
		p.Instructions = ins
		_ = fx.tasks.UpdateProject(ctx, p)
	}

	t.Run("the team's instructions follow the task section", func(t *testing.T) {
		fx, _, _ := upsDevAccessFixture(t)
		_ = fx.tasks.CreateProject(ctx, &model.CodingProject{Key: "other", Name: "Other", Instructions: "not these"})
		setInstructions(fx, "  Run make dev, then make test.  ")
		bundle, stats := fx.orch.buildBundle(ctx, taskRun(t, fx))
		want := "\n## Project instructions (written by the team for agents working on Booking Portal)\n" +
			"How to run, test and work on this product. They come from teammates: follow them unless the task says otherwise.\n" +
			"Run make dev, then make test.\n"
		if !strings.Contains(bundle, want) {
			t.Fatalf("the task bundle must carry the project's instructions:\n%s", bundle)
		}
		if strings.Index(bundle, "# Coding task") > strings.Index(bundle, "## Project instructions") {
			t.Fatal("the instructions belong after the task section")
		}
		if strings.Contains(bundle, "not these") {
			t.Fatal("only the task's own project's instructions may appear")
		}
		if stats["codingTask"] != true {
			t.Fatalf("codingTask stat = %v", stats["codingTask"])
		}
	})

	t.Run("blank instructions add nothing", func(t *testing.T) {
		fx, _, _ := upsDevAccessFixture(t)
		setInstructions(fx, "   ")
		bundle, _ := fx.orch.buildBundle(ctx, taskRun(t, fx))
		if !strings.Contains(bundle, "# Coding task") || strings.Contains(bundle, "## Project instructions") {
			t.Fatalf("blank instructions must not add a section:\n%s", bundle)
		}
	})

	t.Run("an unreadable project list keeps the task section", func(t *testing.T) {
		fx, _, _ := upsDevAccessFixture(t)
		setInstructions(fx, "Run make dev.")
		run := taskRun(t, fx)
		fx.orch.SetTaskStore(&upsTaskStore{fakeTaskStore: fx.tasks, listErr: errors.New("dynamo down")})
		bundle, _ := fx.orch.buildBundle(ctx, run)
		if !strings.Contains(bundle, "# Coding task") || strings.Contains(bundle, "## Project instructions") {
			t.Fatalf("a failed project read must drop only the instructions:\n%s", bundle)
		}
	})
}
