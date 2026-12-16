package agents

// Coverage tests for internal/agents/agent.go. Everything here is prefixed
// agentCov / TestAgentCov to stay clear of parallel work in this package.
// agentCovDir wraps the package's in-memory fakeAgentDir (orchestrator_test.go)
// with per-method error injection so every store-error arm is reachable.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
	"github.com/DigitalTolk/ex/internal/store"
)

// errAgentCov is the injected store failure for error-arm tests.
var errAgentCov = errors.New("agentCov: boom")

// agentCovDir embeds the shared in-memory fake and fails any method named in
// errs with the mapped error instead of delegating.
type agentCovDir struct {
	*fakeAgentDir
	errs map[string]error
	// hideCreatorIndex makes the creator-indexed listing answer nothing, which
	// is how rows written before that index existed behave.
	hideCreatorIndex bool
}

func agentCovNewDir() *agentCovDir {
	return &agentCovDir{fakeAgentDir: newFakeAgentDir(), errs: map[string]error{}}
}

func (d *agentCovDir) CreateTemplateIfAbsent(ctx context.Context, tpl *model.AgentTemplate) error {
	if err := d.errs["CreateTemplateIfAbsent"]; err != nil {
		return err
	}
	return d.fakeAgentDir.CreateTemplateIfAbsent(ctx, tpl)
}

func (d *agentCovDir) CreateAgentUser(ctx context.Context, user *model.User) error {
	if err := d.errs["CreateAgentUser"]; err != nil {
		return err
	}
	return d.fakeAgentDir.CreateAgentUser(ctx, user)
}

func (d *agentCovDir) PutTemplate(ctx context.Context, tpl *model.AgentTemplate) error {
	if err := d.errs["PutTemplate"]; err != nil {
		return err
	}
	return d.fakeAgentDir.PutTemplate(ctx, tpl)
}

func (d *agentCovDir) GetTemplate(ctx context.Context, slug string) (*model.AgentTemplate, error) {
	if err := d.errs["GetTemplate"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.GetTemplate(ctx, slug)
}

func (d *agentCovDir) ListTemplates(ctx context.Context) ([]*model.AgentTemplate, error) {
	if err := d.errs["ListTemplates"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.ListTemplates(ctx)
}

func (d *agentCovDir) GetAgentPrefs(ctx context.Context, userID, slug string) (*model.UserAgentPrefs, error) {
	if err := d.errs["GetAgentPrefs"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.GetAgentPrefs(ctx, userID, slug)
}

func (d *agentCovDir) PutAgentPrefs(ctx context.Context, prefs *model.UserAgentPrefs) error {
	if err := d.errs["PutAgentPrefs"]; err != nil {
		return err
	}
	return d.fakeAgentDir.PutAgentPrefs(ctx, prefs)
}

func (d *agentCovDir) DeleteAgentPrefs(ctx context.Context, userID, slug string) error {
	if err := d.errs["DeleteAgentPrefs"]; err != nil {
		return err
	}
	return d.fakeAgentDir.DeleteAgentPrefs(ctx, userID, slug)
}

func (d *agentCovDir) PutSkill(ctx context.Context, sk *model.Skill) error {
	if err := d.errs["PutSkill"]; err != nil {
		return err
	}
	return d.fakeAgentDir.PutSkill(ctx, sk)
}

func (d *agentCovDir) GetSkill(ctx context.Context, id string) (*model.Skill, error) {
	if err := d.errs["GetSkill"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.GetSkill(ctx, id)
}

func (d *agentCovDir) ListSkills(ctx context.Context) ([]*model.Skill, error) {
	if err := d.errs["ListSkills"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.ListSkills(ctx)
}

func (d *agentCovDir) ListSkillIndex(ctx context.Context) ([]*model.Skill, error) {
	if err := d.errs["ListSkillIndex"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.ListSkillIndex(ctx)
}

func (d *agentCovDir) GetAgentMemory(ctx context.Context, invokerID, agentID string) (*model.AgentMemory, error) {
	if err := d.errs["GetAgentMemory"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.GetAgentMemory(ctx, invokerID, agentID)
}

func (d *agentCovDir) PutAgentSubscription(ctx context.Context, sub *model.AgentSubscription) error {
	if err := d.errs["PutAgentSubscription"]; err != nil {
		return err
	}
	return d.fakeAgentDir.PutAgentSubscription(ctx, sub)
}

func (d *agentCovDir) ListSubscriptionsByParent(ctx context.Context, parentID string) ([]*model.AgentSubscription, error) {
	if err := d.errs["ListSubscriptionsByParent"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.ListSubscriptionsByParent(ctx, parentID)
}

// ListSubscriptionsByCreator mirrors the store's creator index; the fake
// filters its own rows.
func (d *agentCovDir) ListSubscriptionsByCreator(ctx context.Context, creatorID, agentID string) ([]*model.AgentSubscription, error) {
	if d.hideCreatorIndex {
		return nil, nil
	}
	all, err := d.ListAllSubscriptions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*model.AgentSubscription, 0, len(all))
	for _, sub := range all {
		if sub.CreatorID == creatorID && sub.AgentID == agentID {
			out = append(out, sub)
		}
	}
	return out, nil
}

func (d *agentCovDir) ListAllSubscriptions(ctx context.Context) ([]*model.AgentSubscription, error) {
	if err := d.errs["ListAllSubscriptions"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.ListAllSubscriptions(ctx)
}

func (d *agentCovDir) ListRunners(ctx context.Context, ownerID string) ([]*model.RunnerRegistration, error) {
	if err := d.errs["ListRunners"]; err != nil {
		return nil, err
	}
	return d.fakeAgentDir.ListRunners(ctx, ownerID)
}

// agentCovUsers implements agentUserGetter with injectable failures.
type agentCovUsers struct {
	users     map[string]*model.User
	errGet    error
	errUpdate error
}

func (f *agentCovUsers) GetUser(_ context.Context, id string) (*model.User, error) {
	if f.errGet != nil {
		return nil, f.errGet
	}
	u, ok := f.users[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (f *agentCovUsers) UpdateUser(_ context.Context, u *model.User) error {
	if f.errUpdate != nil {
		return f.errUpdate
	}
	cp := *u
	f.users[u.ID] = &cp
	return nil
}

func agentCovNewSvc() (*AgentService, *agentCovDir, *agentCovUsers) {
	dir := agentCovNewDir()
	users := &agentCovUsers{users: map[string]*model.User{}}
	return NewAgentService(dir, users), dir, users
}

// agentCovSeedAgent installs a template plus its shared agent user row.
func agentCovSeedAgent(t *testing.T, dir *agentCovDir, users *agentCovUsers, slug string) *model.AgentTemplate {
	t.Helper()
	now := time.Now()
	tpl := &model.AgentTemplate{
		Slug:              slug,
		DisplayName:       slug,
		Harness:           model.HarnessClaude,
		Model:             defaultAgentModel,
		Persona:           "seeded persona",
		Limits:            model.DefaultAgentLimits(),
		MaxConcurrentRuns: 1,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := dir.fakeAgentDir.PutTemplate(context.Background(), tpl); err != nil {
		t.Fatalf("seed template: %v", err)
	}
	users.users[AgentUserID(slug)] = &model.User{
		ID:          AgentUserID(slug),
		DisplayName: slug,
		Kind:        model.UserKindAgent,
		AgentConfig: &model.AgentConfig{TemplateSlug: slug},
	}
	return tpl
}

func TestAgentCovSeedDefaults(t *testing.T) {
	ctx := context.Background()
	svc, dir, _ := agentCovNewSvc()
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	for _, slug := range []string{AgentSlugGG, AgentSlugQib, AgentSlugDev} {
		if _, err := dir.GetTemplate(ctx, slug); err != nil {
			t.Fatalf("template %s missing: %v", slug, err)
		}
		if dir.agents[AgentUserID(slug)] == nil {
			t.Fatalf("agent user %s missing", slug)
		}
	}
	// Idempotent: second run swallows ErrAlreadyExists from both creates.
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatalf("re-seed: %v", err)
	}

	dir.errs["CreateTemplateIfAbsent"] = errAgentCov
	if err := svc.SeedDefaults(ctx); err == nil || !strings.Contains(err.Error(), "seed template") {
		t.Fatalf("want seed template error, got %v", err)
	}
	delete(dir.errs, "CreateTemplateIfAbsent")

	dir.errs["CreateAgentUser"] = errAgentCov
	if err := svc.SeedDefaults(ctx); err == nil || !strings.Contains(err.Error(), "seed agent user") {
		t.Fatalf("want seed agent user error, got %v", err)
	}
}

// A design template still on the old default prompt (Chrome only at the
// macOS app path) moves to the current one at boot; an edited prompt stays,
// and a failure to check or save never stops the boot.
func TestAgentCovSeedUpgradesUneditedPrompt(t *testing.T) {
	ctx := context.Background()
	svc, dir, _ := agentCovNewSvc()
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	setPersona := func(text string) {
		t.Helper()
		tpl, _ := dir.GetTemplate(ctx, AgentSlugDesign)
		tpl.Persona = text
		if err := dir.PutTemplate(ctx, tpl); err != nil {
			t.Fatal(err)
		}
	}
	persona := func() string {
		t.Helper()
		tpl, _ := dir.GetTemplate(ctx, AgentSlugDesign)
		return tpl.Persona
	}

	setPersona(oldDesignPersona())
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if persona() != designPersona {
		t.Fatal("unedited old prompt was not upgraded")
	}

	setPersona(oldDesignPersona() + " Our buttons are square.")
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if persona() == designPersona {
		t.Fatal("an edited prompt was overwritten")
	}

	setPersona(oldDesignPersona())
	dir.errs["PutTemplate"] = errAgentCov
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatalf("a failed upgrade stopped the boot: %v", err)
	}
	delete(dir.errs, "PutTemplate")
	dir.errs["GetTemplate"] = errAgentCov
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatalf("a failed check stopped the boot: %v", err)
	}
	delete(dir.errs, "GetTemplate")
	if persona() == designPersona {
		t.Fatal("upgraded despite the failures")
	}
}

// oldDesignPersona is the design prompt as it was seeded before Chrome was
// looked up on the computer: the current one with the old render sentence.
func oldDesignPersona() string {
	return strings.Replace(designPersona, newRenderSentence, oldRenderSentence, 1)
}

const oldRenderSentence = "then runs " +
	"\"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome\" --headless=new --hide-scrollbars " +
	"--window-size=1440,900 --screenshot=<abs>.png file://<abs draft> (390,844 for mobile; taller if the screen is " +
	"longer). The draft is only your drawing board — never posted, attached or mentioned. Read the PNG once; only a " +
	"real mistake earns another command. If Chrome is missing, say you can't render a mockup on this computer and " +
	"stop."

const newRenderSentence = "then renders it with this computer's Chrome. " +
	"Find it in the same script with shutil.which, the first of chrome-headless-shell, chromium, " +
	"chromium-browser, google-chrome, google-chrome-stable; else \"/Applications/Google " +
	"Chrome.app/Contents/MacOS/Google Chrome\" when that file exists. Run it as <chrome> --headless=new " +
	"--hide-scrollbars --window-size=1440,900 --screenshot=<abs>.png file://<abs draft> (390,844 for mobile; " +
	"taller if the screen is longer). The draft is only your drawing board — never posted, attached or mentioned. " +
	"Read the PNG once; only a real mistake earns another command. If none of them exists, say you can't render " +
	"a mockup on this computer and stop."

func TestAgentCovRetiredDesignPromptIsTheOldDefault(t *testing.T) {
	if !strings.Contains(designPersona, newRenderSentence) {
		t.Fatal("the render sentence changed; update the test")
	}
	sum := sha256.Sum256([]byte(oldDesignPersona()))
	if got := hex.EncodeToString(sum[:]); !slices.Contains(retiredPersonas[AgentSlugDesign], got) {
		t.Fatalf("old design prompt hash %s is not retired", got)
	}
}

// oldDevPersona is dev's prompt as origin/main seeded it before its GitLab
// work moved to git and glab: the current one without the GitLab sentence.
func oldDevPersona(t *testing.T) string {
	t.Helper()
	added := " " + devGitLabSentence
	if !strings.Contains(devPersona, added) {
		t.Fatal("the GitLab sentence moved; update the test")
	}
	lookup := "Look the product up first in your context under " + devProjectsHeading + ": it lists each product's " +
		"repos and marks (no access) the ones the requester may not have worked on (tell them so, don't look into " +
		"it); for a product not listed, ask"
	if !strings.Contains(devPersona, lookup) {
		t.Fatal("the projects lookup moved; update the test")
	}
	old := strings.Replace(devPersona, added, "", 1)
	if !strings.Contains(old, devVerifySentence) {
		t.Fatal("the verification sentence moved; update the test")
	}
	old = strings.Replace(old, devVerifySentence, "run the tests before claiming anything works", 1)
	return strings.Replace(old, lookup, "Known products are listed in your context under \"# Known coding projects\"; "+
		"for a product Ex hasn't seen, ask", 1)
}

// dev's earlier default is its prompt without the GitLab sentence. The hash is
// pinned here too, so a later edit elsewhere in the prompt cannot quietly make
// the derived old prompt (and with it this check) drift from what was seeded.
func TestAgentCovRetiredDevPromptIsTheOldDefault(t *testing.T) {
	const seeded = "74cb216db984fd85aa8f497fca503b1501e5608cbd623af8dc45f4897d52012f"
	sum := sha256.Sum256([]byte(oldDevPersona(t)))
	got := hex.EncodeToString(sum[:])
	if got != seeded {
		t.Fatalf("old dev prompt hash %s is not the seeded one; the prompt changed outside the GitLab sentence", got)
	}
	if !slices.Contains(retiredPersonas[AgentSlugDev], got) {
		t.Fatalf("old dev prompt hash %s is not retired", got)
	}
	cur := sha256.Sum256([]byte(devPersona))
	if slices.Contains(retiredPersonas[AgentSlugDev], hex.EncodeToString(cur[:])) {
		t.Fatal("the current dev prompt must not be retired")
	}
}

// The dev prompt's GitLab rules: checkouts are its own job, GitLab goes
// through git and glab as the requester (never a connector), the push waits
// for request_mr's sign-off, and the MRs are opened with glab and recorded.
func TestAgentCovDevPromptGitLabRules(t *testing.T) {
	for _, want := range []string{
		"Look the product up first in your context under \"# Projects (from CliffHub)\"",
		"check in proportion to the change", "none for a docs- or text-only change",
		"marks (no access) the ones the requester may not have worked on",
		"You set up the task's checkouts yourself",
		"git and the GitLab CLI (glab) on the requester's machine",
		"signed in as them",
		"never a connector",
		"Push only after request_mr says they signed off",
		"open the merge requests with glab",
		"record them with record_mrs",
	} {
		if !strings.Contains(devPersona, want) {
			t.Errorf("dev prompt lacks %q", want)
		}
	}
	if !strings.HasSuffix(devPersona, devGitLabSentence+" Be direct and concise.") {
		t.Error("the GitLab rules must sit right before the closing line")
	}
}

// An unedited dev agent still on the old default prompt moves to the new one
// at boot; one an admin edited keeps its text.
func TestAgentCovSeedUpgradesUneditedDevPrompt(t *testing.T) {
	ctx := context.Background()
	svc, dir, _ := agentCovNewSvc()
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	setPersona := func(text string) {
		t.Helper()
		tpl, _ := dir.GetTemplate(ctx, AgentSlugDev)
		tpl.Persona = text
		if err := dir.PutTemplate(ctx, tpl); err != nil {
			t.Fatal(err)
		}
	}
	persona := func() string {
		t.Helper()
		tpl, _ := dir.GetTemplate(ctx, AgentSlugDev)
		return tpl.Persona
	}

	setPersona(oldDevPersona(t))
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if persona() != devPersona {
		t.Fatal("unedited old dev prompt was not upgraded")
	}

	edited := oldDevPersona(t) + " Always push through the connector."
	setPersona(edited)
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if persona() != edited {
		t.Fatal("an edited dev prompt was overwritten")
	}
}

func TestAgentCovCreateAgent(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()

	bad := []CreateAgentInput{
		{Slug: "Bad Slug", Persona: "p"},                                                   // slug pattern
		{Slug: "zed", DisplayName: strings.Repeat("d", 65), Persona: "p"},                  // display too long
		{Slug: "zed", Persona: "   "},                                                      // persona required
		{Slug: "zed", Persona: strings.Repeat("p", 8*1024+1)},                              // persona too long
		{Slug: "zed", Persona: "p", Harness: "warp"},                                       // unknown harness
		{Slug: "zed", Persona: "p", Harness: model.HarnessBedrock, ExecutionMode: "weird"}, // bad exec mode
	}
	for i, in := range bad {
		if _, err := svc.CreateAgent(ctx, in); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("case %d: want ErrValidation, got %v", i, err)
		}
	}

	dir.errs["GetTemplate"] = errAgentCov
	if _, err := svc.CreateAgent(ctx, CreateAgentInput{Slug: "zed", Persona: "p"}); !errors.Is(err, errAgentCov) {
		t.Fatalf("want boom from GetTemplate, got %v", err)
	}
	delete(dir.errs, "GetTemplate")

	dir.errs["PutTemplate"] = errAgentCov
	if _, err := svc.CreateAgent(ctx, CreateAgentInput{Slug: "zed", Persona: "p"}); err == nil || !strings.Contains(err.Error(), "create template") {
		t.Fatalf("want create template error, got %v", err)
	}
	delete(dir.errs, "PutTemplate")

	dir.errs["CreateAgentUser"] = errAgentCov
	if _, err := svc.CreateAgent(ctx, CreateAgentInput{Slug: "zed", Persona: "p"}); err == nil || !strings.Contains(err.Error(), "create agent user") {
		t.Fatalf("want create agent user error, got %v", err)
	}
	delete(dir.errs, "CreateAgentUser")

	// The template row survived the failed user create above, so the agent is
	// HALF-CREATED: creating again finishes it instead of wedging the slug.
	if _, err := svc.CreateAgent(ctx, CreateAgentInput{Slug: " ZED ", Persona: "p"}); err != nil {
		t.Fatalf("half-created agent must converge, got %v", err)
	}
	// Fully built now → a real duplicate.
	users.users[AgentUserID("zed")] = &model.User{
		ID: AgentUserID("zed"), Kind: model.UserKindAgent,
		AgentConfig: &model.AgentConfig{TemplateSlug: "zed"},
	}
	if _, err := svc.CreateAgent(ctx, CreateAgentInput{Slug: "zed", Persona: "p"}); !errors.Is(err, service.ErrValidation) || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("want already exists, got %v", err)
	}

	// Bedrock happy path: default model + execution mode, display <- slug.
	tpl, err := svc.CreateAgent(ctx, CreateAgentInput{Slug: "br", Persona: " p ", Harness: model.HarnessBedrock})
	if err != nil {
		t.Fatalf("create bedrock: %v", err)
	}
	if tpl.Model != defaultAPIModel(model.HarnessBedrock) || tpl.ExecutionMode != model.ExecutionServer ||
		tpl.DisplayName != "br" || tpl.Persona != "p" || tpl.MaxConcurrentRuns != 1 {
		t.Fatalf("bedrock defaults wrong: %+v", tpl)
	}

	// CLI harness keeps its model and no execution mode; AlreadyExists from
	// CreateAgentUser is swallowed.
	dir.errs["CreateAgentUser"] = store.ErrAlreadyExists
	tpl2, err := svc.CreateAgent(ctx, CreateAgentInput{Slug: "cli", DisplayName: " Cli ", Persona: "p", Harness: model.HarnessClaude, Model: " m "})
	if err != nil {
		t.Fatalf("create cli: %v", err)
	}
	if tpl2.ExecutionMode != "" || tpl2.DisplayName != "Cli" || tpl2.Model != "m" {
		t.Fatalf("cli agent wrong: %+v", tpl2)
	}
}

func TestAgentCovRenameAgent(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, "gg")

	if _, err := svc.RenameAgent(ctx, "gg", "  "); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("want validation for empty name, got %v", err)
	}
	if _, err := svc.RenameAgent(ctx, "gg", strings.Repeat("n", 65)); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("want validation for long name, got %v", err)
	}
	if _, err := svc.RenameAgent(ctx, "nope", "New"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}

	dir.errs["PutTemplate"] = errAgentCov
	if _, err := svc.RenameAgent(ctx, "gg", "New"); err == nil || !strings.Contains(err.Error(), "rename template") {
		t.Fatalf("want rename template error, got %v", err)
	}
	delete(dir.errs, "PutTemplate")

	users.errUpdate = errAgentCov
	if _, err := svc.RenameAgent(ctx, " GG ", "New"); err == nil || !strings.Contains(err.Error(), "rename user") {
		t.Fatalf("want rename user error, got %v", err)
	}
	users.errUpdate = nil

	tpl, err := svc.RenameAgent(ctx, "gg", "Gigi")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if tpl.DisplayName != "Gigi" || users.users[AgentUserID("gg")].DisplayName != "Gigi" {
		t.Fatalf("rename not applied: %+v", tpl)
	}

	// Missing user row: template still renamed.
	delete(users.users, AgentUserID("gg"))
	if tpl, err = svc.RenameAgent(ctx, "gg", "Solo"); err != nil || tpl.DisplayName != "Solo" {
		t.Fatalf("rename without user row: %v %+v", err, tpl)
	}
}

func TestAgentCovSetAgentSkills(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, "gg")

	if _, err := svc.SetAgentSkills(ctx, "u1", "nope", nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	if _, err := svc.SetAgentSkills(ctx, "u1", "gg", []string{"ghost"}); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("want unknown skill, got %v", err)
	}

	ids := make([]string, 0, AgentSkillsMax+1)
	for i := 0; i <= AgentSkillsMax; i++ {
		id := fmt.Sprintf("sk-%d", i)
		if err := dir.fakeAgentDir.PutSkill(ctx, &model.Skill{ID: id, Name: id, Instructions: "i", CreatedBy: "u1"}); err != nil {
			t.Fatalf("put skill: %v", err)
		}
		ids = append(ids, id)
	}
	if _, err := svc.SetAgentSkills(ctx, "u1", "gg", ids); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("want too many skills, got %v", err)
	}

	dir.errs["PutTemplate"] = errAgentCov
	if _, err := svc.SetAgentSkills(ctx, "u1", "gg", ids[:2]); err == nil || !strings.Contains(err.Error(), "set skills") {
		t.Fatalf("want set skills error, got %v", err)
	}
	delete(dir.errs, "PutTemplate")

	tpl, err := svc.SetAgentSkills(ctx, "u1", " GG", []string{" sk-0 ", "", "sk-0", "sk-1"})
	if err != nil {
		t.Fatalf("set skills: %v", err)
	}
	if len(tpl.SkillIDs) != 2 || tpl.SkillIDs[0] != "sk-0" || tpl.SkillIDs[1] != "sk-1" {
		t.Fatalf("skills not deduped: %v", tpl.SkillIDs)
	}
}

func TestAgentCovHelpers(t *testing.T) {
	if got := defaultAPIModel(model.HarnessBedrock); got == "" {
		t.Fatal("bedrock default model empty")
	}
	if got := defaultAPIModel(model.HarnessClaude); got != "" {
		t.Fatalf("non-API default model = %q", got)
	}

	if firstNonEmpty("", "x", "y") != "x" || firstNonEmpty("", "") != "" {
		t.Fatal("firstNonEmpty wrong")
	}

	def := model.DefaultAgentLimits()
	if got := mergeLimits(nil, model.AgentLimits{}); got != def {
		t.Fatalf("mergeLimits all-default = %+v", got)
	}
	got := mergeLimits(&model.AgentLimits{MaxTurns: 3, MaxTokens: 11}, model.AgentLimits{MaxWallClockSec: 42, MaxTokens: 7})
	if got.MaxTurns != 3 || got.MaxWallClockSec != 42 || got.MaxTokens != 11 || got.MaxPosts != def.MaxPosts {
		t.Fatalf("mergeLimits override = %+v", got)
	}
	if got := mergeLimits(nil, model.AgentLimits{MaxTokens: 7}); got.MaxTokens != 7 {
		t.Fatalf("mergeLimits template tokens = %+v", got)
	}

	rs := []*model.RunnerRegistration{{Harnesses: []model.RunnerHarness{{Name: model.HarnessClaude}}}}
	if !RunnerHasHarness(rs, model.HarnessClaude) || RunnerHasHarness(rs, model.HarnessCodex) {
		t.Fatal("RunnerHasHarness wrong")
	}
}

func TestAgentCovResolve(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, "gg")
	agent := users.users[AgentUserID("gg")]

	if _, err := svc.Resolve(ctx, &model.User{}, "u1"); err == nil {
		t.Fatal("want not-an-agent error")
	}

	dir.errs["GetTemplate"] = errAgentCov
	if _, err := svc.Resolve(ctx, agent, "u1"); !errors.Is(err, errAgentCov) {
		t.Fatalf("want template error, got %v", err)
	}
	delete(dir.errs, "GetTemplate")

	dir.errs["GetAgentPrefs"] = errAgentCov
	if _, err := svc.Resolve(ctx, agent, "u1"); !errors.Is(err, errAgentCov) {
		t.Fatalf("want prefs error, got %v", err)
	}
	delete(dir.errs, "GetAgentPrefs")

	// No prefs at all: inherit template, platform defaults fill the rest.
	res, err := svc.Resolve(ctx, agent, "u1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Harness != model.HarnessClaude || res.Model != defaultAgentModel ||
		res.FollowUpMins != model.DefaultFollowUpMins || res.MaxConcurrentRuns != 1 ||
		res.OfflinePolicy != model.OfflinePolicyReject || res.FollowUpMode != model.FollowUpOff {
		t.Fatalf("resolve defaults wrong: %+v", res)
	}

	// Harness re-pin without a model: the template's model must not leak.
	if err := dir.fakeAgentDir.PutAgentPrefs(ctx, &model.UserAgentPrefs{UserID: "u1", Slug: "gg", Harness: model.HarnessCodex}); err != nil {
		t.Fatal(err)
	}
	if res, err = svc.Resolve(ctx, agent, "u1"); err != nil || res.Model != "" || res.Harness != model.HarnessCodex {
		t.Fatalf("codex re-pin: %v %+v", err, res)
	}

	// Bedrock re-pin: default API model + resolved execution mode + overrides.
	if err := dir.fakeAgentDir.PutAgentPrefs(ctx, &model.UserAgentPrefs{
		UserID: "u1", Slug: "gg",
		Harness:       model.HarnessBedrock,
		ExecutionMode: model.ExecutionServer,
		Persona:       "mine",
		FollowUpMode:  model.FollowUpWindow,
		FollowUpMins:  25,
		Limits:        &model.AgentLimits{MaxTurns: 5},
	}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.Resolve(ctx, agent, "u1")
	if err != nil {
		t.Fatalf("resolve bedrock: %v", err)
	}
	if res.Model != defaultAPIModel(model.HarnessBedrock) || res.ExecutionMode != model.ExecutionServer ||
		res.Persona != "mine" || res.FollowUpMins != 25 || res.Limits.MaxTurns != 5 {
		t.Fatalf("bedrock resolve wrong: %+v", res)
	}

	// MaxConcurrentRuns floors at 1 when the template says 0.
	tpl0 := agentCovSeedAgent(t, dir, users, "zero")
	tpl0.MaxConcurrentRuns = 0
	if err := dir.fakeAgentDir.PutTemplate(ctx, tpl0); err != nil {
		t.Fatal(err)
	}
	if res, err = svc.Resolve(ctx, users.users[AgentUserID("zero")], "u1"); err != nil || res.MaxConcurrentRuns != 1 {
		t.Fatalf("concurrent floor: %v %+v", err, res)
	}
}

func TestAgentCovListAgents(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, "gg")

	dir.errs["ListTemplates"] = errAgentCov
	if _, err := svc.ListAgents(ctx); !errors.Is(err, errAgentCov) {
		t.Fatalf("want list templates error, got %v", err)
	}
	delete(dir.errs, "ListTemplates")

	users.errGet = errAgentCov
	if _, err := svc.ListAgents(ctx); !errors.Is(err, errAgentCov) {
		t.Fatalf("want user error, got %v", err)
	}
	users.errGet = nil

	// A template with no user row is skipped, not fatal.
	if err := dir.fakeAgentDir.PutTemplate(ctx, &model.AgentTemplate{Slug: "ghost", Harness: model.HarnessClaude}); err != nil {
		t.Fatal(err)
	}
	out, err := svc.ListAgents(ctx)
	if err != nil || len(out) != 1 || out[0].ID != AgentUserID("gg") {
		t.Fatalf("list agents: %v %+v", err, out)
	}

	if u, err := svc.GetAgentBySlug(ctx, "gg"); err != nil || u.ID != AgentUserID("gg") {
		t.Fatalf("get by slug: %v", err)
	}
	if _, err := svc.GetAgentBySlug(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestAgentCovUpdatePrefs(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, "gg")
	sp := func(s string) *string { return &s }
	ip := func(i int) *int { return &i }
	bp := func(b bool) *bool { return &b }

	if _, err := svc.UpdatePrefs(ctx, "u1", "nope", AgentPrefsPatch{}); err == nil || !strings.Contains(err.Error(), "unknown agent") {
		t.Fatalf("want unknown agent, got %v", err)
	}
	dir.errs["GetAgentPrefs"] = errAgentCov
	if _, err := svc.UpdatePrefs(ctx, "u1", "gg", AgentPrefsPatch{}); !errors.Is(err, errAgentCov) {
		t.Fatalf("want prefs load error, got %v", err)
	}
	delete(dir.errs, "GetAgentPrefs")

	bad := []AgentPrefsPatch{
		{Harness: sp("warp")},
		{ExecutionMode: sp("weird")},
		{OfflinePolicy: sp("maybe")},
		{FollowUpMode: sp("sometimes")},
		{AutoAllow: &[]string{"coffee"}},
		{FollowUpMins: ip(2000)},
	}
	for i, p := range bad {
		if _, err := svc.UpdatePrefs(ctx, "u1", "gg", p); err == nil {
			t.Fatalf("bad patch %d: want error", i)
		}
	}

	limits := model.AgentLimits{MaxTurns: 9}
	prefs, err := svc.UpdatePrefs(ctx, "u1", "gg", AgentPrefsPatch{
		Harness:       sp(model.HarnessBedrock),
		Model:         sp("m-1"),
		ExecutionMode: sp(model.ExecutionServer),
		Persona:       sp("mine"),
		Limits:        &limits,
		OfflinePolicy: sp(model.OfflinePolicyQueue),
		FollowUpMode:  sp(model.FollowUpAlways),
		FollowUpMins:  ip(30),
		FollowUpAsk:   bp(true),
		AutoAllow:     &[]string{" Read ", "read", "edit"},
	})
	if err != nil {
		t.Fatalf("update prefs: %v", err)
	}
	if prefs.Harness != model.HarnessBedrock || prefs.Model != "m-1" || prefs.ExecutionMode != model.ExecutionServer ||
		prefs.Persona != "mine" || prefs.Limits == nil || prefs.Limits.MaxTurns != 9 ||
		prefs.OfflinePolicy != model.OfflinePolicyQueue || prefs.FollowUpMode != model.FollowUpAlways ||
		prefs.FollowUpMins != 30 || !prefs.FollowUpAsk ||
		len(prefs.AutoAllow) != 2 || prefs.AutoAllow[0] != "read" || prefs.AutoAllow[1] != "edit" {
		t.Fatalf("prefs wrong: %+v", prefs)
	}

	// Zero limits clear the override; this pass loads the existing row.
	prefs, err = svc.UpdatePrefs(ctx, "u1", "gg", AgentPrefsPatch{Limits: &model.AgentLimits{}})
	if err != nil || prefs.Limits != nil {
		t.Fatalf("limits not cleared: %v %+v", err, prefs)
	}

	dir.errs["PutAgentPrefs"] = errAgentCov
	if _, err := svc.UpdatePrefs(ctx, "u1", "gg", AgentPrefsPatch{}); !errors.Is(err, errAgentCov) {
		t.Fatalf("want put error, got %v", err)
	}
}

func TestAgentCovGetPrefs(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, "gg")

	p, err := svc.GetPrefs(ctx, "u1", "gg")
	if err != nil || p.UserID != "u1" || p.Slug != "gg" || p.Harness != "" {
		t.Fatalf("zero prefs: %v %+v", err, p)
	}
	dir.errs["GetAgentPrefs"] = errAgentCov
	if _, err := svc.GetPrefs(ctx, "u1", "gg"); !errors.Is(err, errAgentCov) {
		t.Fatalf("want error, got %v", err)
	}
	delete(dir.errs, "GetAgentPrefs")
	if err := dir.fakeAgentDir.PutAgentPrefs(ctx, &model.UserAgentPrefs{UserID: "u1", Slug: "gg", Persona: "mine"}); err != nil {
		t.Fatal(err)
	}
	if p, err = svc.GetPrefs(ctx, "u1", "gg"); err != nil || p.Persona != "mine" {
		t.Fatalf("stored prefs: %v %+v", err, p)
	}
}

func TestAgentCovSkillsCRUD(t *testing.T) {
	ctx := context.Background()
	svc, dir, _ := agentCovNewSvc()
	sp := func(s string) *string { return &s }

	bad := [][3]string{
		{"  ", "d", "i"}, // name required
		{strings.Repeat("n", model.SkillNameMaxLen+1), "d", "i"},        // name too long
		{"n", strings.Repeat("d", model.SkillDescriptionMaxLen+1), "i"}, // description too long
		{"n", "d", "  "}, // instructions required
		{"n", "d", strings.Repeat("i", model.SkillInstructionsMaxLen+1)}, // instructions too long
	}
	for i, c := range bad {
		if _, err := svc.CreateSkill(ctx, "u1", true, c[0], c[1], c[2], ""); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("bad skill %d: want validation, got %v", i, err)
		}
	}

	dir.errs["PutSkill"] = errAgentCov
	if _, err := svc.CreateSkill(ctx, "u1", true, "n", "d", "i", ""); !errors.Is(err, errAgentCov) {
		t.Fatalf("want put error, got %v", err)
	}
	delete(dir.errs, "PutSkill")

	sk, err := svc.CreateSkill(ctx, "u1", true, " Deploy ", " d ", "steps", "")
	if err != nil || sk.Name != "Deploy" || sk.Description != "d" || sk.CreatedBy != "u1" || sk.Visibility != model.SkillVisibilityPrivate {
		t.Fatalf("create skill: %v %+v", err, sk)
	}

	if _, err := svc.UpdateSkill(ctx, "u1", false, "ghost", SkillPatch{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update: want not found, got %v", err)
	}
	if _, err := svc.UpdateSkill(ctx, "intruder", false, sk.ID, SkillPatch{}); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("update: want forbidden, got %v", err)
	}
	if _, err := svc.UpdateSkill(ctx, "u1", false, sk.ID, SkillPatch{Name: sp("  ")}); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("update: want validation, got %v", err)
	}
	dir.errs["PutSkill"] = errAgentCov
	if _, err := svc.UpdateSkill(ctx, "u1", false, sk.ID, SkillPatch{Name: sp("New")}); !errors.Is(err, errAgentCov) {
		t.Fatalf("update: want put error, got %v", err)
	}
	delete(dir.errs, "PutSkill")
	upd, err := svc.UpdateSkill(ctx, "u1", false, sk.ID, SkillPatch{Name: sp(" New "), Description: sp(" nd "), Instructions: sp("ni")})
	if err != nil || upd.Name != "New" || upd.Description != "nd" || upd.Instructions != "ni" {
		t.Fatalf("update skill: %v %+v", err, upd)
	}

	if got, err := svc.GetSkill(ctx, sk.ID); err != nil || got.Name != "New" {
		t.Fatalf("get skill: %v", err)
	}
	if all, err := svc.ListSkills(ctx, "u1"); err != nil || len(all) != 1 {
		t.Fatalf("list skills: %v (%d)", err, len(all))
	}

	if err := svc.DeleteSkill(ctx, "u1", false, "ghost"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete: want not found, got %v", err)
	}
	if err := svc.DeleteSkill(ctx, "intruder", false, sk.ID); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("delete: want forbidden, got %v", err)
	}
	if err := svc.DeleteSkill(ctx, "u1", false, sk.ID); err != nil {
		t.Fatalf("delete skill: %v", err)
	}
	if _, err := svc.GetSkill(ctx, sk.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("skill not deleted: %v", err)
	}
}

func TestAgentCovMemory(t *testing.T) {
	ctx := context.Background()
	svc, dir, _ := agentCovNewSvc()

	if got, err := svc.GetMemory(ctx, "u1", "a1"); err != nil || got != "" {
		t.Fatalf("unset memory: %v %q", err, got)
	}
	dir.errs["GetAgentMemory"] = errAgentCov
	if _, err := svc.GetMemory(ctx, "u1", "a1"); !errors.Is(err, errAgentCov) {
		t.Fatalf("want memory error, got %v", err)
	}
	delete(dir.errs, "GetAgentMemory")

	if err := svc.UpdateMemory(ctx, "u1", "a1", strings.Repeat("m", model.AgentMemoryMaxBytes+1)); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("want too big, got %v", err)
	}
	if err := svc.UpdateMemory(ctx, "u1", "a1", "remember this"); err != nil {
		t.Fatalf("update memory: %v", err)
	}
	if got, err := svc.GetMemory(ctx, "u1", "a1"); err != nil || got != "remember this" {
		t.Fatalf("get memory: %v %q", err, got)
	}
}

func TestAgentCovCreateSubscription(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, "gg")

	if _, err := svc.CreateSubscription(ctx, "u1", "nope", "ch1", "channel", nil, 0, WatchInput{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	if _, err := svc.CreateSubscription(ctx, "u1", "gg", "ch1", "channel", nil, 0, WatchInput{ActionMode: "bogus"}); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("want invalid mode, got %v", err)
	}
	dir.errs["PutAgentSubscription"] = errAgentCov
	if _, err := svc.CreateSubscription(ctx, "u1", "gg", "ch1", "channel", nil, 0, WatchInput{}); !errors.Is(err, errAgentCov) {
		t.Fatalf("want put error, got %v", err)
	}
	delete(dir.errs, "PutAgentSubscription")

	kws := []string{" Budget ", "", strings.Repeat("k", 65)}
	for i := 0; i < 12; i++ {
		kws = append(kws, fmt.Sprintf("kw%d", i))
	}
	sub, err := svc.CreateSubscription(ctx, "u1", "gg", "ch1", "channel", kws, 5, WatchInput{
		ThreadRootID: " t1 ",
		Instruction:  "  " + strings.Repeat("x", 4500),
	})
	if err != nil {
		t.Fatalf("create sub: %v", err)
	}
	if sub.AgentID != AgentUserID("gg") || sub.CreatorID != "u1" ||
		len(sub.Keywords) != 10 || sub.Keywords[0] != "budget" ||
		sub.HeartbeatMins != 15 || len(sub.Instruction) != 4000 ||
		sub.ActionMode != model.WatchActionNotify || sub.ThreadRootID != "t1" {
		t.Fatalf("sub wrong: %+v", sub)
	}

	sub2, err := svc.CreateSubscription(ctx, "u1", "gg", "ch1", "channel", nil, -3, WatchInput{ActionMode: model.WatchActionReply})
	if err != nil || sub2.HeartbeatMins != 0 || sub2.ActionMode != model.WatchActionReply {
		t.Fatalf("negative heartbeat: %v %+v", err, sub2)
	}
}

func TestAgentCovListSubscriptions(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, "gg")
	agentID := AgentUserID("gg")

	if _, err := svc.ListSubscriptionsFor(ctx, "u1", "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	dir.errs["ListAllSubscriptions"] = errAgentCov
	if _, err := svc.ListSubscriptionsFor(ctx, "u1", "gg"); !errors.Is(err, errAgentCov) {
		t.Fatalf("want list error, got %v", err)
	}
	delete(dir.errs, "ListAllSubscriptions")

	for _, sub := range []*model.AgentSubscription{
		{ID: "s1", AgentID: agentID, CreatorID: "u1", ParentID: "ch1"},
		{ID: "s2", AgentID: agentID, CreatorID: "u2", ParentID: "ch1"},
		{ID: "s3", AgentID: "other-agent", CreatorID: "u1", ParentID: "ch2"},
	} {
		if err := dir.fakeAgentDir.PutAgentSubscription(ctx, sub); err != nil {
			t.Fatal(err)
		}
	}
	out, err := svc.ListSubscriptionsFor(ctx, "u1", "gg")
	if err != nil || len(out) != 1 || out[0].ID != "s1" {
		t.Fatalf("list for: %v %+v", err, out)
	}

	dir.errs["ListSubscriptionsByParent"] = errAgentCov
	if _, err := svc.ListWatchersInParent(ctx, "u1", "ch1"); !errors.Is(err, errAgentCov) {
		t.Fatalf("want watchers error, got %v", err)
	}
	delete(dir.errs, "ListSubscriptionsByParent")
	got, err := svc.ListWatchersInParent(ctx, "u1", "ch1")
	if err != nil || len(got) != 1 || got[0].ID != "s1" {
		t.Fatalf("watchers: %v %+v", err, got)
	}
}

func TestAgentCovUpdateDeleteSubscription(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, "gg")

	for id, creator := range map[string]string{"s1": "u1", "s2": "u2"} {
		if err := dir.fakeAgentDir.PutAgentSubscription(ctx, &model.AgentSubscription{
			ID: id, AgentID: AgentUserID("gg"), CreatorID: creator, ParentID: "ch1", ActionMode: model.WatchActionNotify,
		}); err != nil {
			t.Fatal(err)
		}
	}

	dir.errs["ListSubscriptionsByParent"] = errAgentCov
	if _, err := svc.UpdateSubscription(ctx, "u1", "ch1", "s1", WatchInput{}); !errors.Is(err, errAgentCov) {
		t.Fatalf("update: want list error, got %v", err)
	}
	if err := svc.DeleteSubscription(ctx, "u1", "ch1", "s1"); !errors.Is(err, errAgentCov) {
		t.Fatalf("delete: want list error, got %v", err)
	}
	delete(dir.errs, "ListSubscriptionsByParent")

	if _, err := svc.UpdateSubscription(ctx, "u1", "ch1", "s2", WatchInput{}); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("update: want forbidden, got %v", err)
	}
	if _, err := svc.UpdateSubscription(ctx, "u1", "ch1", "s1", WatchInput{ActionMode: "bogus"}); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("update: want invalid mode, got %v", err)
	}
	dir.errs["PutAgentSubscription"] = errAgentCov
	if _, err := svc.UpdateSubscription(ctx, "u1", "ch1", "s1", WatchInput{Instruction: "x"}); !errors.Is(err, errAgentCov) {
		t.Fatalf("update: want put error, got %v", err)
	}
	delete(dir.errs, "PutAgentSubscription")
	sub, err := svc.UpdateSubscription(ctx, "u1", "ch1", "s1", WatchInput{Instruction: "  watch budget  ", ActionMode: model.WatchActionDraft})
	if err != nil || sub.Instruction != "watch budget" || sub.ActionMode != model.WatchActionDraft {
		t.Fatalf("update sub: %v %+v", err, sub)
	}
	if _, err := svc.UpdateSubscription(ctx, "u1", "ch1", "ghost", WatchInput{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update: want not found, got %v", err)
	}

	if err := svc.DeleteSubscription(ctx, "u1", "ch1", "s2"); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("delete: want forbidden, got %v", err)
	}
	if err := svc.DeleteSubscription(ctx, "u1", "ch1", "ghost"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete: want not found, got %v", err)
	}
	if err := svc.DeleteSubscription(ctx, "u1", "ch1", "s1"); err != nil {
		t.Fatalf("delete sub: %v", err)
	}
	if got, _ := dir.fakeAgentDir.ListSubscriptionsByParent(ctx, "ch1"); len(got) != 1 {
		t.Fatalf("sub not deleted: %+v", got)
	}
}

func TestAgentCovLiveRunners(t *testing.T) {
	ctx := context.Background()
	svc, dir, _ := agentCovNewSvc()

	dir.errs["ListRunners"] = errAgentCov
	if _, err := svc.LiveRunners(ctx, "u1"); !errors.Is(err, errAgentCov) {
		t.Fatalf("want list error, got %v", err)
	}
	delete(dir.errs, "ListRunners")

	now := time.Now()
	if err := dir.PutRunner(ctx, &model.RunnerRegistration{RunnerID: "r-live", OwnerID: "u1", LeaseExpiresAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := dir.PutRunner(ctx, &model.RunnerRegistration{RunnerID: "r-dead", OwnerID: "u1", LeaseExpiresAt: now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	live, err := svc.LiveRunners(ctx, "u1")
	if err != nil || len(live) != 1 || live[0].RunnerID != "r-live" {
		t.Fatalf("live runners: %v %+v", err, live)
	}
}

// Visibility + ownership: private-by-default, published sharing, caller-scoped
// listing, GetVisibleSkill's not-found-for-others'-private, and the store-error
// arms on the visibility-aware read paths.
func TestAgentCovSkillVisibility(t *testing.T) {
	ctx := context.Background()
	svc, dir, _ := agentCovNewSvc()
	sp := func(s string) *string { return &s }

	// normalizeVisibility via CreateSkill: blank → private, explicit published,
	// unknown → rejected.
	priv, err := svc.CreateSkill(ctx, "owner", true, "Priv", "d", "i", "")
	if err != nil || priv.Visibility != model.SkillVisibilityPrivate {
		t.Fatalf("blank visibility must default to private: %v %+v", err, priv)
	}
	pub, err := svc.CreateSkill(ctx, "owner", true, "Pub", "d", "i", model.SkillVisibilityPublished)
	if err != nil || pub.Visibility != model.SkillVisibilityPublished {
		t.Fatalf("published create: %v %+v", err, pub)
	}
	if _, err := svc.CreateSkill(ctx, "owner", true, "Bad", "d", "i", "sometimes"); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("unknown visibility must be rejected, got %v", err)
	}

	// A legacy row (no Visibility) counts as published for everyone.
	if err := dir.fakeAgentDir.PutSkill(ctx, &model.Skill{ID: "legacy", Name: "Legacy", Instructions: "i", CreatedBy: "someone"}); err != nil {
		t.Fatalf("seed legacy: %v", err)
	}

	// The owner sees all three; a stranger sees only the two published ones.
	if own, err := svc.ListSkills(ctx, "owner"); err != nil || len(own) != 3 {
		t.Fatalf("owner should see 3, got %d (%v)", len(own), err)
	}
	strangerIdx, err := svc.ListSkillIndex(ctx, "stranger")
	if err != nil {
		t.Fatalf("stranger index: %v", err)
	}
	if len(strangerIdx) != 2 {
		t.Fatalf("stranger should see 2 published, got %d", len(strangerIdx))
	}
	for _, sk := range strangerIdx {
		if sk.ID == priv.ID {
			t.Fatal("stranger must not see the owner's private skill")
		}
	}

	// GetVisibleSkill: owner reads own private; stranger gets not-found for it
	// but reads a published one.
	if _, err := svc.GetVisibleSkill(ctx, "owner", priv.ID); err != nil {
		t.Fatalf("owner should read own private skill: %v", err)
	}
	if _, err := svc.GetVisibleSkill(ctx, "stranger", priv.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stranger must get not-found for a private skill, got %v", err)
	}
	if _, err := svc.GetVisibleSkill(ctx, "stranger", pub.ID); err != nil {
		t.Fatalf("stranger should read a published skill: %v", err)
	}

	// UpdateSkill visibility patch: publish (an admin act), then reject a
	// bogus value.
	if upd, err := svc.UpdateSkill(ctx, "owner", true, priv.ID, SkillPatch{Visibility: sp(model.SkillVisibilityPublished)}); err != nil || upd.Visibility != model.SkillVisibilityPublished {
		t.Fatalf("publish via patch: %v %+v", err, upd)
	}
	if _, err := svc.UpdateSkill(ctx, "owner", false, priv.ID, SkillPatch{Visibility: sp("bogus")}); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("bogus visibility patch must be rejected, got %v", err)
	}

	// Store-error arms on the visibility-aware read paths.
	dir.errs["GetSkill"] = errAgentCov
	if _, err := svc.GetVisibleSkill(ctx, "owner", pub.ID); !errors.Is(err, errAgentCov) {
		t.Fatalf("GetVisibleSkill store error: %v", err)
	}
	delete(dir.errs, "GetSkill")
	dir.errs["ListSkills"] = errAgentCov
	if _, err := svc.ListSkills(ctx, "owner"); !errors.Is(err, errAgentCov) {
		t.Fatalf("ListSkills store error: %v", err)
	}
	delete(dir.errs, "ListSkills")
	dir.errs["ListSkillIndex"] = errAgentCov
	if _, err := svc.ListSkillIndex(ctx, "owner"); !errors.Is(err, errAgentCov) {
		t.Fatalf("ListSkillIndex store error: %v", err)
	}
	delete(dir.errs, "ListSkillIndex")
}

// agentCovIndexer records what reached the search index.
type agentCovIndexer struct {
	indexed map[string]*model.User
	err     error
}

func (i *agentCovIndexer) IndexUser(_ context.Context, u *model.User) error {
	if i.err != nil {
		return i.err
	}
	if i.indexed == nil {
		i.indexed = map[string]*model.User{}
	}
	cp := *u
	i.indexed[u.ID] = &cp
	return nil
}

func (i *agentCovIndexer) DeleteUser(_ context.Context, _ string) error { return nil }

// agentCovLinkedUsers models production, where CreateAgentUser writes into the
// very table GetUser reads back. The base fixture keeps the agent store and
// the user store as two unconnected maps, which no deployment does.
type agentCovLinkedUsers struct {
	*agentCovUsers
	dir *agentCovDir
}

func (f *agentCovLinkedUsers) GetUser(ctx context.Context, id string) (*model.User, error) {
	// Qualified on purpose: a bare f.GetUser would recurse into this method.
	u, err := f.agentCovUsers.GetUser(ctx, id)
	if err == nil || f.errGet != nil {
		return u, err
	}
	f.dir.mu.Lock()
	defer f.dir.mu.Unlock()
	stored, ok := f.dir.agents[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	cp := *stored
	return &cp, nil
}

func agentCovNewLinkedSvc() (*AgentService, *agentCovDir, *agentCovUsers, *agentCovIndexer) {
	dir := agentCovNewDir()
	users := &agentCovUsers{users: map[string]*model.User{}}
	idx := &agentCovIndexer{}
	svc := NewAgentService(dir, &agentCovLinkedUsers{agentCovUsers: users, dir: dir})
	svc.SetIndexer(idx)
	return svc, dir, users, idx
}

// Agent users are written through the agent store, never UserService, so
// nothing else ever put them in the index. Unindexed they cannot be found in
// user search — which is how the DM composer resolves recipients — leaving an
// agent un-DM-able on any deployment whose search is index-backed.
func TestAgentService_SeedDefaults_IndexesAgentUsers(t *testing.T) {
	ctx := context.Background()
	svc, _, _, idx := agentCovNewLinkedSvc()

	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatalf("SeedDefaults: %v", err)
	}
	for _, slug := range []string{AgentSlugGG, AgentSlugQib, AgentSlugDev} {
		if idx.indexed[AgentUserID(slug)] == nil {
			t.Fatalf("agent %s never reached the index", slug)
		}
	}

	// Second boot: the rows exist, so CreateAgentUser reports ErrAlreadyExists.
	// Indexing must still happen — otherwise agents seeded before this shipped
	// stay invisible forever, with no way to repair short of a manual reindex.
	idx.indexed = nil
	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatalf("SeedDefaults (second boot): %v", err)
	}
	if idx.indexed[AgentUserID(AgentSlugGG)] == nil {
		t.Fatal("re-boot did not re-index an already-existing agent user")
	}
}

// The stored row wins over the struct SeedDefaults just built, so an admin
// rename is not silently reverted in the index by the next restart.
func TestAgentService_IndexAgentUser_UsesStoredRecord(t *testing.T) {
	ctx := context.Background()
	svc, dir, users, idx := agentCovNewLinkedSvc()
	agentCovSeedAgent(t, dir, users, AgentSlugGG)

	id := AgentUserID(AgentSlugGG)
	users.users[id].DisplayName = "Renamed By Admin"

	if err := svc.SeedDefaults(ctx); err != nil {
		t.Fatalf("SeedDefaults: %v", err)
	}
	if got := idx.indexed[id]; got == nil || got.DisplayName != "Renamed By Admin" {
		t.Fatalf("indexed the constructed struct instead of the stored row: %+v", got)
	}
}

func TestAgentService_IndexAgentUser_Degrades(t *testing.T) {
	ctx := context.Background()

	// No indexer: deployments without a search client answer user search by
	// linear scan and need no index at all. Must not panic.
	bare, _, _ := agentCovNewSvc()
	bare.indexAgentUser(ctx, AgentUserID(AgentSlugGG))

	svc, dir, users, idx := agentCovNewLinkedSvc()
	agentCovSeedAgent(t, dir, users, AgentSlugGG)
	id := AgentUserID(AgentSlugGG)

	// Lookup failure: indexing is best-effort and must not break seeding.
	users.errGet = errAgentCov
	svc.indexAgentUser(ctx, id)
	if len(idx.indexed) != 0 {
		t.Fatal("indexed despite a failed lookup")
	}
	users.errGet = nil

	// A row that is not there at all.
	svc.indexAgentUser(ctx, AgentUserID("nope"))
	if len(idx.indexed) != 0 {
		t.Fatal("indexed a user that does not exist")
	}

	// Indexer failure is logged and swallowed, not propagated.
	idx.err = errAgentCov
	svc.indexAgentUser(ctx, id)
	if len(idx.indexed) != 0 {
		t.Fatal("recorded an index write that failed")
	}
}

func TestAgentService_CreateAgent_IndexesAgentUser(t *testing.T) {
	ctx := context.Background()
	svc, _, _, idx := agentCovNewLinkedSvc()

	if _, err := svc.CreateAgent(ctx, CreateAgentInput{
		Slug:        "ops",
		DisplayName: "ops",
		Persona:     "ops persona",
	}); err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	if idx.indexed[AgentUserID("ops")] == nil {
		t.Fatal("a newly created agent must be findable in user search")
	}
}

// agentCovRoster is a paging user lister; pageSize forces the walk to cross
// pages so the cursor loop is exercised rather than assumed.
type agentCovRoster struct {
	users    []*model.User
	pageSize int
	err      error
}

func (r *agentCovRoster) ListUsers(_ context.Context, _ int, cursor string) ([]*model.User, string, error) {
	if r.err != nil {
		return nil, "", r.err
	}
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil {
			return nil, "", fmt.Errorf("roster fake: bad cursor %q: %w", cursor, err)
		}
		start = n
	}
	end := start + r.pageSize
	if end > len(r.users) {
		end = len(r.users)
	}
	next := ""
	if end < len(r.users) {
		next = fmt.Sprintf("%d", end)
	}
	return r.users[start:end], next, nil
}

func agentCovOverrideFixture(t *testing.T) (*AgentService, *agentCovDir, *agentCovUsers, *agentCovRoster) {
	t.Helper()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, AgentSlugGG)
	roster := &agentCovRoster{pageSize: 2}
	for _, id := range []string{"u1", "u2", "u3", "u4"} {
		roster.users = append(roster.users, &model.User{ID: id, DisplayName: id})
	}
	// An agent user in the roster must be skipped: agents never invoke, so
	// they never hold prefs, and counting one would inflate the figure an
	// admin is shown.
	roster.users = append(roster.users, &model.User{
		ID: AgentUserID(AgentSlugGG), Kind: model.UserKindAgent,
		AgentConfig: &model.AgentConfig{TemplateSlug: AgentSlugGG},
	})
	svc.SetUserLister(roster)
	return svc, dir, users, roster
}

func TestAgentService_CountAndResetOverrides(t *testing.T) {
	ctx := context.Background()
	svc, dir, _, _ := agentCovOverrideFixture(t)

	// Nobody has customized anything yet.
	if n, err := svc.CountAgentOverrides(ctx, AgentSlugGG); err != nil || n != 0 {
		t.Fatalf("empty count: %d (%v)", n, err)
	}

	for _, id := range []string{"u1", "u3"} {
		if err := dir.PutAgentPrefs(ctx, &model.UserAgentPrefs{
			UserID: id, Slug: AgentSlugGG, Harness: model.HarnessBedrock,
		}); err != nil {
			t.Fatalf("seed prefs: %v", err)
		}
	}
	// Slug casing/padding must not change the answer — it comes off a URL.
	if n, err := svc.CountAgentOverrides(ctx, "  GG  "); err != nil || n != 2 {
		t.Fatalf("count: %d (%v)", n, err)
	}

	cleared, err := svc.ResetAgentOverrides(ctx, AgentSlugGG)
	if err != nil || cleared != 2 {
		t.Fatalf("reset: %d (%v)", cleared, err)
	}
	if n, err := svc.CountAgentOverrides(ctx, AgentSlugGG); err != nil || n != 0 {
		t.Fatalf("after reset: %d (%v)", n, err)
	}
	// Resetting again is a no-op, not an error: an admin double-clicking must
	// not see a failure.
	if n, err := svc.ResetAgentOverrides(ctx, AgentSlugGG); err != nil || n != 0 {
		t.Fatalf("second reset: %d (%v)", n, err)
	}
}

func TestAgentService_Overrides_Failures(t *testing.T) {
	ctx := context.Background()

	// No lister wired (a deployment that never called SetUserLister).
	bare, dirB, usersB := agentCovNewSvc()
	agentCovSeedAgent(t, dirB, usersB, AgentSlugGG)
	if _, err := bare.CountAgentOverrides(ctx, AgentSlugGG); !errors.Is(err, service.ErrValidation) {
		t.Fatalf("no lister: %v", err)
	}

	svc, dir, _, roster := agentCovOverrideFixture(t)

	// An unknown slug must fail, never report a confident zero.
	if _, err := svc.CountAgentOverrides(ctx, "nosuchagent"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown slug: %v", err)
	}

	// Roster read failure.
	roster.err = errAgentCov
	if _, err := svc.CountAgentOverrides(ctx, AgentSlugGG); !errors.Is(err, errAgentCov) {
		t.Fatalf("roster error: %v", err)
	}
	roster.err = nil

	// A prefs read that fails for a reason other than "absent" must surface.
	dir.errs["GetAgentPrefs"] = errAgentCov
	if _, err := svc.CountAgentOverrides(ctx, AgentSlugGG); !errors.Is(err, errAgentCov) {
		t.Fatalf("prefs error: %v", err)
	}
	delete(dir.errs, "GetAgentPrefs")

	// A delete that fails stops the walk and reports.
	if err := dir.PutAgentPrefs(ctx, &model.UserAgentPrefs{UserID: "u1", Slug: AgentSlugGG}); err != nil {
		t.Fatalf("seed prefs: %v", err)
	}
	dir.errs["DeleteAgentPrefs"] = errAgentCov
	if _, err := svc.ResetAgentOverrides(ctx, AgentSlugGG); !errors.Is(err, errAgentCov) {
		t.Fatalf("delete error: %v", err)
	}
	delete(dir.errs, "DeleteAgentPrefs")
}

// An admin may repair or remove a skill someone else published — a bad skill
// is workspace-visible, so waiting for its author is not a remedy.
func TestAgentService_SkillAdminOverride(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := agentCovNewSvc()

	sp := func(s string) *string { return &s }
	sk, err := svc.CreateSkill(ctx, "author", true, "s", "d", "i", model.SkillVisibilityPublished)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Still refused for an ordinary non-author.
	if _, err := svc.UpdateSkill(ctx, "stranger", false, sk.ID, SkillPatch{Name: sp("x")}); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("non-author update: %v", err)
	}
	upd, err := svc.UpdateSkill(ctx, "admin", true, sk.ID, SkillPatch{Name: sp("fixed")})
	if err != nil || upd.Name != "fixed" {
		t.Fatalf("admin update: %+v (%v)", upd, err)
	}
	if err := svc.DeleteSkill(ctx, "stranger", false, sk.ID); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("non-author delete: %v", err)
	}
	if err := svc.DeleteSkill(ctx, "admin", true, sk.ID); err != nil {
		t.Fatalf("admin delete: %v", err)
	}
}

func TestAgentService_SetAgentPersona(t *testing.T) {
	ctx := context.Background()
	svc, dir, users := agentCovNewSvc()
	agentCovSeedAgent(t, dir, users, AgentSlugGG)

	// Blank is refused rather than clearing: Resolve falls back to the
	// template persona, so emptying it leaves everyone without an override
	// running with no instructions at all.
	for _, blank := range []string{"", "   ", "\n\t "} {
		if _, err := svc.SetAgentPersona(ctx, AgentSlugGG, blank); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("blank %q: %v", blank, err)
		}
	}

	if _, err := svc.SetAgentPersona(ctx, "ghost", "hello"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown slug: %v", err)
	}

	// Trimmed, stored, and readable back through the same path the prompt
	// bundle uses.
	tpl, err := svc.SetAgentPersona(ctx, "  GG  ", "  Be brief.  ")
	if err != nil || tpl.Persona != "Be brief." {
		t.Fatalf("set: %+v (%v)", tpl, err)
	}
	got, err := svc.Template(ctx, AgentSlugGG)
	if err != nil || got.Persona != "Be brief." {
		t.Fatalf("read back: %+v (%v)", got, err)
	}

	dir.errs["PutTemplate"] = errAgentCov
	if _, err := svc.SetAgentPersona(ctx, AgentSlugGG, "x"); !errors.Is(err, errAgentCov) {
		t.Fatalf("store error: %v", err)
	}
	delete(dir.errs, "PutTemplate")
}
