package agents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
	"github.com/DigitalTolk/ex/internal/store"
)

// Coding-task hooks on the orchestrator (plan-coding-agent.md). Everything
// here is inert until SetTaskStore wires persistence.

// StartTaskRun starts a run bound to a task: the task's agent, executed for
// the REQUESTER (their machine, their quota) even when a steering message
// came from someone else, threaded under the task card, with an explicit
// prompt. Used for the kickoff after create_coding_task and the sign-off run.
func (o *Orchestrator) StartTaskRun(ctx context.Context, task *model.CodingTask, requester *model.User, msg *model.Message, prompt string) error {
	if err := o.devAccess(ctx, task, requester); err != nil {
		return err
	}
	agent, err := o.users.GetUser(ctx, task.AgentID)
	if err != nil {
		return fmt.Errorf("orchestrator: task agent: %w", err)
	}
	if !agent.IsAgent() {
		return errors.New("orchestrator: task agent is not an agent")
	}
	return o.invoke(ctx, invocation{agent: agent, invoker: requester, msg: msg, parentType: service.ParentChannel,
		mode: model.RunModeTask, bind: &taskBind{task: task, prompt: prompt}})
}

// dispatchTask resumes a task's agent for an UN-MENTIONED message: a reply
// inside a task thread, or a top-level message in a project channel from
// someone entitled to steer exactly one active task there. Steering is not
// bound to the thread — but the run always is (it threads under the card).
//
// Authority vs steering: a non-requester's message (steering=anyone) still
// runs on the REQUESTER's machine and quota — the invoker is the requester.
func (o *Orchestrator) dispatchTask(ctx context.Context, msg *model.Message, parentType string, author *model.User, invoked map[string]bool) {
	if o.tasks == nil || parentType != service.ParentChannel || author == nil {
		return
	}
	var task *model.CodingTask
	routed := false
	if msg.ParentMessageID != "" {
		t, err := o.tasks.GetTaskByThread(ctx, msg.ParentMessageID)
		if err != nil {
			// "No task on this thread" is the ordinary case and silent. A real
			// store error is NOT: it silently drops steering, so say so.
			if !errors.Is(err, store.ErrNotFound) {
				slog.WarnContext(ctx, "task routing: thread lookup failed", "threadRootID", msg.ParentMessageID, "error", err)
			}
			return
		}
		task = t
	} else {
		tasks, err := o.tasks.ListActiveTasksByChannel(ctx, msg.ParentID)
		if err != nil || len(tasks) == 0 {
			return
		}
		var candidates []*model.CodingTask
		for _, t := range tasks {
			if t.SteerEntitled(author.ID) { // the listing holds live tasks only
				candidates = append(candidates, t)
			}
		}
		if len(candidates) != 1 {
			if len(candidates) > 1 {
				slog.DebugContext(ctx, "task routing: ambiguous top-level message", "channelID", msg.ParentID, "candidates", len(candidates))
			}
			return
		}
		task, routed = candidates[0], true
	}
	if task.State.Terminal() || !task.SteerEntitled(author.ID) || invoked[task.AgentID] {
		return
	}
	agent := o.agentUser(ctx, task.AgentID)
	if agent == nil {
		return
	}
	invoker := author
	if author.ID != task.RequesterID {
		requester, err := o.users.GetUser(ctx, task.RequesterID)
		if err != nil {
			return
		}
		invoker = requester
	}
	invoked[agent.ID] = true
	// Both the person asking and the requester (whose machine runs it) must
	// still be allowed: taking someone off the list stops their next run.
	for _, u := range []*model.User{author, invoker} {
		if err := o.devAccess(ctx, task, u); err != nil {
			o.postDevAccessRefusal(ctx, agent, invoker, msg, parentType, err)
			return
		}
	}
	bind := &taskBind{task: task}
	if routed {
		bind.prompt = fmt.Sprintf("[steering from ~%s, posted top-level by %s] %s", task.ProjectKey, author.DisplayName, service.PlainMentions(msg.Body))
	} else if author.ID != task.RequesterID {
		bind.prompt = fmt.Sprintf("[steering by %s, a channel member — the requester allowed anyone to steer] %s", author.DisplayName, service.PlainMentions(msg.Body))
	}
	err := o.invoke(ctx, invocation{agent: agent, invoker: invoker, msg: msg, parentType: parentType,
		mode: model.RunModeTask, bind: bind})
	if errors.Is(err, ErrAgentBusy) {
		// Steering that lands mid-run must not be lost: park it as the
		// thread's deferred turn (first wins) and start it when the current
		// run ends — the same mechanism chain mentions use.
		o.deferTurn(ctx, turnKey(msg.ParentID, task.ThreadRootID, agent.ID, msg.AuthorID), &deferredTurn{
			agentID: agent.ID, invokerID: invoker.ID, msg: msg, parentType: parentType, bind: bind,
		})
		return
	}
	if err != nil {
		o.postInvokeFailure(ctx, agent, invoker, msg, parentType, err)
	}
}

// devAccessChecker says whether someone may have dev agents work on a
// project (CliffHubProjects). Optional: nil = no restriction.
type devAccessChecker interface {
	CheckDevAccess(p *model.CodingProject, u *model.User) error
}

// SetDevAccess wires the dev-agent access list check.
func (o *Orchestrator) SetDevAccess(c devAccessChecker) { o.devAccessCheck = c }

// devAccess refuses a task run for someone not allowed to use dev agents on
// the task's project.
func (o *Orchestrator) devAccess(ctx context.Context, task *model.CodingTask, u *model.User) error {
	if o.devAccessCheck == nil || o.tasks == nil {
		return nil
	}
	projects, err := o.tasks.ListProjects(ctx)
	if err != nil {
		return fmt.Errorf("orchestrator: project lookup: %w", err)
	}
	for _, p := range projects {
		if p.Key == task.ProjectKey {
			return o.devAccessCheck.CheckDevAccess(p, u)
		}
	}
	return nil
}

// postDevAccessRefusal tells the thread why the dev agent will not work.
func (o *Orchestrator) postDevAccessRefusal(ctx context.Context, agent, invoker *model.User, msg *model.Message, parentType string, cause error) {
	threadRoot := msg.ParentMessageID
	if threadRoot == "" {
		threadRoot = msg.ID
	}
	body := "⛔ " + strings.TrimPrefix(cause.Error(), ErrNoDevAccess.Error()+": ")
	if _, err := o.messages.SendAsAgentRun(ctx, agent.ID, invoker.ID, msg.ParentID, parentType, body, threadRoot, ""); err != nil {
		slog.WarnContext(ctx, "dev access refusal post failed", "agentID", agent.ID, "error", err)
	}
}

// taskForClaim resolves a run's task for the claim path and enforces
// machine affinity: a task pinned to another of the owner's runners that is
// still LIVE belongs to that machine (skip). A dead pinned runner releases
// the pin — the claiming machine inherits the task and re-clones.
func (o *Orchestrator) taskForClaim(ctx context.Context, run *model.Run, ownerID, runnerID string) (*model.CodingTask, error) {
	if run.TaskID == "" || o.tasks == nil {
		return nil, nil
	}
	task, err := o.tasks.GetTask(ctx, run.TaskID)
	if err != nil {
		slog.WarnContext(ctx, "claim: task lookup failed", "runID", run.ID, "taskID", run.TaskID, "error", err)
		return nil, nil // the run still executes; it just has no spec
	}
	if task.RunnerID != "" && task.RunnerID != runnerID && o.pinnedRunnerLive(ctx, task, ownerID) {
		return nil, errors.New("task pinned to another live runner")
	}
	return task, nil
}

// pinnedRunnerLive reports whether the machine holding the task's workspace pin
// is still alive.
//
// Runner registrations are keyed by OWNER, so liveness has to be checked
// against the pin's own owner (RunnerOwnerID, falling back to the requester for
// rows written before that field): checking only the claimer's runners made
// every cross-owner claim read the pin as dead and steal the workspace out from
// under the machine that holds the checkout. A lookup failure counts as LIVE —
// an outage must not be grounds for stealing a workspace.
func (o *Orchestrator) pinnedRunnerLive(ctx context.Context, task *model.CodingTask, claimerOwnerID string) bool {
	owner := task.RunnerOwnerID
	if owner == "" {
		owner = task.RequesterID
	}
	for _, id := range []string{owner, claimerOwnerID} {
		if id == "" {
			continue
		}
		runners, err := o.agentSvc.LiveRunners(ctx, id)
		if err != nil {
			return true
		}
		for _, r := range runners {
			if r.RunnerID == task.RunnerID {
				return true
			}
		}
		if claimerOwnerID == owner {
			break // same owner — one lookup answers it
		}
	}
	return false
}

// pinTaskRun records the claim on the task: workspace machine affinity (first
// claim wins; a released pin re-pins), the run id, and the last-run time.
func (o *Orchestrator) pinTaskRun(ctx context.Context, task *model.CodingTask, run *model.Run, runnerID string) {
	changed := false
	if task.RunnerID != runnerID || task.RunnerOwnerID != run.OwnerID {
		task.RunnerID = runnerID
		task.RunnerOwnerID = run.OwnerID
		changed = true
	}
	seen := false
	for _, id := range task.RunIDs {
		if id == run.ID {
			seen = true
			break
		}
	}
	if !seen {
		task.RunIDs = append(task.RunIDs, run.ID)
		if len(task.RunIDs) > 50 {
			task.RunIDs = task.RunIDs[len(task.RunIDs)-50:]
		}
		changed = true
	}
	if !changed {
		return
	}
	now := o.now()
	task.LastRunAt = &now
	task.UpdatedAt = now
	if err := o.tasks.UpdateTask(ctx, task, task.State); err != nil {
		slog.WarnContext(ctx, "claim: task pin failed", "taskID", task.ID, "error", err)
	}
}

// taskSpecOf snapshots the task for the runner, with the team's GitLab
// (gitHost) its repos live on.
func taskSpecOf(t *model.CodingTask, gitHost string) *model.TaskSpec {
	spec := &model.TaskSpec{
		ID:           t.ID,
		ProjectKey:   t.ProjectKey,
		ProjectName:  t.ProjectName,
		Title:        t.Title,
		Goal:         t.Goal,
		Kind:         t.Kind,
		State:        string(t.State),
		ChannelID:    t.ChannelID,
		ThreadRootID: t.ThreadRootID,
		SignedOff:    t.SignedOffAt != nil,
		RunnerID:     t.RunnerID,
		GitHost:      gitHost,
	}
	if t.TestPlan != nil {
		spec.TestURL = t.TestPlan.URL
	}
	for _, r := range t.Repos {
		spec.Repos = append(spec.Repos, model.TaskSpecRepo{Path: r.Path, Role: r.Role, Branch: r.Branch, BaseBranch: r.BaseBranch, MRURL: r.MRURL})
	}
	return spec
}

// renderTaskSection is the bundle's "# Coding task" layer — the deterministic
// spec and the rules of engagement the model must not improvise around.
func renderTaskSection(t *model.CodingTask) string {
	var b strings.Builder
	b.WriteString("\n# Coding task\n")
	fmt.Fprintf(&b, "- Task: %s — %s (id %s)\n", model.TaskKindFlair(t.Kind), t.Title, t.ID)
	fmt.Fprintf(&b, "- Project: %s\n", t.ProjectName)
	for _, r := range t.Repos {
		fmt.Fprintf(&b, "- Repo (%s): %s — branch %s (base: %s)%s\n", r.Role, r.Path, r.Branch,
			firstNonEmpty(r.BaseBranch, "the repo's default branch"), mrSuffix(r))
	}
	fmt.Fprintf(&b, "- State: %s\n", t.State)
	if t.TestPlan != nil && t.TestPlan.URL != "" {
		fmt.Fprintf(&b, "- Test plan published for: %s\n", t.TestPlan.URL)
	}
	if t.SignedOffAt != nil {
		b.WriteString("- The requester has SIGNED OFF: request_mr will be approved.\n")
	} else {
		b.WriteString("- Not signed off yet: never push or open an MR — request_mr asks the requester.\n")
	}
	if t.Ticket != nil {
		fmt.Fprintf(&b, "- Ticket: %s %s %s\n", t.Ticket.Connector, t.Ticket.ID, t.Ticket.URL)
	}
	b.WriteString("Rules:\n" +
		"- Scope: work only inside the checkouts listed above. The product's UI lives in the frontend repo — extend " +
		"IT, never build a new UI/app from scratch. If the change needs a repo the task doesn't list, say so in the " +
		"thread and ask (task_state + ask_user) instead of improvising.\n" +
		"- Commits: commit as you go with clear messages (trailer `Co-authored-by: dev (Ex coding agent) " +
		"<dev@ex.local>`). Anything unrelated to the ticket (a bug you tripped over, demo data, tooling) goes in its " +
		"OWN commit and gets named in the MR note.\n" +
		"- Chat: SHORT milestone updates with post_message — root cause, plan, result; a few bullets, under ~120 " +
		"words. The thread is a status feed the requester skims on their phone, not a design doc — depth belongs in " +
		"commits and code. Never end a turn silently after an unexpected tool ERROR: retry once, then post what " +
		"failed and where you stopped.\n" +
		"- Testing: run the project's own suites before claiming anything works, AND verify through the product's " +
		"real surface — real HTTP requests / the UI, signed in as the account the requester will use. Internal-layer " +
		"checks (service calls, unauthenticated paths) miss what real users hit: serializers, middleware, permissions.\n" +
		"- Test plan (publish_test_plan): before publishing, WALK the plan yourself against the running product. " +
		"Every account you name must be one you verified logs in (exact email + password). The view/month/filter the " +
		"plan opens on must already show the relevant data — seed visible demo data first if it doesn't. Steps are " +
		"from the requester's perspective (open, click, see), plus counter-checks (what must NOT happen, who must " +
		"NOT see it, what must still work) — never just an API endpoint. Then END your turn; replies here resume you.\n" +
		"- MR (request_mr, only after sign-off): pass repo_notes — per repo, 3-8 reviewer-facing bullets: what " +
		"changed and why, notable decisions, anything a reviewer might want split out. NEVER put local setup, " +
		"localhost URLs, seeded accounts, passwords, debug notes or test-plan steps in an MR — Ex appends the task " +
		"link and signature itself.\n" +
		"- Ticket: after mr_created, if the task has a ticket and its connector is attached, post ONE comment on it " +
		"and move its status if the API allows; say in the thread if you can't. Write for the ticket's readers — " +
		"the reporter, PM, QA, whoever deploys — not for code reviewers, and as long as the content needs (no " +
		"padding, no word games). Structure it in labelled blocks, each its own paragraph or list, never one " +
		"run-on paragraph: **Status** — Fixed / In review + one MR link per repo · **What changed** — what users " +
		"now see or can do, bullets · **Caveats** — REQUIRED whenever any exist: behavior that differs by role or " +
		"permission, anything intentionally left out or deferred, config/setting/migration/flag steps someone must " +
		"do, known limitations, assumptions you made · **How to verify** — the steps QA takes · sign-off line " +
		"`— posted by Ex (dev) for <requester>`. Root cause belongs here only when it changes what readers should " +
		"do or expect; code-level detail stays in the MR. Match the ticket system's markup: if its descriptions " +
		"come back as HTML, send HTML (<p>, <strong>, <ul><li>, <a>); otherwise plain text with a blank line " +
		"between blocks.\n" +
		"Replies in this thread are steering: acknowledge and act on them.\n")
	return b.String()
}

func mrSuffix(r model.TaskRepo) string {
	if r.MRURL != "" {
		return " — MR " + r.MRURL
	}
	return ""
}

// projectsIndexLimit bounds the projects list in a bundle.
const projectsIndexLimit = 4000

// renderProjectsIndex is the bundle's ambient list of KNOWN projects, as
// CliffHub holds them (products, their repos, who may work on them), so a
// run finds a product here before it goes looking in GitLab, hands it to
// create_coding_task with the right repos, and refuses one the requester may
// not have worked on. It never goes over limit and never drops the list:
// past the room for full rows, the rest are named without their repos, and
// what doesn't fit at all is counted.
func renderProjectsIndex(projects []*model.CodingProject, denied func(*model.CodingProject) bool, limit int) string {
	var live []*model.CodingProject
	for _, p := range projects {
		if !p.Archived {
			live = append(live, p)
		}
	}
	if len(live) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n# Projects (from CliffHub: each product, its repos, who may work on it)\n" +
		"Look a product up HERE before searching GitLab or reading code: its repos are listed. Use the product " +
		"name as create_coding_task's project. (no access) means the requester isn't on its access list: don't " +
		"look into it or call create_coding_task, tell them whoever manages the project can add them. A product " +
		"not listed: ask the requester for its repos, never guess one.\n")
	tag := func(p *model.CodingProject) string {
		if denied != nil && denied(p) {
			return " (no access)"
		}
		return ""
	}
	full := make([]string, len(live))
	short := make([]string, len(live))
	for i, p := range live {
		var repos []string
		for _, r := range p.Repos {
			repos = append(repos, r.Path+" ("+r.Role+")")
		}
		full[i] = fmt.Sprintf("- %s%s: %s\n", p.Name, tag(p), strings.Join(repos, ", "))
		short[i] = fmt.Sprintf("- %s%s\n", p.Name, tag(p))
	}
	// rest[i] is what naming projects i.. takes: a row gets its repos only
	// while every later project can still be named after it.
	rest := make([]int, len(live)+1)
	for i := len(live) - 1; i >= 0; i-- {
		rest[i] = rest[i+1] + len(short[i])
	}
	// What a "…and N more" line can cost, kept free so it always fits.
	const moreRoom = 64
	for i := range live {
		switch {
		case b.Len()+len(full[i])+rest[i+1]+moreRoom <= limit:
			b.WriteString(full[i])
		case b.Len()+len(short[i])+moreRoom <= limit:
			b.WriteString(short[i])
		default:
			fmt.Fprintf(&b, "- …and %d more, not listed here\n", len(live)-i)
			return b.String()
		}
	}
	return b.String()
}

// devAccessDenied reports, per project, whether this run's requester may not
// have dev agents work on it (nil when there is no access list to check).
func (b *bundleBuilder) devAccessDenied() func(*model.CodingProject) bool {
	if b.o.devAccessCheck == nil {
		return nil
	}
	invoker, err := b.o.users.GetUser(b.ctx, b.run.InvokerID)
	if err != nil {
		return nil
	}
	return func(p *model.CodingProject) bool {
		return b.o.devAccessCheck.CheckDevAccess(p, invoker) != nil
	}
}
