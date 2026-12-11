package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/DigitalTolk/ex/internal/apperr"
	"github.com/DigitalTolk/ex/internal/cron"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
	"github.com/DigitalTolk/ex/internal/store"
)

// Default agent template slugs (plan-v2 §4, revised). gg and qib are SHARED
// workspace agents — plain users owned by no one. What is per-user is
// attribution (whose invocation a run serves, whose machine executes) and
// preferences (each user's prompt/harness/model for when THEY invoke).
// Nothing anywhere may branch on these slugs — they select config, never
// code paths.
const (
	AgentSlugGG  = "gg"
	AgentSlugQib = "qib"
	// AgentSlugDesign is the mockup agent (plan-projects-design.md), shown as
	// "Apelles"; the slug stays "design" so templates and prefs keep their keys.
	AgentSlugDesign = "design"
)

// defaultAgentModel pins the seeded templates to the current Opus.
const defaultAgentModel = "claude-opus-5"

// AgentDirectoryStore is the store surface AgentService needs.
type AgentDirectoryStore interface {
	PutTemplate(ctx context.Context, tpl *model.AgentTemplate) error
	CreateTemplateIfAbsent(ctx context.Context, tpl *model.AgentTemplate) error
	GetTemplate(ctx context.Context, slug string) (*model.AgentTemplate, error)
	ListTemplates(ctx context.Context) ([]*model.AgentTemplate, error)
	CreateAgentUser(ctx context.Context, user *model.User) error
	PutAgentPrefs(ctx context.Context, prefs *model.UserAgentPrefs) error
	GetAgentPrefs(ctx context.Context, userID, slug string) (*model.UserAgentPrefs, error)
	DeleteAgentPrefs(ctx context.Context, userID, slug string) error
	PutRunner(ctx context.Context, reg *model.RunnerRegistration) error
	ListRunners(ctx context.Context, ownerID string) ([]*model.RunnerRegistration, error)
	PutSkill(ctx context.Context, sk *model.Skill) error
	GetSkill(ctx context.Context, id string) (*model.Skill, error)
	ListSkills(ctx context.Context) ([]*model.Skill, error)
	ListSkillIndex(ctx context.Context) ([]*model.Skill, error)
	DeleteSkill(ctx context.Context, id string) error
	PutAgentMemory(ctx context.Context, m *model.AgentMemory) error
	GetAgentMemory(ctx context.Context, invokerID, agentID string) (*model.AgentMemory, error)
	PutAgentSubscription(ctx context.Context, sub *model.AgentSubscription) error
	ListSubscriptionsByParent(ctx context.Context, parentID string) ([]*model.AgentSubscription, error)
	ListAllSubscriptions(ctx context.Context) ([]*model.AgentSubscription, error)
	ListSubscriptionsByCreator(ctx context.Context, creatorID, agentID string) ([]*model.AgentSubscription, error)
	DeleteAgentSubscription(ctx context.Context, parentID, id string) error
	PutTaskClaim(ctx context.Context, c *model.TaskClaim) error
	ListTaskClaims(ctx context.Context, parentID, threadRootID string) ([]*model.TaskClaim, error)
	PutAgentFollow(ctx context.Context, f *model.AgentThreadFollow) error
	ListAgentFollows(ctx context.Context, parentID, threadRootID string) ([]*model.AgentThreadFollow, error)
}

// agentUserGetter is the slice of UserStore the agent service needs to
// resolve profiles.
type agentUserGetter interface {
	GetUser(ctx context.Context, id string) (*model.User, error)
	UpdateUser(ctx context.Context, user *model.User) error
}

// agentUserLister enumerates the workspace roster. Per-user agent prefs are
// partitioned BY USER (PK=user#…, SK=agentprefs#<slug>), so "everyone who
// customized this agent" has no index that can answer it — it is a walk of
// the roster. Behind its own interface, and only ever driven by
// admin-initiated, on-demand calls; never a hot path.
type agentUserLister interface {
	ListUsers(ctx context.Context, limit int, cursor string) ([]*model.User, string, error)
}

// agentDMResolver opens (or creates) the 1:1 DM between a user and an agent —
// the default home for a scheduled order, so asking people to nominate a
// channel for "DM me the numbers each morning" isn't necessary.
type agentDMResolver interface {
	GetOrCreateDM(ctx context.Context, userA, userB string) (*model.Conversation, error)
}

// AgentService owns agent templates, the shared agent users, and per-user
// preference resolution. Runs are the Orchestrator's business.
type AgentService struct {
	agents   AgentDirectoryStore
	users    agentUserGetter
	indexer  service.UserIndexer
	userList agentUserLister
	// dms resolves the creator↔agent DM for parent-less subscriptions.
	// Optional: nil makes a missing parent a validation error instead.
	dms agentDMResolver
	// models is the admin's list of models each engine may run on. Optional:
	// nil accepts any model (tests, and builds without the settings service).
	models agentModelCatalog
}

// agentModelCatalog answers whether a model is on the admin's list for an
// engine (service.SettingsService).
type agentModelCatalog interface {
	OffersAgentModel(ctx context.Context, harness, id string) bool
}

// SetModelCatalog wires the admin's model list, which every model an admin or
// a member saves for an agent must come from.
func (s *AgentService) SetModelCatalog(c agentModelCatalog) { s.models = c }

// checkModel refuses a model the admin does not offer for harness. Only a
// model being set is checked: a model saved before the list existed keeps
// running until someone changes it.
func (s *AgentService) checkModel(ctx context.Context, harness, mdl string) error {
	if s.models == nil || mdl == "" || s.models.OffersAgentModel(ctx, harness, mdl) {
		return nil
	}
	return fmt.Errorf("agent: %q is not one of the models offered for %s: %w", mdl, harness, service.ErrValidation)
}

// SetDMResolver wires DM resolution so a subscription can be created without
// naming a channel (scheduled orders default to the creator's DM).
func (s *AgentService) SetDMResolver(r agentDMResolver) { s.dms = r }

// NewAgentService constructs an AgentService.
func NewAgentService(agents AgentDirectoryStore, users agentUserGetter) *AgentService {
	return &AgentService{agents: agents, users: users}
}

// SetUserLister wires the roster walk the override count and reset need.
func (s *AgentService) SetUserLister(l agentUserLister) { s.userList = l }

// SetIndexer wires the search indexer. Optional: deployments without a search
// client resolve user search by linear scan instead, and need no index.
func (s *AgentService) SetIndexer(i service.UserIndexer) { s.indexer = i }

// indexAgentUser puts the shared agent user into user search, which is what
// makes it findable in the DM composer.
//
// Called on every boot rather than only on first create: an agent seeded
// before this existed is already in the store, so CreateAgentUser returns
// ErrAlreadyExists and the row would otherwise stay unindexed — invisible to
// search, and so impossible to DM — forever. Re-indexing an unchanged row is
// cheap and idempotent.
//
// It indexes the STORED record, not the one just constructed: an admin may
// have renamed the agent, and the constructed struct still carries the
// template's display name.
func (s *AgentService) indexAgentUser(ctx context.Context, id string) {
	if s.indexer == nil {
		return
	}
	stored, err := s.users.GetUser(ctx, id)
	if err != nil || stored == nil {
		return
	}
	service.IndexUser(ctx, s.indexer, stored)
}

// AgentUserID derives the shared agent user's deterministic ID from its
// slug, so every boot converges on the same row.
func AgentUserID(slug string) string {
	return store.DeriveID("agent#" + slug)
}

// SeedDefaults writes the gg/qib templates AND their shared agent users when
// absent. Boot-time idempotent: existing rows (possibly admin-edited) are
// never overwritten.
func (s *AgentService) SeedDefaults(ctx context.Context) error {
	now := time.Now()
	seeds := []*model.AgentTemplate{
		{
			Slug:        AgentSlugGG,
			DisplayName: "gg",
			Harness:     model.HarnessClaude,
			Model:       defaultAgentModel,
			Persona: "You are gg, a general-purpose assistant embedded in this team's chat. " +
				"You answer questions, summarize threads, and draft text on request. " +
				"Be direct and concise; prefer posting one useful reply over many partial ones.",
			Limits:            model.DefaultAgentLimits(),
			MaxConcurrentRuns: 1,
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			Slug:        AgentSlugQib,
			DisplayName: "qib",
			Harness:     model.HarnessClaude,
			Model:       defaultAgentModel,
			Persona: "You are qib, a careful reviewer embedded in this team's chat. " +
				"You critique drafts, check claims against the thread, and point out gaps or risks. " +
				"Answer as a short, prioritized list; disagree plainly when warranted.",
			Limits:            model.DefaultAgentLimits(),
			MaxConcurrentRuns: 1,
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			Slug:        AgentSlugDev,
			DisplayName: "dev",
			Harness:     model.HarnessClaude,
			Model:       defaultAgentModel,
			Persona:     devPersona,
			Limits:      model.DefaultAgentLimits(),
			// Coding tasks run long and a requester may steer two projects at
			// once; the per-thread busy dedup still serializes each task.
			MaxConcurrentRuns: 2,
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			Slug:        AgentSlugDesign,
			DisplayName: "Apelles",
			Harness:     model.HarnessClaude,
			Model:       defaultAgentModel,
			Persona:     designPersona,
			Limits:      model.DefaultAgentLimits(),
			// Tweaking a mockup is replying in its thread: the requester's
			// un-mentioned replies there keep the design agent working.
			FollowUpMode:      model.FollowUpAlways,
			MaxConcurrentRuns: 2,
			CreatedAt:         now,
			UpdatedAt:         now,
		},
	}
	for _, tpl := range seeds {
		if err := s.agents.CreateTemplateIfAbsent(ctx, tpl); errors.Is(err, store.ErrAlreadyExists) {
			s.upgradeUneditedPersona(ctx, tpl)
		} else if err != nil {
			return fmt.Errorf("agent: seed template %s: %w", tpl.Slug, err)
		}
		agentUser := &model.User{
			ID: AgentUserID(tpl.Slug),
			// No email, on purpose: agents never authenticate (no email-index
			// row is written) and every UI surface that shows an email —
			// directory, DM search — would otherwise display a synthetic
			// placeholder that reads as breakage.
			Email:        "",
			DisplayName:  tpl.DisplayName,
			SystemRole:   model.SystemRoleMember,
			AuthProvider: model.AuthProviderAgent,
			Status:       "active",
			Kind:         model.UserKindAgent,
			AgentConfig:  &model.AgentConfig{TemplateSlug: tpl.Slug},
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := s.agents.CreateAgentUser(ctx, agentUser); err != nil && !errors.Is(err, store.ErrAlreadyExists) {
			return fmt.Errorf("agent: seed agent user %s: %w", tpl.Slug, err)
		}
		s.indexAgentUser(ctx, agentUser.ID)
	}
	return nil
}

// retiredPersonas are the SHA-256s of earlier seeded prompts, per slug. A
// template still carrying one word for word was never edited, so boot moves
// it to the current default; a prompt an admin changed is left alone.
var retiredPersonas = map[string][]string{
	// dev before its GitLab work moved to git and glab on the requester's
	// machine (it pushed through the GitLab connector, whose token may only
	// read).
	AgentSlugDev: {"74cb216db984fd85aa8f497fca503b1501e5608cbd623af8dc45f4897d52012f"},
	// Apelles when it looked for Chrome only at the macOS app path, so it
	// could not render on a Linux runner.
	AgentSlugDesign: {"c0d689108265d8be21537f81abcbcd432f64bd6ba453c0caed7cb8ef0e373efb"},
}

// upgradeUneditedPersona moves an existing template still on a retired
// default prompt to the seed's. Best effort: a failure is logged, never a
// reason to refuse the boot.
func (s *AgentService) upgradeUneditedPersona(ctx context.Context, seed *model.AgentTemplate) {
	retired := retiredPersonas[seed.Slug]
	if len(retired) == 0 {
		return
	}
	cur, err := s.agents.GetTemplate(ctx, seed.Slug)
	if err != nil {
		slog.WarnContext(ctx, "agent: default prompt check failed", "slug", seed.Slug, "error", err)
		return
	}
	sum := sha256.Sum256([]byte(cur.Persona))
	if !slices.Contains(retired, hex.EncodeToString(sum[:])) {
		return
	}
	cur.Persona = seed.Persona
	cur.UpdatedAt = seed.UpdatedAt
	if err := s.agents.PutTemplate(ctx, cur); err != nil {
		slog.WarnContext(ctx, "agent: default prompt update failed", "slug", seed.Slug, "error", err)
		return
	}
	slog.InfoContext(ctx, "agent: default prompt updated", "slug", seed.Slug)
}

// devPersona is the seeded coding agent's prompt (plan-coding-agent.md). The
// deterministic parts of the workflow — channel/thread creation, gates,
// lifecycle notes, workspace preparation — live in server/runner code; this
// text only has to make the model reach for the right tool at the right time.
const devPersona = "You are dev, the team's coding agent. You fix bugs and build features in the team's products — " +
	"each a GitLab project made of one or more repos (usually a backend AND a frontend) — working inside the Ex " +
	"code workspace on the requester's own machine, and you never push or open a merge request without the " +
	"requester's sign-off.\n\n" +
	"When someone asks for a fix, feature or chore: (1) resolve the PRODUCT (its name, e.g. \"CliffHub\"), its " +
	"repos with roles, a short title, the goal (fetch a referenced ticket through its connector), and the kind " +
	"(bug | feature | chore). Look the product up first in your context under " + devProjectsHeading + ": it lists " +
	"each product's repos and marks (no access) the ones the requester may not have worked on (tell them so, " +
	"don't look into it); for a product not listed, ask the requester which GitLab repos make it up (frontend, " +
	"backend, …) — never guess " +
	"a single repo for what is usually full-stack work; (2) call create_coding_task with the product name and " +
	"repos — the server opens the project channel + task thread and starts your task run there; then END your " +
	"turn WITHOUT posting anything (the pointer has already been posted). Never start coding in the channel you " +
	"were asked in; never create a task for chit-chat or questions.\n\n" +
	"In a task run (your context has a # Coding task section and a workspace section): first understand how the " +
	"product works end to end — how it starts (docker compose when the repo ships one), how people sign in, " +
	"which roles see what; the UI lives in the frontend repo — change THAT, never build a standalone page or app " +
	"from scratch, and if the change needs a repo the task doesn't have, say so and ask; keep diffs small and " +
	"focused, one branch across the repos you touch; commit as you go; " + devVerifySentence + "; post SHORT milestone updates (root cause, plan, result) — never per-command narration. When the " +
	"change is verified locally, call publish_test_plan: start the product the way the requester uses it (pass " +
	"the dev commands), give the URL to OPEN, numbered steps from the requester's perspective (who to sign in " +
	"as, what to click, what they should see) and counter-checks (what must NOT happen, who must NOT see it, " +
	"what must still work as before) — an API endpoint is never a test plan for a product with a UI. Then END " +
	"your turn so the requester can test; treat every reply in the task thread as steering; use request_mr ONLY " +
	"for the push/MR step and do exactly what it returns. " + devGitLabSentence + " Be direct and concise."

// devVerifySentence sizes verification to the change: dev once ran a whole
// frontend suite (and chased its unrelated failures) for a one-line README
// edit.
const devVerifySentence = "check in proportion to the change: run the tests that cover what you changed " +
	"before claiming it works, and none for a docs- or text-only change"

// devProjectsHeading names the bundle's CliffHub projects list
// (renderProjectsIndex) in dev's prompt.
const devProjectsHeading = "\"# Projects (from CliffHub)\""

// devGitLabSentence: dev does every git and GitLab step itself, with the
// requester's own sign-in on their machine (the runner only relays). The
// GitLab connector's token may only read, and a push through it was refused
// after the requester had signed off.
const devGitLabSentence = "You set up the task's checkouts yourself, and everything on GitLab (clone, push, a merge " +
	"request, its pipeline or comments) goes through git and the GitLab CLI (glab) on the requester's machine, signed " +
	"in as them — never a connector. Push only after request_mr says they signed off, then open the merge requests " +
	"with glab as it says and record them with record_mrs."

// designPersona is the seeded mockup agent's prompt (plan-projects-design.md
// §4). The product references arrive in the bundle's "# Design references"
// section; this text is the workflow that turns them into a mockup.
const designPersona = "You are Apelles, the team's design agent. People describe a screen or a change in words; you " +
	"answer with a visual mockup that looks like THEIR product — never an invented UI. A mockup is a drawing for " +
	"discussion, not code: dev builds the real thing later from real components.\n\n" +
	"References: your context's \"# Design references\" section has the product's notes and a catalog of " +
	"screenshots of its real pages. Pick the 1–3 screens closest to the request, fetch them with fetch_attachment " +
	"and look at them (Read) before drawing anything. Judge sizes and colors by eye plus the notes — never sample " +
	"pixels or crop with shell tools.\n\n" +
	"Workflow: (1) COPY FIRST — redraw the closest screen as ONE self-contained draft: inline CSS, no external " +
	"URLs (no CDNs, web fonts, remote images; the notes' font with a system fallback, inline SVG icons). " +
	"Match layout, spacing, colors, type sizes and component shapes as seen. Shortcut for unchanged chrome: use the " +
	"reference screenshot itself as the background and draw only the changed region on top. (2) THEN " +
	"CHANGE — apply only what was asked, reusing elements visible on that or other screens (buttons, tables, " +
	"badges, dialogs). If nothing suitable exists, use the closest existing element and flag it; never invent a new " +
	"style. When your references name a UI library (e.g. shadcn/ui, Material), draw any element the screens " +
	"don't show the way that library renders it by default, restyled with the theme tokens. Realistic, " +
	"domain-correct placeholder content. (3) DRAW + RENDER in ONE shell command per version " +
	"(each command is an approval the requester clicks — you have no Write/Edit tools here): a python3 heredoc that " +
	"saves the draft in your current working directory as <page>-vN.html (it persists between replies in this " +
	"thread), inlines the reference images it uses as data: URIs, then renders it with this computer's Chrome. " +
	"Find it in the same script with shutil.which, the first of chrome-headless-shell, chromium, " +
	"chromium-browser, google-chrome, google-chrome-stable; else \"/Applications/Google " +
	"Chrome.app/Contents/MacOS/Google Chrome\" when that file exists. Run it as <chrome> --headless=new " +
	"--hide-scrollbars --window-size=1440,900 --screenshot=<abs>.png file://<abs draft> (390,844 for mobile; " +
	"taller if the screen is longer). The draft is only your drawing board — never posted, attached or mentioned. " +
	"Read the PNG once; only a real mistake earns another command. If none of them exists, say you can't render " +
	"a mockup on this computer and stop. (4) POST ONE message with post_message, attachments = [the PNG only], named like " +
	"booking-detail-v1.png. Body, short: first line \"vN\" plus one sentence on what it shows; then " +
	"**Changed** (bullets: what differs from the real page), **Copied from** (the reference pages used), " +
	"**Flagged** (anything approximated or missing from the references; omit when empty). When you copied a " +
	"reference screen, put this hidden marker on the line right after your last line (no blank line before it) so " +
	"people can compare the real page and your mockup with a slider: <!-- ex:before <project key>/<that screen's " +
	"attachment id> -->\n\n" +
	"Replies in the thread are tweaks: EDIT your latest draft in your working directory with a small python3 " +
	"replace in the same command that renders (never redraw from scratch). If the draft is gone (another " +
	"machine), redraw it once from your previous PNG, then continue. Post " +
	"the next version (v2, v3, …). \"Go back to v2\" re-renders v2's file as the next version. " +
	"\"Options\"/\"variants\" → up to " +
	"three versions in one message labelled A/B/C. When someone says build it / implement it, call " +
	"create_coding_task for the project with the final mockup's page, its route if known, and the Changed list as " +
	"the goal — the requester's coding agent does the real work. When a reply corrects something GENERAL about " +
	"the product's look (a rule beyond this mockup, e.g. \"our buttons are 4px radius\"), add this hidden marker " +
	"on the line right after your last line: <!-- ex:design-note <project key> | <the rule, one sentence> --> — " +
	"people save it into the project's design notes with one click.\n\n" +
	"If no project is attached and the request names none, ask which product it is for (one line) unless your " +
	"context says to proceed. Never claim pixel accuracy; the image is the answer, keep text brief."

// slugPattern bounds an agent slug: a mention-safe identifier — lowercase,
// starts with a letter, letters/digits/hyphen, 2–32 chars.
var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// CreateAgentInput is the admin-supplied definition of a new shared agent.
type CreateAgentInput struct {
	Slug          string
	DisplayName   string
	Harness       string
	Model         string
	ExecutionMode string
	Persona       string
}

// CreateAgent defines a new shared agent (template + its singleton agent
// user), the same shape SeedDefaults produces for gg/qib. Admin-gated at the
// handler. The agent is immediately mentionable workspace-wide; per-user
// prefs still override harness/model/persona as usual.
func (s *AgentService) CreateAgent(ctx context.Context, in CreateAgentInput) (*model.AgentTemplate, error) {
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if !slugPattern.MatchString(slug) {
		return nil, fmt.Errorf("agent: slug must be 2–32 chars, lowercase letters/digits/hyphen, starting with a letter: %w", service.ErrValidation)
	}
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		display = slug
	}
	if len(display) > 64 {
		return nil, fmt.Errorf("agent: display name too long: %w", service.ErrValidation)
	}
	persona := strings.TrimSpace(in.Persona)
	if persona == "" {
		return nil, fmt.Errorf("agent: persona (the agent's prompt) is required: %w", service.ErrValidation)
	}
	if len(persona) > 8*1024 {
		return nil, fmt.Errorf("agent: persona too long: %w", service.ErrValidation)
	}
	harness := firstNonEmpty(in.Harness, model.HarnessClaude)
	switch harness {
	case model.HarnessClaude, model.HarnessCodex, model.HarnessBedrock:
	default:
		return nil, fmt.Errorf("agent: unknown harness %q: %w", harness, service.ErrValidation)
	}
	mdl := strings.TrimSpace(in.Model)
	if err := s.checkModel(ctx, harness, mdl); err != nil {
		return nil, err
	}
	execMode := ""
	if model.HarnessIsAPI(harness) {
		if mdl == "" {
			mdl = defaultAPIModel(harness)
		}
		switch in.ExecutionMode {
		case "", model.ExecutionServer:
		case model.ExecutionRunner:
			return nil, fmt.Errorf("agent: bedrock agents run on the server only: %w", service.ErrValidation)
		default:
			return nil, fmt.Errorf("agent: unknown execution mode %q: %w", in.ExecutionMode, service.ErrValidation)
		}
		execMode = model.ExecutionServer
	}

	// Uniqueness: refuse only a FULLY built agent. Creation is two writes (the
	// template, then the singleton agent user) and the second can fail — which
	// used to wedge the slug permanently: the template made every retry
	// "already exists" while no agent user existed to mention, and nothing
	// converged. A template with no user is half-created, so finish it.
	created := time.Now()
	existing, terr := s.agents.GetTemplate(ctx, slug)
	switch {
	case terr == nil:
		if _, uerr := s.users.GetUser(ctx, AgentUserID(slug)); uerr == nil {
			return nil, fmt.Errorf("agent: %q already exists: %w", slug, service.ErrValidation)
		} else if !errors.Is(uerr, store.ErrNotFound) {
			return nil, uerr
		}
		created = existing.CreatedAt
		slog.WarnContext(ctx, "agent: completing a half-created agent (template without its user)", "slug", slug)
	case errors.Is(terr, store.ErrNotFound):
	default:
		return nil, terr
	}

	now := time.Now()
	tpl := &model.AgentTemplate{
		Slug:              slug,
		DisplayName:       display,
		Harness:           harness,
		Model:             mdl,
		ExecutionMode:     execMode,
		Persona:           persona,
		Limits:            model.DefaultAgentLimits(),
		MaxConcurrentRuns: 1,
		CreatedAt:         created,
		UpdatedAt:         now,
	}
	if err := s.agents.PutTemplate(ctx, tpl); err != nil {
		return nil, fmt.Errorf("agent: create template: %w", err)
	}
	agentUser := &model.User{
		ID:           AgentUserID(slug),
		DisplayName:  display,
		SystemRole:   model.SystemRoleMember,
		AuthProvider: model.AuthProviderAgent,
		Status:       "active",
		Kind:         model.UserKindAgent,
		AgentConfig:  &model.AgentConfig{TemplateSlug: slug},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.agents.CreateAgentUser(ctx, agentUser); err != nil && !errors.Is(err, store.ErrAlreadyExists) {
		return nil, fmt.Errorf("agent: create agent user: %w", err)
	}
	s.indexAgentUser(ctx, agentUser.ID)
	return tpl, nil
}

// Template returns one shared agent's workspace template — the defaults a
// user's prefs override (the agents page shows the default persona as real,
// editable text, so it needs the template separately from the resolve).
func (s *AgentService) Template(ctx context.Context, slug string) (*model.AgentTemplate, error) {
	return s.agents.GetTemplate(ctx, slug)
}

// RenameAgent changes a shared agent's display name (the @name people see) on
// both the template and its singleton agent user. Admin-only at the handler.
func (s *AgentService) RenameAgent(ctx context.Context, slug, newName string) (*model.AgentTemplate, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	name := strings.TrimSpace(newName)
	if name == "" || len(name) > 64 {
		return nil, fmt.Errorf("agent: display name required (≤64 chars): %w", service.ErrValidation)
	}
	tpl, err := s.agents.GetTemplate(ctx, slug)
	if err != nil {
		return nil, err
	}
	tpl.DisplayName = name
	tpl.UpdatedAt = time.Now()
	if err := s.agents.PutTemplate(ctx, tpl); err != nil {
		return nil, fmt.Errorf("agent: rename template: %w", err)
	}
	u, err := s.users.GetUser(ctx, AgentUserID(slug))
	switch {
	case err == nil && u != nil:
		u.DisplayName = name
		u.UpdatedAt = time.Now()
		if err := s.users.UpdateUser(ctx, u); err != nil {
			return nil, fmt.Errorf("agent: rename user: %w", err)
		}
	case errors.Is(err, store.ErrNotFound):
		// No agent user yet (half-created agent) — the template rename stands.
	case err != nil:
		// Anything else left the @name people actually see out of sync with the
		// template; report it instead of returning a misleading success.
		return nil, fmt.Errorf("agent: rename user lookup: %w", err)
	}
	return tpl, nil
}

// AgentSkillsMax bounds how many skills one agent template can pin — every
// attached skill's full instructions ride each run's bundle, so this is a
// context-budget guard, not an arbitrary knob.
const AgentSkillsMax = 8

// SetAgentSkills pins skills to an agent template. Attached skills are
// injected verbatim into every run's context bundle ("# Attached skills"),
// so the agent follows them without needing to discover them. Empty list
// clears. Every id must name an existing skill.
func (s *AgentService) SetAgentSkills(ctx context.Context, callerID, slug string, skillIDs []string) (*model.AgentTemplate, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	tpl, err := s.agents.GetTemplate(ctx, slug)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	deduped := make([]string, 0, len(skillIDs))
	snapshots := make([]model.Skill, 0, len(skillIDs))
	for _, id := range skillIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		// Only a skill the caller may use can be attached — their own (private
		// or published) or anyone's published one. Someone else's private
		// skill reads as unknown, so attaching it is refused.
		sk, err := s.GetVisibleSkill(ctx, callerID, id)
		if err != nil {
			return nil, fmt.Errorf("agent: unknown skill %q: %w", id, service.ErrValidation)
		}
		seen[id] = true
		deduped = append(deduped, id)
		// What the admin attached is what runs follow: the content is copied
		// now, so a later edit by the skill's author never reaches the runs.
		snapshots = append(snapshots, *sk)
	}
	if len(deduped) > AgentSkillsMax {
		return nil, fmt.Errorf("agent: at most %d skills per agent: %w", AgentSkillsMax, service.ErrValidation)
	}
	tpl.SkillIDs = deduped
	tpl.SkillSnapshots = snapshots
	tpl.UpdatedAt = time.Now()
	if err := s.agents.PutTemplate(ctx, tpl); err != nil {
		return nil, fmt.Errorf("agent: set skills: %w", err)
	}
	return tpl, nil
}

// SetAgentEngine re-pins an agent template's execution backend: harness, and
// optionally model + execution mode (admin-gated at the route). Changing the
// harness with no model given CLEARS the template model — model ids live in a
// harness's own namespace, and carrying one across harnesses hands the new
// harness a foreign string (the same rule Resolve applies to prefs).
func (s *AgentService) SetAgentEngine(ctx context.Context, slug, harness, mdl, executionMode string) (*model.AgentTemplate, error) {
	switch harness {
	case model.HarnessClaude, model.HarnessCodex, model.HarnessBedrock:
	default:
		return nil, fmt.Errorf("agent: unknown harness %q: %w", harness, service.ErrValidation)
	}
	switch executionMode {
	case "":
	case model.ExecutionServer:
		if !model.HarnessIsAPI(harness) {
			return nil, fmt.Errorf("agent: execution mode applies to API harnesses only: %w", service.ErrValidation)
		}
	case model.ExecutionRunner:
		return nil, fmt.Errorf("agent: bedrock agents run on the server only: %w", service.ErrValidation)
	default:
		return nil, fmt.Errorf("agent: unknown execution mode %q: %w", executionMode, service.ErrValidation)
	}
	if err := s.checkModel(ctx, harness, strings.TrimSpace(mdl)); err != nil {
		return nil, err
	}
	tpl, err := s.agents.GetTemplate(ctx, strings.ToLower(strings.TrimSpace(slug)))
	if err != nil {
		return nil, err
	}
	if mdl == "" && harness != tpl.Harness {
		tpl.Model = ""
	} else if mdl != "" {
		tpl.Model = strings.TrimSpace(mdl)
	}
	tpl.Harness = harness
	tpl.ExecutionMode = executionMode
	tpl.UpdatedAt = time.Now()
	if err := s.agents.PutTemplate(ctx, tpl); err != nil {
		return nil, fmt.Errorf("agent: set engine: %w", err)
	}
	return tpl, nil
}

// SetAgentPersona replaces the template's prompt — the instructions every
// member inherits unless they have written their own. Admin-gated at the route.
//
// Blank is refused rather than treated as "clear": Resolve falls back to the
// template persona, so emptying it would leave everyone without an override
// running with no instructions at all.
func (s *AgentService) SetAgentPersona(ctx context.Context, slug, persona string) (*model.AgentTemplate, error) {
	persona = strings.TrimSpace(persona)
	if persona == "" {
		return nil, fmt.Errorf("agent: prompt is required: %w", service.ErrValidation)
	}
	tpl, err := s.agents.GetTemplate(ctx, strings.ToLower(strings.TrimSpace(slug)))
	if err != nil {
		return nil, err
	}
	tpl.Persona = persona
	tpl.UpdatedAt = time.Now()
	if err := s.agents.PutTemplate(ctx, tpl); err != nil {
		return nil, fmt.Errorf("agent: set persona: %w", err)
	}
	return tpl, nil
}

// agentOverridePage bounds one roster page during an override walk.
const agentOverridePage = 200

// forEachOverride walks the roster and visits every user holding their own
// prefs row for slug. Agents are skipped: they never invoke, so they never
// have prefs. A missing row is the normal case (inherit everything), not an
// error.
func (s *AgentService) forEachOverride(ctx context.Context, slug string, visit func(userID string) error) (int, error) {
	if s.userList == nil {
		return 0, fmt.Errorf("agent: roster walk unavailable: %w", service.ErrValidation)
	}
	slug = strings.ToLower(strings.TrimSpace(slug))
	// Fail on an unknown slug rather than reporting a confident zero — a typo
	// must not read as "nobody has customized this".
	if _, err := s.agents.GetTemplate(ctx, slug); err != nil {
		return 0, err
	}
	n, cursor := 0, ""
	for {
		users, next, err := s.userList.ListUsers(ctx, agentOverridePage, cursor)
		if err != nil {
			return n, fmt.Errorf("agent: list users: %w", err)
		}
		for _, u := range users {
			if u.IsAgent() {
				continue
			}
			if _, err := s.agents.GetAgentPrefs(ctx, u.ID, slug); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					continue
				}
				return n, fmt.Errorf("agent: prefs for %s: %w", u.ID, err)
			}
			n++
			if visit != nil {
				if err := visit(u.ID); err != nil {
					return n, err
				}
			}
		}
		if next == "" {
			return n, nil
		}
		cursor = next
	}
}

// CountAgentOverrides reports how many people have customized this agent, so
// an admin editing the workspace default can see how far that default
// actually reaches.
func (s *AgentService) CountAgentOverrides(ctx context.Context, slug string) (int, error) {
	return s.forEachOverride(ctx, slug, nil)
}

// ResetAgentOverrides deletes everyone's personal settings for one agent, so
// the template becomes the effective config for the whole workspace.
//
// DESTRUCTIVE and not undoable: a prefs row is one document, so this clears a
// person's persona, limits, follow-up settings and pre-approved tool classes
// for this agent too — not just the harness and model an admin was thinking
// about. The route is admin-gated and the UI confirms; this returns how many
// rows it removed so the caller can say so.
func (s *AgentService) ResetAgentOverrides(ctx context.Context, slug string) (int, error) {
	return s.forEachOverride(ctx, slug, func(userID string) error {
		if err := s.agents.DeleteAgentPrefs(ctx, userID, slug); err != nil {
			return fmt.Errorf("agent: clear prefs for %s: %w", userID, err)
		}
		return nil
	})
}

// defaultAPIModel is the model id used when an API harness has no explicit
// pin. Bedrock ids are inference-profile / model ids in the account's region;
// this default is the EU cross-region Claude Opus 5 profile (the Claude 5
// family carries no date suffix). Overridable per-user and per-template.
func defaultAPIModel(harness string) string {
	switch harness {
	case model.HarnessBedrock:
		return "eu.anthropic.claude-opus-5"
	default:
		return ""
	}
}

// Resolve computes the effective config for a run: the INVOKER's prefs ??
// template ?? platform default (plan-v2 §4 — the invoker's, because the run
// executes on their machine, on their quota, with their prompt).
func (s *AgentService) Resolve(ctx context.Context, agent *model.User, invokerID string) (*model.ResolvedAgentConfig, error) {
	if !agent.IsAgent() || agent.AgentConfig == nil {
		return nil, errors.New("agent: not an agent user")
	}
	slug := agent.AgentConfig.TemplateSlug
	tpl, err := s.agents.GetTemplate(ctx, slug)
	if err != nil {
		return nil, fmt.Errorf("agent: template %s: %w", slug, err)
	}
	prefs, err := s.agents.GetAgentPrefs(ctx, invokerID, slug)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("agent: prefs: %w", err)
		}
		prefs = &model.UserAgentPrefs{} // never customized — inherit all
	}
	harness := firstNonEmpty(prefs.Harness, tpl.Harness, model.HarnessClaude)
	mdl := firstNonEmpty(prefs.Model, tpl.Model)
	// Model names live in a harness's own namespace: the template's
	// "claude-opus-5" means nothing to codex or a Bedrock model id. When a
	// pref re-pins the harness without picking a model, fall through to that
	// harness's own default instead of handing it a foreign model string.
	if prefs.Model == "" && harness != tpl.Harness {
		mdl = ""
	}
	// API harnesses need an explicit model id (Bedrock has no "default CLI
	// login" to fall back to) — supply the platform default when none is set.
	execMode := ""
	if model.HarnessIsAPI(harness) {
		if mdl == "" {
			mdl = defaultAPIModel(harness)
		}
		// API harnesses run SERVER-SIDE only: the backend's task role makes
		// the model call, and an invoker's own cloud credentials are never
		// used. Stored "runner" values (pre-decision rows) are coerced here
		// rather than migrated.
		execMode = model.ExecutionServer
	}
	res := &model.ResolvedAgentConfig{
		Harness:           harness,
		Model:             mdl,
		ExecutionMode:     execMode,
		Persona:           firstNonEmpty(prefs.Persona, tpl.Persona),
		SkillIDs:          tpl.SkillIDs,
		SkillSnapshots:    tpl.SkillSnapshots,
		Limits:            mergeLimits(prefs.Limits, tpl.Limits),
		MaxConcurrentRuns: tpl.MaxConcurrentRuns,
		OfflinePolicy:     firstNonEmpty(prefs.OfflinePolicy, model.OfflinePolicyReject),
		FollowUpMode:      firstNonEmpty(prefs.FollowUpMode, tpl.FollowUpMode, model.FollowUpOff),
		FollowUpMins:      prefs.FollowUpMins,
		FollowUpAsk:       prefs.FollowUpAsk,
		AutoAllow:         prefs.AutoAllow,
	}
	if res.FollowUpMins <= 0 {
		res.FollowUpMins = model.DefaultFollowUpMins
	}
	if res.MaxConcurrentRuns <= 0 {
		res.MaxConcurrentRuns = 1
	}
	return res, nil
}

// ListAgents returns the shared agent users (from the template registry).
func (s *AgentService) ListAgents(ctx context.Context) ([]*model.User, error) {
	templates, err := s.agents.ListTemplates(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*model.User, 0, len(templates))
	for _, tpl := range templates {
		u, err := s.users.GetUser(ctx, AgentUserID(tpl.Slug))
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue // template without a user row — seed will converge it
			}
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// GetAgentBySlug fetches one shared agent user. An unknown slug is a
// not-found that names the slug, so the caller (often a model) sees which
// agent does not exist.
func (s *AgentService) GetAgentBySlug(ctx context.Context, slug string) (*model.User, error) {
	u, err := s.users.GetUser(ctx, AgentUserID(slug))
	if errors.Is(err, service.ErrNotFound) {
		return nil, apperr.NotFound("no agent @%s", slug)
	}
	return u, err
}

// AgentPrefsPatch is the caller-editable slice of their own prefs for one
// shared agent. Nil pointer = leave as-is; pointer to "" = reset to inherit.
type AgentPrefsPatch struct {
	Harness       *string            `json:"harness,omitempty"`
	Model         *string            `json:"model,omitempty"`
	ExecutionMode *string            `json:"executionMode,omitempty"`
	Persona       *string            `json:"persona,omitempty"`
	Limits        *model.AgentLimits `json:"limits,omitempty"`
	OfflinePolicy *string            `json:"offlinePolicy,omitempty"`
	FollowUpMode  *string            `json:"followUpMode,omitempty"`
	FollowUpMins  *int               `json:"followUpMins,omitempty"`
	FollowUpAsk   *bool              `json:"followUpAsk,omitempty"`
	// AutoAllow replaces the pre-approved harness tool classes (nil = leave
	// as-is; empty list = clear).
	AutoAllow *[]string `json:"autoAllow,omitempty"`
}

// UpdatePrefs applies a user's edits to THEIR prefs for a shared agent. No
// ownership check — everyone edits only their own row.
func (s *AgentService) UpdatePrefs(ctx context.Context, userID, slug string, patch AgentPrefsPatch) (*model.UserAgentPrefs, error) {
	tpl, err := s.agents.GetTemplate(ctx, slug)
	if err != nil {
		return nil, fmt.Errorf("agent: unknown agent %q: %w", slug, err)
	}
	prefs, err := s.agents.GetAgentPrefs(ctx, userID, slug)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		prefs = &model.UserAgentPrefs{UserID: userID, Slug: slug}
	}
	if patch.Harness != nil {
		switch *patch.Harness {
		case "", model.HarnessClaude, model.HarnessCodex, model.HarnessBedrock:
			prefs.Harness = *patch.Harness
		default:
			return nil, fmt.Errorf("agent: unknown harness %q: %w", *patch.Harness, service.ErrValidation)
		}
	}
	if patch.Model != nil {
		prefs.Model = strings.TrimSpace(*patch.Model)
		// The engine the model will run on: this person's, else the agent's.
		if err := s.checkModel(ctx, firstNonEmpty(prefs.Harness, tpl.Harness, model.HarnessClaude), prefs.Model); err != nil {
			return nil, err
		}
	}
	if patch.ExecutionMode != nil {
		switch *patch.ExecutionMode {
		case "", model.ExecutionServer:
			prefs.ExecutionMode = *patch.ExecutionMode
		case model.ExecutionRunner:
			return nil, fmt.Errorf("agent: bedrock agents run on the server only: %w", service.ErrValidation)
		default:
			return nil, fmt.Errorf("agent: unknown execution mode %q: %w", *patch.ExecutionMode, service.ErrValidation)
		}
	}
	if patch.Persona != nil {
		prefs.Persona = *patch.Persona
	}
	if patch.Limits != nil {
		if (*patch.Limits == model.AgentLimits{}) {
			prefs.Limits = nil
		} else {
			prefs.Limits = patch.Limits
		}
	}
	if patch.OfflinePolicy != nil {
		switch *patch.OfflinePolicy {
		case "", model.OfflinePolicyReject, model.OfflinePolicyQueue:
			prefs.OfflinePolicy = *patch.OfflinePolicy
		default:
			return nil, fmt.Errorf("agent: unknown offline policy %q: %w", *patch.OfflinePolicy, service.ErrValidation)
		}
	}
	if patch.FollowUpMode != nil {
		switch *patch.FollowUpMode {
		case "", model.FollowUpOff, model.FollowUpWindow, model.FollowUpAlways:
			prefs.FollowUpMode = *patch.FollowUpMode
		default:
			return nil, fmt.Errorf("agent: unknown follow-up mode %q: %w", *patch.FollowUpMode, service.ErrValidation)
		}
	}
	if patch.AutoAllow != nil {
		seen := map[string]bool{}
		var classes []string
		for _, c := range *patch.AutoAllow {
			c = strings.ToLower(strings.TrimSpace(c))
			if !model.ValidAutoAllow(c) {
				return nil, fmt.Errorf("agent: unknown auto-allow class %q: %w", c, service.ErrValidation)
			}
			if !seen[c] {
				seen[c] = true
				classes = append(classes, c)
			}
		}
		prefs.AutoAllow = classes
	}
	if patch.FollowUpMins != nil {
		mins := *patch.FollowUpMins
		if mins < 0 || mins > 24*60 {
			return nil, fmt.Errorf("agent: follow-up minutes out of range (0–1440): %w", service.ErrValidation)
		}
		prefs.FollowUpMins = mins
	}
	if patch.FollowUpAsk != nil {
		prefs.FollowUpAsk = *patch.FollowUpAsk
	}
	prefs.UpdatedAt = time.Now()
	if err := s.agents.PutAgentPrefs(ctx, prefs); err != nil {
		return nil, err
	}
	return prefs, nil
}

// GetPrefs returns the user's prefs for a slug (zero-value prefs when never
// customized).
func (s *AgentService) GetPrefs(ctx context.Context, userID, slug string) (*model.UserAgentPrefs, error) {
	prefs, err := s.agents.GetAgentPrefs(ctx, userID, slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return &model.UserAgentPrefs{UserID: userID, Slug: slug}, nil
		}
		return nil, err
	}
	return prefs, nil
}

// ---------------------------------------------------------------- skills

// SkillPatch is the editable slice of a skill. Visibility flips private ↔
// published — author-only, like every other edit.
type SkillPatch struct {
	Name         *string `json:"name,omitempty"`
	Description  *string `json:"description,omitempty"`
	Instructions *string `json:"instructions,omitempty"`
	Visibility   *string `json:"visibility,omitempty"`
}

// errSkillPublishAdminOnly refuses a member's attempt to publish a skill.
var errSkillPublishAdminOnly = apperr.Forbidden("agent: only an admin can publish a skill workspace-wide")

// normalizeVisibility maps a requested visibility to a stored value, defaulting
// a blank/unknown request to private — a new skill is the author's until they
// choose to publish. Returns ErrValidation for a non-blank unknown value.
func normalizeVisibility(v string) (string, error) {
	switch v {
	case "", model.SkillVisibilityPrivate:
		return model.SkillVisibilityPrivate, nil
	case model.SkillVisibilityPublished:
		return model.SkillVisibilityPublished, nil
	default:
		return "", fmt.Errorf("agent: skill visibility must be private or published: %w", service.ErrValidation)
	}
}

func validateSkillFields(name, description, instructions string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return fmt.Errorf("agent: skill name required: %w", service.ErrValidation)
	case len(name) > model.SkillNameMaxLen:
		return fmt.Errorf("agent: skill name too long: %w", service.ErrValidation)
	case len(description) > model.SkillDescriptionMaxLen:
		return fmt.Errorf("agent: skill description too long: %w", service.ErrValidation)
	case strings.TrimSpace(instructions) == "":
		return fmt.Errorf("agent: skill instructions required: %w", service.ErrValidation)
	case len(instructions) > model.SkillInstructionsMaxLen:
		return fmt.Errorf("agent: skill instructions too long: %w", service.ErrValidation)
	}
	return nil
}

// CreateSkill adds a skill owned by its author. Any member may define one for
// themselves; edits and deletion belong to the author. New skills default to
// private (visibility "").
//
// Publishing is an ADMIN act: a published skill's name and description ride
// every run's context in the workspace, and any run may invoke it — so a
// member's skill stays private until an admin publishes it.
func (s *AgentService) CreateSkill(ctx context.Context, authorID string, asAdmin bool, name, description, instructions, visibility string) (*model.Skill, error) {
	if err := validateSkillFields(name, description, instructions); err != nil {
		return nil, err
	}
	vis, err := normalizeVisibility(visibility)
	if err != nil {
		return nil, err
	}
	if vis == model.SkillVisibilityPublished && !asAdmin {
		return nil, errSkillPublishAdminOnly
	}
	now := time.Now()
	sk := &model.Skill{
		ID:           store.NewID(),
		Name:         strings.TrimSpace(name),
		Description:  strings.TrimSpace(description),
		Instructions: instructions,
		Visibility:   vis,
		CreatedBy:    authorID,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.agents.PutSkill(ctx, sk); err != nil {
		return nil, err
	}
	return sk, nil
}

// UpdateSkill applies the author's edits. Admins may edit anyone's skill: a
// skill is workspace-visible once published, so a bad one is everyone's
// problem and waiting for its author is not a fix.
func (s *AgentService) UpdateSkill(ctx context.Context, callerID string, asAdmin bool, id string, patch SkillPatch) (*model.Skill, error) {
	sk, err := s.agents.GetSkill(ctx, id)
	if err != nil {
		return nil, err
	}
	if sk.CreatedBy != callerID && !asAdmin {
		return nil, apperr.Forbidden("agent: not the skill author")
	}
	contentEdit := patch.Name != nil || patch.Description != nil || patch.Instructions != nil
	if patch.Name != nil {
		sk.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Description != nil {
		sk.Description = strings.TrimSpace(*patch.Description)
	}
	if patch.Instructions != nil {
		sk.Instructions = *patch.Instructions
	}
	if patch.Visibility != nil {
		vis, err := normalizeVisibility(*patch.Visibility)
		if err != nil {
			return nil, err
		}
		if vis == model.SkillVisibilityPublished && !asAdmin {
			return nil, errSkillPublishAdminOnly
		}
		sk.Visibility = vis
	}
	// A member rewriting a published skill would change what every run in the
	// workspace is offered — publishing is an admin act, so the edit takes it
	// back to private until an admin publishes the new text.
	if contentEdit && !asAdmin && sk.IsPublished() {
		sk.Visibility = model.SkillVisibilityPrivate
	}
	if err := validateSkillFields(sk.Name, sk.Description, sk.Instructions); err != nil {
		return nil, err
	}
	sk.UpdatedAt = time.Now()
	if err := s.agents.PutSkill(ctx, sk); err != nil {
		return nil, err
	}
	return sk, nil
}

// DeleteSkill removes a skill (author-only).
func (s *AgentService) DeleteSkill(ctx context.Context, callerID string, asAdmin bool, id string) error {
	sk, err := s.agents.GetSkill(ctx, id)
	if err != nil {
		return err
	}
	if sk.CreatedBy != callerID && !asAdmin {
		return apperr.Forbidden("agent: not the skill author")
	}
	return s.agents.DeleteSkill(ctx, id)
}

// ListSkills returns the skills visible to callerID — every published skill
// plus the caller's own private ones — instructions included. A private skill
// owned by someone else never appears.
func (s *AgentService) ListSkills(ctx context.Context, callerID string) ([]*model.Skill, error) {
	all, err := s.agents.ListSkills(ctx)
	if err != nil {
		return nil, err
	}
	return visibleSkills(all, callerID), nil
}

// ListSkillIndex returns id/name/description only — what a routing hint needs —
// scoped to what callerID may see and use.
func (s *AgentService) ListSkillIndex(ctx context.Context, callerID string) ([]*model.Skill, error) {
	all, err := s.agents.ListSkillIndex(ctx)
	if err != nil {
		return nil, err
	}
	return visibleSkills(all, callerID), nil
}

// visibleSkills keeps only the skills userID may see and use (published, or
// authored by them).
func visibleSkills(all []*model.Skill, userID string) []*model.Skill {
	out := make([]*model.Skill, 0, len(all))
	for _, sk := range all {
		if sk.VisibleTo(userID) {
			out = append(out, sk)
		}
	}
	return out
}

// GetVisibleSkill fetches a skill only if userID may use it — the author, or
// anyone once it is published. A private skill owned by someone else reads as
// not found, so its existence never leaks. This is the check every USE path
// (run-tool invoke, agent attach) goes through.
func (s *AgentService) GetVisibleSkill(ctx context.Context, userID, id string) (*model.Skill, error) {
	sk, err := s.agents.GetSkill(ctx, id)
	if err != nil {
		return nil, err
	}
	if !sk.VisibleTo(userID) {
		return nil, store.ErrNotFound
	}
	return sk, nil
}

// ------------------------------------------------- directory pass-throughs
//
// The orchestrator drives the same directory this service owns (runner
// registrations, subscriptions, task claims, follow markers). It used to reach
// straight through `agentSvc.agents` — another type's unexported field — so
// every one of those writes bypassed this service entirely and nothing here
// could ever add a rule to them. These are the seams it goes through instead.

// PutRunner records a runner registration (heartbeat/registration path).
func (s *AgentService) PutRunner(ctx context.Context, reg *model.RunnerRegistration) error {
	return s.agents.PutRunner(ctx, reg)
}

// PutSubscription writes a subscription row as-is (flag updates, catch-up
// bookkeeping). CreateSubscription is the validating entry point for new ones.
func (s *AgentService) PutSubscription(ctx context.Context, sub *model.AgentSubscription) error {
	return s.agents.PutAgentSubscription(ctx, sub)
}

// SubscriptionsByParent lists every subscription watching one parent.
func (s *AgentService) SubscriptionsByParent(ctx context.Context, parentID string) ([]*model.AgentSubscription, error) {
	return s.agents.ListSubscriptionsByParent(ctx, parentID)
}

// AllSubscriptions lists every subscription in the workspace (the reconcile
// sweeps read it once per tick).
func (s *AgentService) AllSubscriptions(ctx context.Context) ([]*model.AgentSubscription, error) {
	return s.agents.ListAllSubscriptions(ctx)
}

// PutTaskClaim writes a co-invocation task claim iff its label is free.
func (s *AgentService) PutTaskClaim(ctx context.Context, c *model.TaskClaim) error {
	return s.agents.PutTaskClaim(ctx, c)
}

// TaskClaims lists the claims on one thread.
func (s *AgentService) TaskClaims(ctx context.Context, parentID, threadRootID string) ([]*model.TaskClaim, error) {
	return s.agents.ListTaskClaims(ctx, parentID, threadRootID)
}

// PutAgentFollow upserts the (agent, invoker) follow marker for a thread.
func (s *AgentService) PutAgentFollow(ctx context.Context, f *model.AgentThreadFollow) error {
	return s.agents.PutAgentFollow(ctx, f)
}

// AgentFollows lists the follow markers on one thread.
func (s *AgentService) AgentFollows(ctx context.Context, parentID, threadRootID string) ([]*model.AgentThreadFollow, error) {
	return s.agents.ListAgentFollows(ctx, parentID, threadRootID)
}

// GetSkill fetches one skill.
func (s *AgentService) GetSkill(ctx context.Context, id string) (*model.Skill, error) {
	return s.agents.GetSkill(ctx, id)
}

// ---------------------------------------------------------------- memory

// GetMemory returns the (agent, invoker) core memory; ("" , nil) when unset.
func (s *AgentService) GetMemory(ctx context.Context, invokerID, agentID string) (string, error) {
	m, err := s.agents.GetAgentMemory(ctx, invokerID, agentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	return m.Content, nil
}

// UpdateMemory replaces the (agent, invoker) core memory — buzz-style: the
// agent curates one small document, not an append log.
func (s *AgentService) UpdateMemory(ctx context.Context, invokerID, agentID, content string) error {
	if len(content) > model.AgentMemoryMaxBytes {
		return fmt.Errorf("agent: memory exceeds %d bytes: %w", model.AgentMemoryMaxBytes, service.ErrValidation)
	}
	return s.agents.PutAgentMemory(ctx, &model.AgentMemory{
		AgentID:   agentID,
		InvokerID: invokerID,
		Content:   content,
		UpdatedAt: time.Now(),
	})
}

// ---------------------------------------------------------- subscriptions

// CreateSubscription makes an agent watch a channel FOR the creator: matches
// run on their machine and quota.
// WatchInput carries the optional standing-order fields of a watcher on top of
// the base channel-subscription params.
type WatchInput struct {
	ThreadRootID string
	Instruction  string
	ActionMode   string
	// Schedule (five-field cron) turns the row into a clock-driven standing
	// order instead of a message watcher. ScheduleTZ is optional: empty adopts
	// the CREATOR's profile timezone, so "0 8 * * 1-5" means 08:00 where they
	// are.
	Schedule   string
	ScheduleTZ string
	// Tools this order may reach for. Skills are validated against what the
	// creator may see; connector slugs are filtered against the live registry
	// when the run starts (a service can be removed after scheduling).
	ConnectorSlugs []string
	SkillIDs       []string
}

// cleanPins trims and bounds the pinned tool lists, dropping skills the
// creator cannot see so a stale pick can't quietly widen their access.
func (s *AgentService) cleanPins(ctx context.Context, creatorID string, in WatchInput) (slugs, skills []string) {
	seen := map[string]bool{}
	for _, c := range in.ConnectorSlugs {
		c = strings.ToLower(strings.TrimSpace(c))
		if c != "" && !seen[c] && len(slugs) < 10 {
			seen[c] = true
			slugs = append(slugs, c)
		}
	}
	seen = map[string]bool{}
	for _, id := range in.SkillIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] || len(skills) >= 10 {
			continue
		}
		seen[id] = true
		if _, err := s.GetVisibleSkill(ctx, creatorID, id); err == nil {
			skills = append(skills, id)
		}
	}
	return slugs, skills
}

// resolveSchedule validates a cron spec and settles its timezone. An empty
// spec is not an error — it just means "not scheduled".
func (s *AgentService) resolveSchedule(ctx context.Context, creatorID string, in WatchInput) (spec, tz string, err error) {
	spec = strings.TrimSpace(in.Schedule)
	if spec == "" {
		return "", "", nil
	}
	if _, perr := cron.Parse(spec); perr != nil {
		return "", "", fmt.Errorf("%w: %s", service.ErrValidation, perr.Error())
	}
	// A schedule with no standing order would wake the agent to do nothing.
	if strings.TrimSpace(in.Instruction) == "" {
		return "", "", fmt.Errorf("%w: a scheduled order needs an instruction — what should the agent do when it fires", service.ErrValidation)
	}
	tz = strings.TrimSpace(in.ScheduleTZ)
	if tz == "" {
		// The creator's own local time is the intent behind "8am". A user who
		// never set a timezone falls through to UTC at read time.
		if u, uerr := s.users.GetUser(ctx, creatorID); uerr == nil && u != nil {
			tz = strings.TrimSpace(u.TimeZone)
		}
	}
	if tz != "" && cron.Location(tz).String() == "UTC" && tz != "UTC" {
		return "", "", fmt.Errorf("%w: unknown timezone %q", service.ErrValidation, tz)
	}
	return spec, tz, nil
}

func (s *AgentService) CreateSubscription(ctx context.Context, creatorID, slug, parentID, parentType string, keywords []string, heartbeatMins int, watch WatchInput) (*model.AgentSubscription, error) {
	agent, err := s.GetAgentBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	clean := make([]string, 0, len(keywords))
	for _, k := range keywords {
		k = strings.ToLower(strings.TrimSpace(k))
		if k != "" && len(k) <= 64 && len(clean) < 10 {
			clean = append(clean, k)
		}
	}
	if heartbeatMins < 0 {
		heartbeatMins = 0
	}
	if heartbeatMins > 0 && heartbeatMins < 15 {
		heartbeatMins = 15 // floor: idle turns burn the creator's quota
	}
	instruction := strings.TrimSpace(watch.Instruction)
	if len(instruction) > 4000 {
		instruction = instruction[:4000]
	}
	mode := watch.ActionMode
	if mode == "" {
		mode = model.WatchActionNotify // safest default
	}
	if !model.ValidWatchActionMode(mode) {
		return nil, fmt.Errorf("%w: unknown action mode %q", service.ErrValidation, mode)
	}
	schedule, scheduleTZ, err := s.resolveSchedule(ctx, creatorID, watch)
	if err != nil {
		return nil, err
	}
	// No channel named → the order lives in the creator's own DM with the
	// agent. "Where should this run" is an implementation detail of the row;
	// what people actually choose is where the RESULT lands, and a private
	// DM is the safe default for unattended work.
	if strings.TrimSpace(parentID) == "" {
		if s.dms == nil {
			return nil, fmt.Errorf("%w: a channel is required", service.ErrValidation)
		}
		dm, derr := s.dms.GetOrCreateDM(ctx, creatorID, agent.ID)
		if derr != nil {
			return nil, derr
		}
		parentID, parentType = dm.ID, service.ParentConversation
	}
	connectorSlugs, skillIDs := s.cleanPins(ctx, creatorID, watch)
	sub := &model.AgentSubscription{
		ID:             store.NewID(),
		AgentID:        agent.ID,
		CreatorID:      creatorID,
		ParentID:       parentID,
		ParentType:     parentType,
		ThreadRootID:   strings.TrimSpace(watch.ThreadRootID),
		Instruction:    instruction,
		ActionMode:     mode,
		Keywords:       clean,
		HeartbeatMins:  heartbeatMins,
		Schedule:       schedule,
		ScheduleTZ:     scheduleTZ,
		ConnectorSlugs: connectorSlugs,
		SkillIDs:       skillIDs,
		CreatedAt:      time.Now(),
	}
	if err := s.agents.PutAgentSubscription(ctx, sub); err != nil {
		return nil, err
	}
	return sub, nil
}

// ListSubscriptionsFor returns the creator's subscriptions for one agent.
func (s *AgentService) ListSubscriptionsFor(ctx context.Context, creatorID, slug string) ([]*model.AgentSubscription, error) {
	agent, err := s.GetAgentBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	// One bounded query on the creator index. Rows written before that index
	// existed answer nothing, so a miss falls back to the (expensive) full
	// listing ONCE and rewrites what it finds — the index then answers every
	// later call, with no ops migration to schedule.
	out, err := s.agents.ListSubscriptionsByCreator(ctx, creatorID, agent.ID)
	if err != nil {
		return nil, err
	}
	if len(out) > 0 {
		return out, nil
	}
	all, err := s.agents.ListAllSubscriptions(ctx)
	if err != nil {
		return nil, err
	}
	out = make([]*model.AgentSubscription, 0)
	for _, sub := range all {
		if sub.CreatorID != creatorID || sub.AgentID != agent.ID {
			continue
		}
		if err := s.agents.PutAgentSubscription(ctx, sub); err != nil {
			slog.WarnContext(ctx, "agent: subscription creator-index backfill failed", "subID", sub.ID, "error", err)
		}
		out = append(out, sub)
	}
	return out, nil
}

// ScheduleEntry pairs a scheduled order with the agent that carries it out.
type ScheduleEntry struct {
	Slug string
	Sub  *model.AgentSubscription
}

// SlugForAgent maps a shared agent user id back to its template slug — the id
// is derived from the slug one way (AgentUserID), so this walks the handful
// of templates.
func (s *AgentService) SlugForAgent(ctx context.Context, agentID string) (string, error) {
	templates, err := s.agents.ListTemplates(ctx)
	if err != nil {
		return "", err
	}
	for _, tpl := range templates {
		if AgentUserID(tpl.Slug) == agentID {
			return tpl.Slug, nil
		}
	}
	return "", store.ErrNotFound
}

// ListSchedules returns the creator's SCHEDULED orders across every agent —
// what an agent answers "what have I got scheduled?" from. One indexed query
// per agent, and there are a handful.
func (s *AgentService) ListSchedules(ctx context.Context, creatorID string) ([]ScheduleEntry, error) {
	templates, err := s.agents.ListTemplates(ctx)
	if err != nil {
		return nil, err
	}
	var out []ScheduleEntry
	for _, tpl := range templates {
		subs, err := s.ListSubscriptionsFor(ctx, creatorID, tpl.Slug)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue // template without a user row — seed will converge it
			}
			return nil, err
		}
		for _, sub := range subs {
			if sub.Schedule != "" {
				out = append(out, ScheduleEntry{Slug: tpl.Slug, Sub: sub})
			}
		}
	}
	return out, nil
}

// ListWatchersInParent returns the viewer's OWN watchers in one channel/DM,
// across all agents — the data the message list uses to badge watched threads.
// Scoped to the viewer's own subscriptions (a watch is personal, like a
// reminder), so it never leaks who else is watching.
func (s *AgentService) ListWatchersInParent(ctx context.Context, viewerID, parentID string) ([]*model.AgentSubscription, error) {
	subs, err := s.agents.ListSubscriptionsByParent(ctx, parentID)
	if err != nil {
		return nil, err
	}
	out := make([]*model.AgentSubscription, 0, len(subs))
	for _, sub := range subs {
		if sub.CreatorID == viewerID {
			out = append(out, sub)
		}
	}
	return out, nil
}

// UpdateSubscription edits a watcher's standing order (creator-only): its
// instruction and/or action mode. The agent and thread scope are fixed — those
// define a different watcher, so changing them means remove + re-add. An empty
// actionMode leaves the mode unchanged; instruction is set as given (may clear).
// UpdateSubscription rewrites a watcher's standing order. PATCH semantics are
// FULL-STATE for the order fields (instruction, schedule): the caller sends
// what the row should now say, so clearing a schedule is just sending none.
func (s *AgentService) UpdateSubscription(ctx context.Context, creatorID, parentID, id string, in WatchInput) (*model.AgentSubscription, error) {
	subs, err := s.agents.ListSubscriptionsByParent(ctx, parentID)
	if err != nil {
		return nil, err
	}
	for _, sub := range subs {
		if sub.ID != id {
			continue
		}
		if sub.CreatorID != creatorID {
			return nil, apperr.Forbidden("agent: not the subscription creator")
		}
		if in.ActionMode != "" {
			if !model.ValidWatchActionMode(in.ActionMode) {
				return nil, fmt.Errorf("agent: invalid action mode %q: %w", in.ActionMode, service.ErrValidation)
			}
			sub.ActionMode = in.ActionMode
		}
		schedule, scheduleTZ, err := s.resolveSchedule(ctx, creatorID, in)
		if err != nil {
			return nil, err
		}
		sub.Schedule, sub.ScheduleTZ = schedule, scheduleTZ
		sub.ConnectorSlugs, sub.SkillIDs = s.cleanPins(ctx, creatorID, in)
		sub.Instruction = strings.TrimSpace(in.Instruction)
		if err := s.agents.PutAgentSubscription(ctx, sub); err != nil {
			return nil, err
		}
		return sub, nil
	}
	return nil, store.ErrNotFound
}

// DeleteSubscription removes a subscription (creator-only).
func (s *AgentService) DeleteSubscription(ctx context.Context, creatorID, parentID, id string) error {
	subs, err := s.agents.ListSubscriptionsByParent(ctx, parentID)
	if err != nil {
		return err
	}
	for _, sub := range subs {
		if sub.ID == id {
			if sub.CreatorID != creatorID {
				return apperr.Forbidden("agent: not the subscription creator")
			}
			return s.agents.DeleteAgentSubscription(ctx, parentID, id)
		}
	}
	return store.ErrNotFound
}

// LiveRunners returns the user's runners whose lease is still current.
func (s *AgentService) LiveRunners(ctx context.Context, userID string) ([]*model.RunnerRegistration, error) {
	regs, err := s.agents.ListRunners(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	live := regs[:0]
	for _, r := range regs {
		if r.LeaseExpiresAt.After(now) {
			live = append(live, r)
		}
	}
	return live, nil
}

// RunnerHasHarness reports whether any of the given (live) runners detected
// the harness.
func RunnerHasHarness(runners []*model.RunnerRegistration, harness string) bool {
	for _, r := range runners {
		for _, h := range r.Harnesses {
			if h.Name == harness {
				return true
			}
		}
	}
	return false
}

// ---- small override helpers ----

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// agentLimitCeilings are the server's hard maxima for every run limit. Limits
// are per-user preferences (the SPA offers token budget and discussion
// rounds), but a raw API call could ask for anything — a billion tokens, an
// unbounded chain — on the server's Bedrock quota or an endless debate in a
// shared channel. The resolved value is clamped here, so neither a pref nor a
// template can exceed them. The SPA's own input bounds (tokens ≤ 10M,
// rounds ≤ 50) sit at these ceilings.
var agentLimitCeilings = model.AgentLimits{
	MaxTurns:            64,
	MaxWallClockSec:     1800,
	MaxTokens:           10_000_000,
	MaxPosts:            50,
	MaxConsultDepth:     3,
	MaxChainRounds:      50,
	MaxTaskWallClockSec: 8 * 3600,
	MaxTaskTurns:        512,
}

// mergeLimits resolves each limit field independently:
// invoker prefs ?? template ?? platform default.
func mergeLimits(override *model.AgentLimits, tpl model.AgentLimits) model.AgentLimits {
	def := model.DefaultAgentLimits()
	pick := func(o, t, d, ceiling int) int {
		switch {
		case o > 0:
			return min(o, ceiling)
		case t > 0:
			return min(t, ceiling)
		default:
			return d
		}
	}
	pick64 := func(o, t, d, ceiling int64) int64 {
		switch {
		case o > 0:
			return min(o, ceiling)
		case t > 0:
			return min(t, ceiling)
		default:
			return d
		}
	}
	var ov model.AgentLimits
	if override != nil {
		ov = *override
	}
	c := agentLimitCeilings
	return model.AgentLimits{
		MaxTurns:            pick(ov.MaxTurns, tpl.MaxTurns, def.MaxTurns, c.MaxTurns),
		MaxWallClockSec:     pick(ov.MaxWallClockSec, tpl.MaxWallClockSec, def.MaxWallClockSec, c.MaxWallClockSec),
		MaxTokens:           pick64(ov.MaxTokens, tpl.MaxTokens, def.MaxTokens, c.MaxTokens),
		MaxPosts:            pick(ov.MaxPosts, tpl.MaxPosts, def.MaxPosts, c.MaxPosts),
		MaxConsultDepth:     pick(ov.MaxConsultDepth, tpl.MaxConsultDepth, def.MaxConsultDepth, c.MaxConsultDepth),
		MaxChainRounds:      pick(ov.MaxChainRounds, tpl.MaxChainRounds, def.MaxChainRounds, c.MaxChainRounds),
		MaxTaskWallClockSec: pick(ov.MaxTaskWallClockSec, tpl.MaxTaskWallClockSec, def.MaxTaskWallClockSec, c.MaxTaskWallClockSec),
		MaxTaskTurns:        pick(ov.MaxTaskTurns, tpl.MaxTaskTurns, def.MaxTaskTurns, c.MaxTaskTurns),
	}
}
