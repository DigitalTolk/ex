package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/DigitalTolk/ex/internal/agents"
	"github.com/DigitalTolk/ex/internal/middleware"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
)

// maxClaimWait caps the claim long-poll well below the global 30s request
// timeout (plan-v2 §5 — do not go near it).
const maxClaimWait = 20 * time.Second

// maxClaimBatch caps how many runs one claim call may take. Each assignment
// mints a token and assembles a full context bundle, so this is real work per
// item; a runner executes them one at a time anyway.
const maxClaimBatch = 8

// AgentRunnerHandler serves the desktop runner's API. Every route sits
// behind AuthScope(runner): claims.UserID is the runner's OWNER.
type AgentRunnerHandler struct {
	agents *agents.AgentService
	orch   *agents.Orchestrator
}

// NewAgentRunnerHandler wires the handler.
func NewAgentRunnerHandler(agents *agents.AgentService, orch *agents.Orchestrator) *AgentRunnerHandler {
	return &AgentRunnerHandler{agents: agents, orch: orch}
}

type runnerRegisterBody struct {
	RunnerID  string                `json:"runnerID"`
	Host      string                `json:"host"`
	OS        string                `json:"os"`
	Version   string                `json:"version"`
	Harnesses []model.RunnerHarness `json:"harnesses"`
}

// registration is the row a register or heartbeat writes. The install it
// belongs to comes from the runner token (its jti), never from the body.
func (b *runnerRegisterBody) registration(r *http.Request) *model.RunnerRegistration {
	reg := &model.RunnerRegistration{
		RunnerID:  b.RunnerID,
		OwnerID:   middleware.UserIDFromContext(r.Context()),
		Host:      b.Host,
		OS:        b.OS,
		Version:   strings.TrimSpace(b.Version),
		Harnesses: b.Harnesses,
		CreatedAt: time.Now(),
	}
	if claims := middleware.ClaimsFromContext(r.Context()); claims != nil {
		reg.TokenID = claims.ID
	}
	return reg
}

// Register announces a runner. The shared agents (gg/qib) exist workspace-
// wide already — registering just makes them AVAILABLE to this user, since
// runs execute on the invoker's own machine.
// POST /api/v1/agent/runner/register
func (h *AgentRunnerHandler) Register(w http.ResponseWriter, r *http.Request) {
	var body runnerRegisterBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil || body.RunnerID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "runnerID required")
		return
	}
	if err := h.orch.RegisterRunner(r.Context(), body.registration(r)); err != nil {
		writeServiceError(w, r, err)
		return
	}
	agents, err := h.agents.ListAgents(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	views := make([]JSON, 0, len(agents))
	for _, a := range agents {
		views = append(views, JSON{"id": a.ID, "displayName": a.DisplayName, "slug": a.AgentConfig.TemplateSlug})
	}
	writeJSON(w, http.StatusOK, JSON{"runnerID": body.RunnerID, "agents": views, "leaseSec": 60})
}

type claimBody struct {
	RunnerID  string   `json:"runnerID"`
	Harnesses []string `json:"harnesses"`
	// Features the runner supports (model.RunnerFeature*); runs requiring
	// one it lacks stay queued for a runner that has it.
	Features []string `json:"features"`
	Max      int      `json:"max"`
	WaitSec  int      `json:"waitSec"`
}

// Claim long-polls for work. 200 with assignments, or 204 when the wait
// budget lapses empty.
// POST /api/v1/agent/runner/claim
func (h *AgentRunnerHandler) Claim(w http.ResponseWriter, r *http.Request) {
	ownerID := middleware.UserIDFromContext(r.Context())
	var body claimBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil || body.RunnerID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "runnerID required")
		return
	}
	wait := time.Duration(body.WaitSec) * time.Second
	if wait <= 0 || wait > maxClaimWait {
		wait = maxClaimWait
	}
	// Max is runner-supplied and was unbounded: one claim call could ask for
	// every queued run at once (each one a bundle build). Clamp it.
	if body.Max > maxClaimBatch {
		body.Max = maxClaimBatch
	}
	assignments, err := h.orch.ClaimWithFeatures(r.Context(), ownerID, body.RunnerID, body.Harnesses, body.Features, body.Max, wait)
	if err != nil {
		if errors.Is(err, r.Context().Err()) {
			return // client went away mid-poll
		}
		writeServiceError(w, r, err)
		return
	}
	if len(assignments) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"assignments": assignments})
}

type runnerEventsBody struct {
	RunnerID string                 `json:"runnerID"`
	Events   []agents.RunEventInput `json:"events"`
}

// Events ingests a runner batch for one run. The response tells the runner
// whether to abort (limit tripped / run closed).
// POST /api/v1/agent/runner/runs/{id}/events
func (h *AgentRunnerHandler) Events(w http.ResponseWriter, r *http.Request) {
	ownerID := middleware.UserIDFromContext(r.Context())
	var body runnerEventsBody
	if err := readAgentJSON(r, &body, eventBatchBodyBytes); err != nil || body.RunnerID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "runnerID required")
		return
	}
	// The AUTHENTICATED owner rides along: body.RunnerID alone is
	// unauthenticated input, so the orchestrator binds the run to this token's
	// user before touching it.
	abort, reason, err := h.orch.ReportEvents(r.Context(), ownerID, body.RunnerID, r.PathValue("id"), body.Events)
	if err != nil && !abort {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"abort": abort, "reason": reason})
}

type completeBody struct {
	RunnerID  string         `json:"runnerID"`
	FinalText string         `json:"finalText"`
	Usage     map[string]any `json:"usage"`
	// AttachmentIDs are files this run uploaded, to ride the final-answer post.
	AttachmentIDs []string `json:"attachmentIDs"`
}

// Complete finalizes a run.
// POST /api/v1/agent/runner/runs/{id}/complete
func (h *AgentRunnerHandler) Complete(w http.ResponseWriter, r *http.Request) {
	ownerID := middleware.UserIDFromContext(r.Context())
	var body completeBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil || body.RunnerID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "runnerID required")
		return
	}
	if err := h.orch.CompleteRun(r.Context(), ownerID, body.RunnerID, r.PathValue("id"), body.FinalText, body.Usage, body.AttachmentIDs...); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"ok": true})
}

type failBody struct {
	RunnerID string `json:"runnerID"`
	Reason   string `json:"reason"`
}

// Fail records a runner-side failure.
// POST /api/v1/agent/runner/runs/{id}/fail
func (h *AgentRunnerHandler) Fail(w http.ResponseWriter, r *http.Request) {
	ownerID := middleware.UserIDFromContext(r.Context())
	var body failBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil || body.RunnerID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "runnerID required")
		return
	}
	reason := body.Reason
	if reason == "" {
		reason = "runner_error"
	}
	if err := h.orch.FailRun(r.Context(), ownerID, body.RunnerID, r.PathValue("id"), reason); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"ok": true})
}

type heartbeatBody struct {
	runnerRegisterBody
	ActiveRunIDs []string `json:"activeRunIDs"`
}

// Heartbeat refreshes the runner + run leases; the response lists runs the
// runner must kill (terminal server-side).
// POST /api/v1/agent/runner/heartbeat
func (h *AgentRunnerHandler) Heartbeat(w http.ResponseWriter, r *http.Request) {
	var body heartbeatBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil || body.RunnerID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "runnerID required")
		return
	}
	kill, err := h.orch.Heartbeat(r.Context(), body.registration(r), body.ActiveRunIDs)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if kill == nil {
		kill = []string{} // nil marshals as JSON null, which breaks iteration client-side
	}
	writeJSON(w, http.StatusOK, JSON{"kill": kill})
}

// ---------------------------------------------------------------------------
// Run-tool API: what the local MCP server calls, authenticated by the
// run-scoped token (claims: UserID = invoker, ActorID = agent, RunID).
// ---------------------------------------------------------------------------

// AgentRunToolHandler serves MCP tool calls for live runs.
type AgentRunToolHandler struct {
	orch     *agents.Orchestrator
	messages *service.MessageService
	ctxSvc   *agents.ContextService
	agents   *agents.AgentService
	// workspace carries the Ex-wide tool dependencies (channels, DMs,
	// search); nil until SetWorkspace — the router only registers the
	// workspace routes when set.
	workspace *AgentWorkspaceDeps
	// attachments enables the run-scoped file endpoints and attachments on
	// posts; nil until SetAttachments.
	attachments *service.AttachmentService

	// baseURL is the workspace's public origin (BASE_URL), used to build
	// clickable message permalinks for the link_message tool. Empty disables
	// link building (the tool returns the raw ref instead).
	baseURL string

	// Post idempotency: (runID, key) → message ID. In-memory is honest for a
	// single-instance server. Bounded and FIFO-evicted: the map used to grow
	// one entry per idempotent post for the process's whole life, and the
	// "entries die with the run" comment described something no code did.
	mu       sync.Mutex
	posts    map[string]string
	postKeys []string
}

// maxPostIdempotencyKeys bounds the post-dedup map. A run posts at most
// MaxPosts times, so this covers hundreds of concurrent runs; the oldest
// entries fall off, and losing one only means a retried post is not deduped.
const maxPostIdempotencyKeys = 4096

// claimPost claims key for this request. ok is false when another request
// already holds it — then existing is that request's message id, or empty
// while its post is still in flight. Claiming and checking in one critical
// section is the point: the old code checked, released the lock, posted, then
// set, so two retries of the same post both passed the check and posted twice.
func (h *AgentRunToolHandler) claimPost(key string) (existing string, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if prev, held := h.posts[key]; held {
		return prev, false
	}
	h.posts[key] = ""
	h.postKeys = append(h.postKeys, key)
	for len(h.postKeys) > maxPostIdempotencyKeys {
		delete(h.posts, h.postKeys[0])
		h.postKeys = h.postKeys[1:]
	}
	return "", true
}

// forgetPost releases a claimed idempotency key after a failed post.
func (h *AgentRunToolHandler) forgetPost(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.posts, key)
	for i, k := range h.postKeys {
		if k == key {
			h.postKeys = append(h.postKeys[:i], h.postKeys[i+1:]...)
			break
		}
	}
}

// SetBaseURL wires the public origin used to build message permalinks.
func (h *AgentRunToolHandler) SetBaseURL(u string) { h.baseURL = strings.TrimRight(u, "/") }

// NewAgentRunToolHandler wires the handler.
func NewAgentRunToolHandler(orch *agents.Orchestrator, messages *service.MessageService, ctxSvc *agents.ContextService, agents *agents.AgentService) *AgentRunToolHandler {
	return &AgentRunToolHandler{orch: orch, messages: messages, ctxSvc: ctxSvc, agents: agents, posts: make(map[string]string)}
}

type postMessageBody struct {
	Body           string   `json:"body"`
	IdempotencyKey string   `json:"idempotencyKey"`
	AttachmentIDs  []string `json:"attachmentIDs"`
	// Blocks and Cards lay the post out like a rich webhook's blocks and
	// attachments (agent rules: service.IncomingWebhookService.AgentLayout).
	Blocks model.Blocks              `json:"blocks"`
	Cards  []model.MessageAttachment `json:"cards"`
}

// PostMessage posts into the run's thread as the agent, capped per run.
// POST /api/v1/agent/run/messages
func (h *AgentRunToolHandler) PostMessage(w http.ResponseWriter, r *http.Request) {
	run, claims := h.liveRun(w, r)
	if run == nil {
		return
	}
	var body postMessageBody
	if !readAgentPost(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Body) == "" && len(body.AttachmentIDs) == 0 && body.layout().Empty() {
		writeError(w, http.StatusBadRequest, "bad_request", "body required")
		return
	}
	if model.WatchModePostsPrivately(run.ActionMode) {
		writeError(w, http.StatusForbidden, "notify_only",
			"this watcher is "+run.ActionMode+"-only and can't post publicly — use notify_owner to message your creator")
		return
	}
	if run.Spend.Posts >= run.Limits.MaxPosts {
		writeError(w, http.StatusTooManyRequests, "post_cap", "per-run post cap reached")
		return
	}
	files, ok := h.runPostAttachments(w, r, claims, body.AttachmentIDs)
	if !ok {
		return
	}
	// Claim the idempotency key BEFORE posting, with a placeholder: a
	// concurrent retry then sees the claim instead of racing past an
	// already-released lock and posting a duplicate.
	idemKey := ""
	if body.IdempotencyKey != "" {
		idemKey = claims.RunID + "#" + body.IdempotencyKey
		if prev, ok := h.claimPost(idemKey); !ok {
			writeJSON(w, http.StatusOK, JSON{"messageID": prev, "deduped": true})
			return
		}
	}
	// Last, so a deduped retry or a capped post never spends an approval.
	if !h.replyApprovalOK(w, r, run) {
		if idemKey != "" {
			h.forgetPost(idemKey)
		}
		return
	}
	threadRoot := run.ThreadRootID
	if threadRoot == "" {
		threadRoot = run.MessageID
	}
	// Models write plain "@qib"; rewrite to real mention markup so it renders
	// as a chip AND can hand the turn to that agent (chain below).
	text := h.orch.LinkifyMentions(r.Context(), run, body.Body)
	msg, err := h.messages.SendAsAgentRunLayout(r.Context(), claims.ActorID, claims.UserID, run.ParentID, run.ParentType, text, threadRoot, claims.RunID, body.layout(), files...)
	if err != nil {
		if idemKey != "" {
			h.forgetPost(idemKey) // the post never happened; let a retry through
		}
		writeServiceError(w, r, toolRejection("post rejected", err, ""))
		return
	}
	if idemKey != "" {
		h.mu.Lock()
		h.posts[idemKey] = msg.ID
		h.mu.Unlock()
	}
	remaining, err := h.orch.RecordAgentPost(r.Context(), claims.RunID)
	if err != nil {
		remaining = 0
	}
	// Mention-gated agent-to-agent handoff: @mentions of OTHER agents in this
	// post start their turn (bounded by round cap + per-thread dedup).
	h.orch.ChainFromAgentPost(r.Context(), run, msg)
	writeJSON(w, http.StatusOK, JSON{"messageID": msg.ID, "remainingPosts": remaining})
}

type updateMessageBody struct {
	Body   string                    `json:"body"`
	Blocks model.Blocks              `json:"blocks"`
	Cards  []model.MessageAttachment `json:"cards"`
	// ChannelID or UserID name where the message is when it isn't in the
	// run's own conversation: a channel ([ch:<id>]) or the DM with a person
	// ([u:<id>]; the agent's own id for a notify_owner message).
	ChannelID string `json:"channelID"`
	UserID    string `json:"userID"`
}

// UpdateMessage replaces the text and layout of one of the agent's own posts
// for this invoker, live for everyone (a status card that fills in). Spends
// no post: it is the same message.
// PATCH /api/v1/agent/run/messages/{id}
func (h *AgentRunToolHandler) UpdateMessage(w http.ResponseWriter, r *http.Request) {
	run, claims := h.liveRun(w, r)
	if run == nil {
		return
	}
	var body updateMessageBody
	if !readAgentPost(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Body) == "" && len(body.Blocks) == 0 && len(body.Cards) == 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "body, blocks or cards required")
		return
	}
	layout := service.AgentLayout{Blocks: body.Blocks, Cards: body.Cards}
	msgID := threadRef(r.PathValue("id"))
	parentID, parentType := run.ParentID, run.ParentType
	switch {
	case body.ChannelID != "":
		parentID, parentType = trimMarker(body.ChannelID, "ch"), service.ParentChannel
	case body.UserID != "":
		if h.workspace == nil || h.workspace.Conversations == nil {
			writeError(w, http.StatusNotFound, "unavailable", "DMs aren't available to this agent")
			return
		}
		conv, err := h.workspace.Conversations.GetOrCreateDM(r.Context(), claims.UserID, userRef(body.UserID))
		if err != nil {
			writeServiceError(w, r, dmOpenFailure(err, userRef(body.UserID)))
			return
		}
		parentID, parentType = conv.ID, service.ParentConversation
	}
	if model.WatchModePostsPrivately(run.ActionMode) && parentType != service.ParentConversation {
		writeError(w, http.StatusForbidden, "notify_only", "this watcher can't change public messages; use notify_owner")
		return
	}
	// Elsewhere than the run's own conversation, an update is a post there:
	// gated as post_to_channel and send_dm are.
	if parentID != run.ParentID && !gateAction(w, r, h.orch, run, "update_message", "update [m:"+msgID+"]: “"+clipLine(postPreview(body.Body, layout))+"”",
		map[string]any{"messageID": msgID, "parentID": parentID, "body": body.Body, "blocks": body.Blocks, "cards": body.Cards}) {
		return
	}
	if !h.replyApprovalOK(w, r, run) {
		return
	}
	text := h.orch.LinkifyMentions(r.Context(), run, body.Body)
	msg, err := h.messages.UpdateAsAgent(r.Context(), claims.ActorID, claims.UserID, parentID, parentType, msgID, text, layout)
	if err != nil {
		writeServiceError(w, r, toolRejection("update rejected", err, "pass the [m:<id>] your post returned, with channelID or userID when it isn't in this conversation"))
		return
	}
	writeJSON(w, http.StatusOK, JSON{"messageID": msg.ID, "updated": true})
}

// GetThread returns the run's thread window in bundle format — same [m:<id>]
// labels the context bundle uses, read as the invoker.
// GET /api/v1/agent/run/thread
func (h *AgentRunToolHandler) GetThread(w http.ResponseWriter, r *http.Request) {
	run, _ := h.liveRun(w, r)
	if run == nil {
		return
	}
	text := h.orch.ThreadWindow(r.Context(), run, 50)
	writeJSON(w, http.StatusOK, JSON{"text": text})
}

// GetContext re-assembles the full layered bundle fresh — the get_context
// tool for long runs whose claim-time bundle went stale (plan-v2 §8).
// GET /api/v1/agent/run/context
func (h *AgentRunToolHandler) GetContext(w http.ResponseWriter, r *http.Request) {
	run, _ := h.liveRun(w, r)
	if run == nil {
		return
	}
	writeJSON(w, http.StatusOK, JSON{"text": h.orch.BundleForRun(r.Context(), run)})
}

type writeContextBody struct {
	Body   string `json:"body"`
	Pinned bool   `json:"pinned"`
}

// WriteContext appends a shared-context item as the agent, gated by the
// INVOKER's access and audited on the run timeline.
// POST /api/v1/agent/run/context
func (h *AgentRunToolHandler) WriteContext(w http.ResponseWriter, r *http.Request) {
	run, claims := h.liveRun(w, r)
	if run == nil {
		return
	}
	var body writeContextBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	if !gateAction(w, r, h.orch, run, "write_shared_context", "add to this chat's shared context (read by every later run here): “"+clipLine(body.Body)+"”",
		map[string]any{"body": body.Body, "pinned": body.Pinned}) {
		return
	}
	item, err := h.ctxSvc.Write(r.Context(), agents.ContextWrite{
		// Authored by the AGENT, attributed to (and access-checked as) its invoker.
		AuthorID: claims.ActorID, InvokerID: claims.UserID, AccessorID: claims.UserID,
		ParentID: run.ParentID, ParentType: run.ParentType,
		Body: body.Body, Pinned: body.Pinned,
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.orch.RecordContextWrite(r.Context(), run, item.ID, item.Pinned)
	writeJSON(w, http.StatusOK, JSON{"itemID": item.ID})
}

type requestApprovalBody struct {
	Summary string   `json:"summary"`
	Risk    string   `json:"risk"`
	Options []string `json:"options"`
	// ToolKind: the harness tool class for permission-gateway approvals
	// (read | edit | shell | web) — enables "always allow" on the card.
	ToolKind string `json:"toolKind"`
}

// RequestApproval opens a blocking human-in-the-loop gate. The MCP server
// polls GetApproval until it settles (plan-v2 §7 approval timing).
// POST /api/v1/agent/run/approvals
func (h *AgentRunToolHandler) RequestApproval(w http.ResponseWriter, r *http.Request) {
	run, _ := h.liveRun(w, r)
	if run == nil {
		return
	}
	var body requestApprovalBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	// No Purpose: an approval the AGENT raised can never authorize a
	// server-side gate (see Orchestrator.ApprovalGranted).
	a, err := h.orch.RequestApproval(r.Context(), run, agents.ApprovalRequest{
		Summary: body.Summary, Risk: body.Risk, Options: body.Options, Kind: body.ToolKind,
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"approvalID": a.ID, "deadline": a.Deadline})
}

// GetApproval reports an approval's current state (the poll target).
// GET /api/v1/agent/run/approvals/{id}
func (h *AgentRunToolHandler) GetApproval(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	a, err := h.orch.ApprovalStatus(r.Context(), claims.RunID, r.PathValue("id"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"state": a.State, "decidedBy": a.DecidedBy, "choice": a.Choice, "note": a.Note, "deadline": a.Deadline})
}

type publishArtifactBody struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// PublishArtifact stores a run-produced document, viewable in the drawer.
// POST /api/v1/agent/run/artifacts
func (h *AgentRunToolHandler) PublishArtifact(w http.ResponseWriter, r *http.Request) {
	run, _ := h.liveRun(w, r)
	if run == nil {
		return
	}
	var body publishArtifactBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	if !gateAction(w, r, h.orch, run, "publish_artifact", "publish the document “"+clipLine(body.Title)+"” into this conversation",
		map[string]any{"kind": body.Kind, "title": body.Title, "content": body.Content}) {
		return
	}
	a, err := h.orch.PublishArtifact(r.Context(), run, body.Kind, body.Title, body.Content)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"artifactID": a.ID})
}

// ListSkills returns the workspace skill directory (id/name/description —
// instructions come from InvokeSkill, so listing stays cheap).
// GET /api/v1/agent/run/skills
func (h *AgentRunToolHandler) ListSkills(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	if _, err := h.orch.GetLiveRun(r.Context(), claims.RunID); err != nil {
		writeServiceError(w, r, err)
		return
	}
	// claims.UserID is the invoking human even on a run token — scope the list
	// to skills they may use (published, or their own private ones).
	skills, err := h.agents.ListSkillIndex(r.Context(), claims.UserID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	out := make([]JSON, 0, len(skills))
	for _, sk := range skills {
		out = append(out, JSON{"id": sk.ID, "name": sk.Name, "description": sk.Description})
	}
	writeJSON(w, http.StatusOK, JSON{"skills": out})
}

// InvokeSkill returns a skill's instructions and audits the use.
// POST /api/v1/agent/run/skills/{id}
func (h *AgentRunToolHandler) InvokeSkill(w http.ResponseWriter, r *http.Request) {
	run, _ := h.liveRun(w, r)
	if run == nil {
		return
	}
	// Only a skill the invoker may use: their own, or anyone's published one.
	// Someone else's private skill reads as not found, so a run can never
	// invoke a private skill it wasn't offered.
	sk, err := h.agents.GetVisibleSkill(r.Context(), run.InvokerID, r.PathValue("id"))
	if err != nil {
		writeServiceError(w, r, toolRejection("unknown skill", err, ""))
		return
	}
	h.orch.RecordSkillInvoked(r.Context(), run, sk)
	writeJSON(w, http.StatusOK, JSON{"name": sk.Name, "instructions": sk.Instructions})
}

type updateMemoryBody struct {
	Content string `json:"content"`
}

// UpdateMemory replaces the agent's core memory for THIS invoker (injected
// into every future bundle for this pairing).
// POST /api/v1/agent/run/memory
func (h *AgentRunToolHandler) UpdateMemory(w http.ResponseWriter, r *http.Request) {
	run, claims := h.liveRun(w, r)
	if run == nil {
		return
	}
	var body updateMemoryBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	// Memory rides every FUTURE run with this invoker — the persistence an
	// injected instruction would want most.
	if !gateAction(w, r, h.orch, run, "update_memory", "rewrite its memory of working with you to: “"+clipLine(body.Content)+"”",
		map[string]any{"content": body.Content}) {
		return
	}
	if err := h.agents.UpdateMemory(r.Context(), claims.UserID, claims.ActorID, body.Content); err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.orch.RecordMemoryUpdate(r.Context(), run, len(body.Content))
	writeJSON(w, http.StatusOK, JSON{"ok": true, "bytes": len(body.Content)})
}

type claimTaskBody struct {
	Label string `json:"label"`
}

// ClaimTask atomically claims one part of a co-invoked task (first write
// wins) so parallel agents can split work without racing.
// POST /api/v1/agent/run/claims
func (h *AgentRunToolHandler) ClaimTask(w http.ResponseWriter, r *http.Request) {
	run, _ := h.liveRun(w, r)
	if run == nil {
		return
	}
	var body claimTaskBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	mine, lines, err := h.orch.ClaimTask(r.Context(), run, body.Label)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"mine": mine, "claims": lines})
}

type setStateBody struct {
	State string `json:"state"`
}

// SetState drives the machine state reaction from the MCP set_state tool.
// POST /api/v1/agent/run/state
func (h *AgentRunToolHandler) SetState(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	var body setStateBody
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	if err := h.orch.SetRunState(r.Context(), claims.RunID, body.State); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"ok": true})
}

// gateAction is the server-side tool gate for runs that act on words their
// invoker did not write (Run.UntrustedTrigger: a watcher woken by another
// member, a catch-up, a check-in, or a hand-off chained from one). Their
// write and exfiltration tools need the invoker's approval of the EXACT
// action — the prompt saying "treat it as data" is advice to the model, this
// is the enforcement. The first call raises a server-worded card and answers
// approval_required (with its id); the same call after a "yes" goes through
// once; a "no" stays no. Trusted runs pass straight through. Writes the
// refusal itself and reports whether the caller may proceed.
func gateAction(w http.ResponseWriter, r *http.Request, orch *agents.Orchestrator, run *model.Run, action, summary string, args map[string]any) bool {
	gate, err := orch.AuthorizeAction(r.Context(), run, action, summary, args)
	switch {
	case err != nil:
		// Includes approval_unavailable: the run is too close to its deadline
		// to wait for a human (service.ErrApprovalUnavailable).
		writeServiceError(w, r, err)
	case gate.Granted:
		return true
	case gate.Denied:
		writeError(w, http.StatusForbidden, "approval_denied", "your invoker refused this "+action+" — do not retry it; carry on without it")
	default:
		writeJSON(w, http.StatusForbidden, JSON{
			"error": JSON{"code": "approval_required", "message": "this run acts on a message your invoker did not write, so " +
				action + " needs their approval — a card is waiting for them. Once they decide, call this tool again with exactly " +
				"the same arguments (approved: it goes through once; denied: it stays refused), or carry on without it."},
			"approvalID": gate.Pending.ID,
		})
	}
	return false
}

// postPreview is what an approval card quotes of an agent's post: its text,
// or the text of its blocks and cards when it has none.
func postPreview(body string, layout service.AgentLayout) string {
	if strings.TrimSpace(body) != "" || layout.Empty() {
		return body
	}
	parts := model.BlockTexts(layout.Blocks, layout.Cards)
	for _, c := range layout.Cards {
		parts = append(parts, c.Title, c.Text)
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

// readAgentPost decodes a posting tool's arguments. A value of the wrong
// type (a card's badge sent as a string, a field's short as "yes") is
// answered with the key and the type it takes, so the model can fix that one
// key and post again; anything else unreadable is plain invalid JSON.
func readAgentPost(w http.ResponseWriter, r *http.Request, dest any) bool {
	err := readAgentJSON(r, dest, maxAgentBodyBytes)
	if err == nil {
		return true
	}
	msg := "invalid JSON"
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) && typeErr.Field != "" {
		msg = fmt.Sprintf("%s must be %s, not %s", typeErr.Field, jsonKind(typeErr.Type), withArticle(typeErr.Value))
	}
	writeError(w, http.StatusBadRequest, "bad_request", msg)
	return false
}

// withArticle puts "a" or "an" before the JSON kind the decoder names
// ("an object", "a string").
func withArticle(kind string) string {
	if kind != "" && strings.ContainsRune("aeiou", rune(kind[0])) {
		return "an " + kind
	}
	return "a " + kind
}

// jsonKind names a Go type the way a JSON writer thinks of it.
func jsonKind(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Struct, reflect.Map, reflect.Pointer:
		return "an object"
	case reflect.Slice, reflect.Array:
		return "an array"
	case reflect.Bool:
		return "true or false"
	case reflect.String:
		return "a string"
	default:
		return "a number"
	}
}

// layout is the post's blocks and cards.
func (b postMessageBody) layout() service.AgentLayout {
	return service.AgentLayout{Blocks: b.Blocks, Cards: b.Cards}
}

// clipLine renders agent-supplied text for an approval card: one line, at
// most 160 runes — enough for the invoker to recognize what they approve.
func clipLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > 160 {
		return string(rs[:160]) + "…"
	}
	return s
}

// liveRun resolves the run behind a run-scoped token and writes the error
// response itself, returning nil when the caller must stop.
//
// This four-line preamble opened THIRTY-ONE tool handlers, each free to forget
// the error branch or map it differently. Callers that also need the claims
// take them from the second return.
func (h *AgentRunToolHandler) liveRun(w http.ResponseWriter, r *http.Request) (*model.Run, *model.TokenClaims) {
	claims := middleware.ClaimsFromContext(r.Context())
	run, err := h.orch.GetLiveRun(r.Context(), claims.RunID)
	if err != nil {
		writeServiceError(w, r, err)
		return nil, nil
	}
	return run, claims
}

// ProposeReply drafts an editable reply the invoker can approve, edit, or
// cancel (the reply-mode watcher path). The agent doesn't post — on approval
// the server posts the (possibly edited) text. Fire-and-forget: the run may end.
// POST /api/v1/agent/run/propose-reply
func (h *AgentRunToolHandler) ProposeReply(w http.ResponseWriter, r *http.Request) {
	run, _ := h.liveRun(w, r)
	if run == nil {
		return
	}
	var body struct {
		Text       string `json:"text"`
		ThreadRoot string `json:"thread_root"`
		ReplyTo    string `json:"reply_to"`
	}
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil || strings.TrimSpace(body.Text) == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "text (the drafted reply) required")
		return
	}
	a, err := h.orch.ProposeReply(r.Context(), run, body.Text, body.ThreadRoot, body.ReplyTo)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, JSON{"text": "Drafted the reply — your creator can approve, edit, or cancel it. (approvalID=" + a.ID + ")"})
}

// LinkMessage builds a clickable permalink to a message in this workspace, so
// an agent can reference a specific message instead of pasting an opaque
// [m:<id>] marker. The URL uses the workspace origin (BASE_URL) and the same
// grammar the client unfurls into a quoted-message card:
//
//	<base>/channel/<channelID>#msg-<id>   (optional ?thread=<root>)
//	<base>/conversation/<convID>#msg-<id>
//
// Defaults to the run's own parent when no target is given. Access is checked
// with the INVOKER's permissions — an agent can't mint a link into a channel
// its invoker can't see.
// POST /api/v1/agent/run/link-message
func (h *AgentRunToolHandler) LinkMessage(w http.ResponseWriter, r *http.Request) {
	run, claims := h.liveRun(w, r)
	if run == nil {
		return
	}
	var body struct {
		MessageID      string `json:"message_id"`
		ChannelID      string `json:"channel_id"`
		ConversationID string `json:"conversation_id"`
		ThreadRoot     string `json:"thread_root"`
	}
	if err := readAgentJSON(r, &body, maxAgentBodyBytes); err != nil || strings.TrimSpace(body.MessageID) == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "message_id required")
		return
	}
	// Accept the [m:<id>] marker form too — agents copy these straight from the
	// context bundle, so strip the wrapper if present.
	msgID := strings.TrimSpace(body.MessageID)
	msgID = strings.TrimSuffix(strings.TrimPrefix(msgID, "[m:"), "]")
	msgID = strings.TrimPrefix(msgID, "m:")

	// Resolve the target parent: explicit channel/conversation, else the run's.
	var parentID, parentType, segment string
	switch {
	case strings.TrimSpace(body.ChannelID) != "":
		parentID, parentType, segment = trimMarker(body.ChannelID, "ch"), service.ParentChannel, "channel"
	case strings.TrimSpace(body.ConversationID) != "":
		parentID, parentType, segment = trimMarker(body.ConversationID, "c"), service.ParentConversation, "conversation"
	default:
		parentID, parentType = run.ParentID, run.ParentType
		if parentType == service.ParentConversation {
			segment = "conversation"
		} else {
			segment = "channel"
		}
	}
	if parentID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "no channel/conversation to link into")
		return
	}
	// The invoker must be able to see the parent — never mint a link into a
	// place the run's owner can't access.
	if err := h.messages.CheckAccess(r.Context(), claims.UserID, parentID, parentType); err != nil {
		writeServiceError(w, r, toolRejection("you can't link a message in that channel", err, ""))
		return
	}
	if h.baseURL == "" {
		writeJSON(w, http.StatusOK, JSON{"text": "[m:" + msgID + "] in [" + segment[:2] + ":" + parentID + "]"})
		return
	}
	link := h.baseURL + "/" + segment + "/" + parentID
	if tr := trimMarker(body.ThreadRoot, "m"); tr != "" {
		link += "?thread=" + tr
	}
	link += "#msg-" + msgID
	writeJSON(w, http.StatusOK, JSON{"url": link, "text": link})
}

// trimMarker strips a bundle marker wrapper (`[<prefix>:<id>]` or `<prefix>:<id>`)
// down to the bare id, tolerating the raw id too.
func trimMarker(s, prefix string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	s = strings.TrimPrefix(s, prefix+":")
	return s
}
