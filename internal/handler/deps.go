package handler

import (
	"io/fs"
	"net/url"
	"slices"

	"github.com/DigitalTolk/ex/internal/auth"
	"github.com/DigitalTolk/ex/internal/middleware"
)

// SentryFrontendConfig is the frontend error-reporting opt-in served to the
// SPA via meta tags. Rates are 0..1; zero means off.
type SentryFrontendConfig struct {
	DSN                     string
	TracesSampleRate        float64
	ReplaySessionSampleRate float64
	ReplayErrorSampleRate   float64
}

// sentryReplayCDN serves the Session Replay bundle the SPA lazy-loads
// (Sentry.lazyLoadIntegration) when a deployment samples replay.
const sentryReplayCDN = "https://browser.sentry-cdn.com"

// cspOptions are the CSP additions this deployment needs: the hashes of the
// served page's inline scripts, the upload endpoint's connect-src, the HTML
// preview route (when attachments are served) and the SharePoint hosts as
// the things the page may frame, and — only when Session Replay is actually sampled — Sentry's CDN
// for the replay bundle plus the blob: worker it records with.
func (d *Deps) cspOptions(scriptHashes []string) middleware.CSPOptions {
	o := middleware.CSPOptions{ConnectSrc: d.UploadConnectSrc, ScriptSrc: slices.Clip(scriptHashes), FrameSrc: d.FrameSrc}
	if d.Attachment != nil {
		o.FramePath = htmlPreviewRoutePrefix
		if u, err := url.Parse(d.BaseURL); err == nil && u.Host != "" {
			o.FrameHosts = []string{u.Host}
		}
	}
	s := d.SentryFrontend
	if s.DSN != "" && (s.ReplaySessionSampleRate > 0 || s.ReplayErrorSampleRate > 0) {
		o.ScriptSrc = append(o.ScriptSrc, sentryReplayCDN)
		o.WorkerSrc = []string{"blob:"}
	}
	return o
}

// Deps is the single set of dependencies the HTTP router needs to wire
// up the API surface. Bundling them into a struct (instead of a long
// positional parameter list on NewRouter) means adding a new endpoint
// only requires adding a field here — not editing every call-site or
// rotating positional args.
//
// Optional handlers (Search, Sidebar, Unfurl, …) may be left nil; the
// router skips their route registrations. The required core (Auth,
// User, Channel, Conversation, WS, JWT) is asserted in NewRouter.
type Deps struct {
	// Required core.
	Auth         *AuthHandler
	User         *UserHandler
	Channel      *ChannelHandler
	Conversation *ConversationHandler
	WS           *WSHandler
	JWT          *auth.JWTManager

	// Optional resource handlers — nil disables the corresponding routes.
	UserState  *UserStateHandler
	Upload     *UploadHandler
	Emoji      *EmojiHandler
	Presence   *PresenceHandler
	Attachment *AttachmentHandler
	Admin      *AdminHandler
	Thread     *ThreadHandler
	Draft      *DraftHandler
	Version    *VersionHandler
	Unfurl     *UnfurlHandler
	// ChatPreload loads several chats in one request.
	ChatPreload *ChatPreloadHandler
	Sidebar     *SidebarHandler
	Search      *SearchHandler
	Webhook     *WebhookHandler
	// Interaction serves app interactivity (setup, response URLs).
	Interaction *InteractionHandler
	// Bot accounts: the admin page's API, and the Mattermost-compatible API
	// (/api/v4) bots call with their tokens.
	Bot        *BotHandler
	Mattermost *MattermostHandler
	// User groups: mentionable named sets of people (/api/v1/usergroups).
	UserGroup *UserGroupHandler
	Activity  *ActivityHandler
	Command   *CommandHandler
	// SharePoint serves posted SharePoint links; nil unless SharePoint
	// sharing is configured.
	SharePoint *SharePointHandler
	// Scheduled messages: compose now, deliver at a chosen time.
	ScheduledMessage *ScheduledMessageHandler
	// Agent orchestration (plan-v2): SPA surface, ex-runner API, and the
	// run-scoped MCP tool API. All three nil-skippable as a unit.
	Agent        *AgentHandler
	AgentRunner  *AgentRunnerHandler
	AgentRunTool *AgentRunToolHandler
	// ex-runner pairing, renewal and the Runners page. Also the revocation
	// check behind every runner route: nil means NO runner token is accepted.
	RunnerToken *RunnerTokenHandler
	// Shared context (CTX#, plan-v2 §8): the human curation surface.
	Context *ContextHandler
	// Connectors: external-service API docs + per-user credentials.
	Connector *ConnectorHandler
	// Coding tasks (plan-coding-agent.md): run-scoped task tools + the human
	// task-card surface. Registered only when AgentRunTool is also set.
	CodingTask *CodingTaskHandler
	// Project serves the Projects page (products + design references).
	Project *ProjectHandler

	// SPA/static.
	FrontendFS fs.FS
	AppVersion string
	// SentryFrontend, when its DSN is set, is stamped into the served
	// index.html as meta tags so the SPA (in browsers and both native shells)
	// initializes Sentry — an ops-only opt-in, no client rebuild needed.
	SentryFrontend SentryFrontendConfig

	// CORS / cross-origin policy. The first non-empty entry is treated
	// as the canonical primary origin in the middleware.
	AllowOrigins []string

	// BaseURL is the public URL browsers open the app at. Its host joins the
	// request's own in the page's frame-src for the HTML preview route, in
	// case a proxy in front rewrites Host.
	BaseURL string

	// UploadConnectSrc lists extra CSP connect-src origins for the
	// direct-to-storage browser uploads (the presigned-PUT endpoint). Only
	// needed when that endpoint is plain http (local MinIO) — production
	// https stores are covered by the base policy.
	UploadConnectSrc []string

	// FrameSrc lists the https origins the page may frame: the SharePoint
	// hosts a shared file's preview loads from. Empty unless SharePoint
	// sharing is on.
	FrameSrc []string

	// DisableAccessLog silences per-request logging except 5xx responses
	// (ACCESS_LOG_ENABLED=false). Zero value keeps full access logging.
	DisableAccessLog bool

	// RateLimiter throttles unauthenticated auth + webhook endpoints per client
	// IP. Nil disables rate limiting (e.g. in tests).
	RateLimiter middleware.RateLimitCounter
}
