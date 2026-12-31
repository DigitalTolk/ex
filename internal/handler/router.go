package handler

import (
	"bytes"
	"html"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/DigitalTolk/ex/internal/middleware"
	"github.com/DigitalTolk/ex/internal/model"
)

// NewRouter builds the application HTTP handler, registering all routes.
// All dependencies are bundled in *Deps — adding a new endpoint only
// requires adding a field to that struct (see deps.go).
//
// Deps.FrontendFS should be the frontend/dist subtree (already
// sub-rooted); pass nil to disable the embedded SPA. Deps.AppVersion
// is the build identifier the SPA embeds in its `<meta
// name="app-version">` tag — main computes it once and forwards the
// same value here to avoid re-hashing index.html.
func NewRouter(d *Deps) http.Handler {
	if d == nil {
		panic("handler.NewRouter: nil Deps")
	}
	authH := d.Auth
	userH := d.User
	userStateH := d.UserState
	channelH := d.Channel
	convH := d.Conversation
	wsH := d.WS
	uploadH := d.Upload
	emojiH := d.Emoji
	presenceH := d.Presence
	attachmentH := d.Attachment
	adminH := d.Admin
	threadH := d.Thread
	draftH := d.Draft
	versionH := d.Version
	unfurlH := d.Unfurl
	sidebarH := d.Sidebar
	searchH := d.Search
	webhookH := d.Webhook
	botH := d.Bot
	userGroupH := d.UserGroup
	mattermostH := d.Mattermost
	activityH := d.Activity
	commandH := d.Command
	sharePointH := d.SharePoint
	jwtMgr := d.JWT
	frontendFS := d.FrontendFS
	appVersion := d.AppVersion
	allowOrigins := d.AllowOrigins

	mux := http.NewServeMux()

	authMW := middleware.Auth(jwtMgr)
	if userH != nil && userH.userSvc != nil {
		authMW = middleware.AuthWithUserStatus(jwtMgr, userH.userSvc)
	}

	// ------------------------------------------------------------------ Health
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, JSON{"status": "ok"})
	})

	// ------------------------------------------------------------------ Version
	// Public — the frontend polls this to detect deploys (the JS bundle
	// pins the version it shipped with; mismatch → reload banner).
	if versionH != nil {
		mux.HandleFunc("GET /api/v1/version", versionH.Get)
	}
	if d.ChatPreload != nil {
		// Up to chatPreloadMax chats a request, one per chat pointed at.
		preloadLimit := middleware.RateLimitPerUser(d.RateLimiter, middleware.PerMinute("chat-preload", 120, 120))
		mux.Handle("GET /api/v1/chats/preload", middleware.WrapFunc(d.ChatPreload.Get, authMW, preloadLimit))
	}
	if unfurlH != nil {
		mux.Handle("GET /api/v1/unfurl", middleware.WrapFunc(unfurlH.Get, authMW))
	}

	// ------------------------------------------------------------------ Auth (public)
	// Throttle the unauthenticated, brute-forceable endpoints per client IP
	// (no-op when d.RateLimiter is nil). Credential/invite guessing is the
	// threat; logout and the provider-driven OIDC handshake stay unthrottled.
	// Every limiter has its own name, so no two of them share a counter.
	credentialLimit := func(name string) func(http.Handler) http.Handler {
		return middleware.RateLimit(d.RateLimiter, middleware.PerMinute(name, 20, 20))
	}
	// Refresh is per IP too, but sized for an office behind one NAT whose
	// every client refreshes in the same minute after a deploy: refresh
	// tokens are 256-bit and unguessable, so the limit only caps load.
	refreshLimit := middleware.RateLimit(d.RateLimiter, middleware.PerMinute("refresh", 300, 600))
	// Per-user flood guard on write endpoints (message sends + reactions). 120/min
	// is generous for a human but stops a single account from flooding channels
	// and amplifying the notification fan-out. Runs after authMW so the user is
	// known; run-scoped tokens are keyed by their run (an agent's tool calls
	// don't spend the invoking human's budget). A nil RateLimiter makes it a
	// no-op.
	writeLimit := middleware.RateLimitPerUser(d.RateLimiter, middleware.PerMinute("write", 120, 120))
	mux.HandleFunc("GET /auth/oidc/login", authH.OIDCLogin)
	mux.HandleFunc("GET /auth/oidc/callback", authH.OIDCCallback)
	mux.HandleFunc("GET /auth/desktop/complete", authH.DesktopComplete)
	mux.Handle("POST /auth/token/refresh", middleware.WrapFunc(authH.RefreshToken, refreshLimit))
	mux.HandleFunc("POST /auth/logout", authH.Logout)
	mux.Handle("POST /auth/invite/accept", middleware.WrapFunc(authH.AcceptInvite, credentialLimit("invite-accept")))
	mux.Handle("POST /auth/login", middleware.WrapFunc(authH.GuestLogin, credentialLimit("login")))
	// Password recovery for guest accounts. Rate-limited with the other
	// credential endpoints: both are brute-forceable (address probing and
	// reset-token guessing respectively).
	mux.Handle("POST /auth/password/forgot", middleware.WrapFunc(authH.ForgotPassword, credentialLimit("password-forgot")))
	mux.Handle("POST /auth/password/reset", middleware.WrapFunc(authH.ResetPassword, credentialLimit("password-reset")))

	// ------------------------------------------------------------------ Auth (protected)
	// Invites mint guest accounts, so only system admins issue them (the
	// service re-checks the stored role), and per admin they are throttled.
	mux.Handle("POST /auth/invite", middleware.WrapFunc(authH.CreateInvite, authMW,
		middleware.RequireSystemRole(model.SystemRoleAdmin),
		middleware.RateLimitPerUser(d.RateLimiter, middleware.PerMinute("invite", 30, 30))))

	// ------------------------------------------------------------------ Users
	mux.Handle("GET /api/v1/users/me", middleware.WrapFunc(userH.GetMe, authMW))
	mux.Handle("PATCH /api/v1/users/me", middleware.WrapFunc(userH.UpdateMe, authMW))
	mux.Handle("PATCH /api/v1/users/me/status", middleware.WrapFunc(userH.SetMyUserStatus, authMW))
	mux.Handle("DELETE /api/v1/users/me/status", middleware.WrapFunc(userH.ClearMyUserStatus, authMW))
	mux.Handle("PUT /api/v1/users/me/notification-settings", middleware.WrapFunc(userH.SetMyNotificationSettings, authMW))
	mux.Handle("PUT /api/v1/users/me/notification-snooze", middleware.WrapFunc(userH.SnoozeMyNotifications, authMW))
	mux.Handle("POST /api/v1/users/me/avatar/upload-url", middleware.WrapFunc(userH.CreateAvatarUploadURL, authMW))
	mux.Handle("GET /api/v1/users/me/frequent-people", middleware.WrapFunc(userH.ListFrequentPeople, authMW))
	mux.Handle("POST /api/v1/users/batch", middleware.WrapFunc(userH.BatchGetUsers, authMW))
	mux.Handle("GET /api/v1/users/{id}", middleware.WrapFunc(userH.GetUser, authMW))
	mux.Handle("PATCH /api/v1/users/{id}/role", middleware.WrapFunc(userH.UpdateUserRole, authMW))
	mux.Handle("PATCH /api/v1/users/{id}/status", middleware.WrapFunc(userH.SetUserStatus, authMW))
	mux.Handle("POST /api/v1/admin/sessions/revoke", middleware.WrapFunc(userH.RevokeAllSessions, authMW, writeLimit))
	mux.Handle("GET /api/v1/admin/sessions/revoke/{id}", middleware.WrapFunc(userH.SessionRevocationRun, authMW))
	// Admin-initiated password reset for a guest. Lives on AuthHandler (the
	// AuthService owns credentials) but is addressed under the user it acts on.
	mux.Handle("POST /api/v1/users/{id}/password-reset", middleware.WrapFunc(authH.AdminResetUserPassword, authMW))
	mux.Handle("GET /api/v1/users", middleware.WrapFunc(userH.ListUsers, authMW))

	if userStateH != nil {
		mux.Handle("GET /api/v1/user-state", middleware.WrapFunc(userStateH.Get, authMW))
		mux.Handle("GET /api/v1/user-state/threads/{threadRootID}", middleware.WrapFunc(userStateH.ThreadRead, authMW))
		mux.Handle("PUT /api/v1/user-state/threads/{parentType}/{parentID}/{threadRootID}/seen", middleware.WrapFunc(userStateH.MarkThreadSeen, authMW))
		mux.Handle("PUT /api/v1/user-state/conversations/{id}/hidden", middleware.WrapFunc(userStateH.HideConversation, authMW))
		mux.Handle("DELETE /api/v1/user-state/conversations/{id}/hidden", middleware.WrapFunc(userStateH.UnhideConversation, authMW))
		mux.Handle("PUT /api/v1/user-state/skills/{id}/hidden", middleware.WrapFunc(userStateH.HideSkill, authMW))
		mux.Handle("DELETE /api/v1/user-state/skills/{id}/hidden", middleware.WrapFunc(userStateH.UnhideSkill, authMW))
		mux.Handle("PUT /api/v1/user-state/sidebar-sorts/{section}", middleware.WrapFunc(userStateH.SetSidebarSort, authMW))
	}

	// ------------------------------------------------------------------ Channels
	mux.Handle("POST /api/v1/channels", middleware.WrapFunc(channelH.Create, authMW))
	mux.Handle("GET /api/v1/channels", middleware.WrapFunc(channelH.List, authMW))
	mux.Handle("GET /api/v1/channels/browse", middleware.WrapFunc(channelH.BrowsePublic, authMW))
	// Outside /channels/{id}: a literal there would shadow a channel of that name.
	mux.Handle("GET /api/v1/channel-names/{name}", middleware.WrapFunc(channelH.NameAvailable, authMW))
	mux.Handle("GET /api/v1/channels/{id}", middleware.WrapFunc(channelH.Get, authMW))
	mux.Handle("PATCH /api/v1/channels/{id}", middleware.WrapFunc(channelH.Update, authMW))
	mux.Handle("DELETE /api/v1/channels/{id}", middleware.WrapFunc(channelH.Archive, authMW))
	mux.Handle("POST /api/v1/channels/{id}/unarchive", middleware.WrapFunc(channelH.Unarchive, authMW))
	mux.Handle("POST /api/v1/channels/{id}/private", middleware.WrapFunc(channelH.MakePrivate, authMW))
	mux.Handle("PUT /api/v1/channels/{id}/icon", middleware.WrapFunc(channelH.SetIcon, authMW))

	mux.Handle("POST /api/v1/channels/{id}/join", middleware.WrapFunc(channelH.Join, authMW))
	mux.Handle("POST /api/v1/channels/{id}/leave", middleware.WrapFunc(channelH.Leave, authMW))
	mux.Handle("PUT /api/v1/channels/{id}/read", middleware.WrapFunc(channelH.MarkRead, authMW))
	mux.Handle("PUT /api/v1/channels/{id}/mute", middleware.WrapFunc(channelH.SetMute, authMW))
	mux.Handle("PUT /api/v1/channels/{id}/notification-preferences", middleware.WrapFunc(channelH.SetNotificationPrefs, authMW))

	mux.Handle("GET /api/v1/channels/{id}/members", middleware.WrapFunc(channelH.ListMembers, authMW))
	// Adding and removing members fan out membership events, system messages
	// and activity items, so they share the write flood guard.
	mux.Handle("POST /api/v1/channels/{id}/members", middleware.WrapFunc(channelH.AddMember, authMW, writeLimit))
	mux.Handle("DELETE /api/v1/channels/{id}/members/{uid}", middleware.WrapFunc(channelH.RemoveMember, authMW, writeLimit))
	mux.Handle("PATCH /api/v1/channels/{id}/members/{uid}", middleware.WrapFunc(channelH.UpdateMemberRole, authMW))

	mux.Handle("GET /api/v1/channels/{id}/messages", middleware.WrapFunc(channelH.ListMessages, authMW))
	mux.Handle("POST /api/v1/channels/{id}/messages", middleware.WrapFunc(channelH.SendMessage, authMW, writeLimit))
	mux.Handle("PATCH /api/v1/channels/{id}/messages/{msgId}", middleware.WrapFunc(channelH.EditMessage, authMW))
	mux.Handle("DELETE /api/v1/channels/{id}/messages/{msgId}", middleware.WrapFunc(channelH.DeleteMessage, authMW))
	mux.Handle("GET /api/v1/channels/{id}/messages/{msgId}/thread", middleware.WrapFunc(channelH.GetThread, authMW))
	mux.Handle("POST /api/v1/channels/{id}/messages/{msgId}/reactions", middleware.WrapFunc(channelH.ToggleReaction, authMW, writeLimit))
	mux.Handle("POST /api/v1/channels/{id}/messages/{msgId}/actions", middleware.WrapFunc(channelH.Act, authMW, writeLimit))
	mux.Handle("PUT /api/v1/channels/{id}/messages/{msgId}/pinned", middleware.WrapFunc(channelH.SetPinned, authMW))
	mux.Handle("PUT /api/v1/channels/{id}/messages/{msgId}/no-unfurl", middleware.WrapFunc(channelH.SetNoUnfurl, authMW))
	mux.Handle("PUT /api/v1/channels/{id}/messages/{msgId}/unread", middleware.WrapFunc(channelH.MarkUnread, authMW))
	mux.Handle("GET /api/v1/channels/{id}/pinned", middleware.WrapFunc(channelH.ListPinned, authMW))
	mux.Handle("GET /api/v1/channels/{id}/files", middleware.WrapFunc(channelH.ListFiles, authMW))

	// ------------------------------------------------------------------ Conversations
	mux.Handle("POST /api/v1/conversations", middleware.WrapFunc(convH.Create, authMW))
	mux.Handle("GET /api/v1/conversations", middleware.WrapFunc(convH.List, authMW))
	mux.Handle("GET /api/v1/conversations/{id}", middleware.WrapFunc(convH.Get, authMW))
	mux.Handle("PUT /api/v1/conversations/{id}/read", middleware.WrapFunc(convH.MarkRead, authMW))
	mux.Handle("PUT /api/v1/conversations/{id}/mute", middleware.WrapFunc(convH.SetMute, authMW))
	mux.Handle("POST /api/v1/conversations/{id}/convert", middleware.WrapFunc(channelH.ConvertConversation, authMW, writeLimit))

	mux.Handle("GET /api/v1/conversations/{id}/messages", middleware.WrapFunc(convH.ListMessages, authMW))
	mux.Handle("POST /api/v1/conversations/{id}/messages", middleware.WrapFunc(convH.SendMessage, authMW, writeLimit))
	mux.Handle("PATCH /api/v1/conversations/{id}/messages/{msgId}", middleware.WrapFunc(convH.EditMessage, authMW))
	mux.Handle("DELETE /api/v1/conversations/{id}/messages/{msgId}", middleware.WrapFunc(convH.DeleteMessage, authMW))
	mux.Handle("GET /api/v1/conversations/{id}/messages/{msgId}/thread", middleware.WrapFunc(convH.GetThread, authMW))
	mux.Handle("POST /api/v1/conversations/{id}/messages/{msgId}/reactions", middleware.WrapFunc(convH.ToggleReaction, authMW, writeLimit))
	mux.Handle("POST /api/v1/conversations/{id}/messages/{msgId}/actions", middleware.WrapFunc(convH.Act, authMW, writeLimit))
	mux.Handle("PUT /api/v1/conversations/{id}/messages/{msgId}/pinned", middleware.WrapFunc(convH.SetPinned, authMW))
	mux.Handle("PUT /api/v1/conversations/{id}/messages/{msgId}/no-unfurl", middleware.WrapFunc(convH.SetNoUnfurl, authMW))
	mux.Handle("PUT /api/v1/conversations/{id}/messages/{msgId}/unread", middleware.WrapFunc(convH.MarkUnread, authMW))
	mux.Handle("GET /api/v1/conversations/{id}/pinned", middleware.WrapFunc(convH.ListPinned, authMW))
	mux.Handle("GET /api/v1/conversations/{id}/files", middleware.WrapFunc(convH.ListFiles, authMW))

	// ------------------------------------------------------------------ Threads (cross-parent)
	if threadH != nil {
		mux.Handle("GET /api/v1/threads", middleware.WrapFunc(threadH.List, authMW))
		mux.Handle("GET /api/v1/threads/{parentType}/{parentID}/{threadRootID}/follow", middleware.WrapFunc(threadH.FollowState, authMW))
		mux.Handle("PUT /api/v1/threads/{parentType}/{parentID}/{threadRootID}/follow", middleware.WrapFunc(threadH.Follow, authMW))
		mux.Handle("DELETE /api/v1/threads/{parentType}/{parentID}/{threadRootID}/follow", middleware.WrapFunc(threadH.Unfollow, authMW))
	}

	// ------------------------------------------------------------------ Drafts
	if draftH != nil {
		mux.Handle("GET /api/v1/drafts", middleware.WrapFunc(draftH.List, authMW))
		mux.Handle("PUT /api/v1/drafts", middleware.WrapFunc(draftH.Upsert, authMW))
		mux.Handle("DELETE /api/v1/drafts/{id}", middleware.WrapFunc(draftH.Delete, authMW))
	}

	// ----------------------------------------------------------- Activity + reminders
	if sm := d.ScheduledMessage; sm != nil {
		mux.Handle("POST /api/v1/scheduled-messages", middleware.WrapFunc(sm.Create, authMW, writeLimit))
		mux.Handle("GET /api/v1/scheduled-messages", middleware.WrapFunc(sm.List, authMW))
		mux.Handle("PATCH /api/v1/scheduled-messages/{id}", middleware.WrapFunc(sm.Update, authMW))
		mux.Handle("DELETE /api/v1/scheduled-messages/{id}", middleware.WrapFunc(sm.Delete, authMW))
		mux.Handle("POST /api/v1/scheduled-messages/{id}/send", middleware.WrapFunc(sm.SendNow, authMW, writeLimit))
	}
	if sharePointH != nil {
		mux.Handle("GET /api/v1/sharepoint/link", middleware.WrapFunc(sharePointH.Link, authMW))
		mux.Handle("POST /api/v1/sharepoint/link/retry", middleware.WrapFunc(sharePointH.Retry, authMW, writeLimit))
		mux.Handle("GET /api/v1/sharepoint/preview", middleware.WrapFunc(sharePointH.Preview, authMW))
		mux.Handle("PUT /api/v1/channels/{id}/office-files", middleware.WrapFunc(sharePointH.UploadOfficeFile, authMW, writeLimit))
		mux.Handle("PUT /api/v1/conversations/{id}/office-files", middleware.WrapFunc(sharePointH.UploadConversationOfficeFile, authMW, writeLimit))
	}

	if activityH != nil {
		mux.Handle("GET /api/v1/activity", middleware.WrapFunc(activityH.Feed, authMW))
		mux.Handle("PUT /api/v1/activity/read", middleware.WrapFunc(activityH.MarkRead, authMW))
		mux.Handle("PUT /api/v1/activity/items/read", middleware.WrapFunc(activityH.SetItemsRead, authMW, writeLimit))
		mux.Handle("POST /api/v1/activity/items/remove", middleware.WrapFunc(activityH.RemoveItems, authMW, writeLimit))
		mux.Handle("POST /api/v1/reminders", middleware.WrapFunc(activityH.CreateReminder, authMW, writeLimit))
		mux.Handle("GET /api/v1/reminders", middleware.WrapFunc(activityH.ListReminders, authMW))
		mux.Handle("PATCH /api/v1/reminders/{id}", middleware.WrapFunc(activityH.UpdateReminder, authMW, writeLimit))
		mux.Handle("DELETE /api/v1/reminders/{id}", middleware.WrapFunc(activityH.CancelReminder, authMW))
	}

	// ------------------------------------------------------------------ Slash commands
	if commandH != nil {
		mux.Handle("GET /api/v1/commands", middleware.WrapFunc(commandH.List, authMW))
		// Runs post messages into chats, so they share the per-user write limit.
		mux.Handle("POST /api/v1/commands/run", middleware.WrapFunc(commandH.Run, authMW, writeLimit))
	}

	// ------------------------------------------------------------------ Sidebar (per-user)
	if sidebarH != nil {
		mux.Handle("PUT /api/v1/channels/{id}/favorite", middleware.WrapFunc(sidebarH.SetFavorite, authMW))
		mux.Handle("PUT /api/v1/channels/{id}/category", middleware.WrapFunc(sidebarH.SetCategory, authMW))
		mux.Handle("PUT /api/v1/conversations/{id}/favorite", middleware.WrapFunc(sidebarH.SetConversationFavorite, authMW))
		mux.Handle("PUT /api/v1/conversations/{id}/category", middleware.WrapFunc(sidebarH.SetConversationCategory, authMW))
		mux.Handle("GET /api/v1/sidebar/categories", middleware.WrapFunc(sidebarH.ListCategories, authMW))
		mux.Handle("POST /api/v1/sidebar/categories", middleware.WrapFunc(sidebarH.CreateCategory, authMW))
		mux.Handle("PATCH /api/v1/sidebar/categories/{id}", middleware.WrapFunc(sidebarH.UpdateCategory, authMW))
		mux.Handle("DELETE /api/v1/sidebar/categories/{id}", middleware.WrapFunc(sidebarH.DeleteCategory, authMW))
		// Event-shaped reorders: the client reports the drop ("X after A");
		// the server owns every resulting position.
		mux.Handle("PUT /api/v1/sidebar/move", middleware.WrapFunc(sidebarH.Move, authMW))
		mux.Handle("PUT /api/v1/sidebar/categories/{id}/move", middleware.WrapFunc(sidebarH.MoveCategory, authMW))
	}

	// ------------------------------------------------------------------ Uploads
	if uploadH != nil {
		mux.Handle("POST /api/v1/uploads/url", middleware.WrapFunc(uploadH.CreateUploadURL, authMW))
	}

	// ------------------------------------------------------------------ Attachments
	if attachmentH != nil {
		// Streams (downloads, video): exempt from the request budget below and
		// bounded by write progress instead of a fixed timeout.
		mux.Handle("GET /api/v1/media/{token}/{filename...}", middleware.WrapFunc(attachmentH.Media, middleware.ProgressDeadline(streamIdleTimeout)))
		// The same media token, as the HTML-attachment preview's own document.
		mux.Handle("GET "+htmlPreviewRoutePrefix+"{token}/{filename...}", middleware.WrapFunc(attachmentH.HTMLPreview, middleware.ProgressDeadline(streamIdleTimeout)))
		mux.Handle("POST /api/v1/attachments/url", middleware.WrapFunc(attachmentH.CreateUploadURL, authMW))
		mux.Handle("POST /api/v1/attachments/{id}/upload-request", middleware.WrapFunc(attachmentH.SignUploadRequest, authMW))
		mux.Handle("POST /api/v1/attachments/{id}/process", middleware.WrapFunc(attachmentH.ProcessUpload, authMW))
		mux.Handle("POST /api/v1/attachments/{id}/poster", middleware.WrapFunc(attachmentH.SetPoster, authMW, writeLimit))
		// Reads can make the server fetch and thumbnail a stored object, so
		// they are limited per user too (generously: a channel's images).
		attachmentReadLimit := middleware.RateLimitPerUser(d.RateLimiter, middleware.PerMinute("attachment-read", 600, 600))
		mux.Handle("GET /api/v1/attachments", middleware.WrapFunc(attachmentH.List, authMW, attachmentReadLimit))
		mux.Handle("GET /api/v1/attachments/{id}", middleware.WrapFunc(attachmentH.Get, authMW, attachmentReadLimit))
		mux.Handle("DELETE /api/v1/attachments/{id}", middleware.WrapFunc(attachmentH.Delete, authMW))
	}

	// ------------------------------------------------------------------ Custom emojis
	if emojiH != nil {
		mux.Handle("GET /api/v1/emojis", middleware.WrapFunc(emojiH.List, authMW))
		mux.Handle("POST /api/v1/emojis", middleware.WrapFunc(emojiH.Create, authMW))
		mux.Handle("GET /api/v1/emojis/frequent", middleware.WrapFunc(emojiH.ListFrequent, authMW))
		mux.Handle("POST /api/v1/emojis/frequent", middleware.WrapFunc(emojiH.RecordFrequent, authMW))
		mux.Handle("DELETE /api/v1/emojis/{name}", middleware.WrapFunc(emojiH.Delete, authMW))
	}

	// ------------------------------------------------------------------ Presence
	if presenceH != nil {
		mux.Handle("GET /api/v1/presence", middleware.WrapFunc(presenceH.List, authMW))
	}

	// ------------------------------------------------------------------ Search
	if searchH != nil {
		mux.Handle("GET /api/v1/search/users", middleware.WrapFunc(searchH.SearchUsers, authMW))
		mux.Handle("GET /api/v1/search/channels", middleware.WrapFunc(searchH.SearchChannels, authMW))
		mux.Handle("GET /api/v1/search/messages", middleware.WrapFunc(searchH.SearchMessages, authMW))
		mux.Handle("GET /api/v1/search/files", middleware.WrapFunc(searchH.SearchFiles, authMW))
	}

	// ------------------------------------------------------------------ Admin / settings
	if adminH != nil {
		// GET is open to any authenticated user — the upload UI shows
		// the current limits before posting. PUT enforces admin-only
		// inside the handler.
		mux.Handle("GET /api/v1/admin/settings", middleware.WrapFunc(adminH.GetSettings, authMW))
		mux.Handle("PUT /api/v1/admin/settings", middleware.WrapFunc(adminH.UpdateSettings, authMW))
		mux.Handle("PUT /api/v1/admin/agent-models", middleware.WrapFunc(adminH.SetAgentModels, authMW))
		mux.Handle("GET /api/v1/admin/search/status", middleware.WrapFunc(adminH.SearchStatus, authMW))
		mux.Handle("GET /api/v1/admin/push-stats", middleware.WrapFunc(adminH.PushStats, authMW))
		// Mail diagnostics: read the effective transport, and send a real
		// message through it to verify the settings.
		mux.Handle("GET /api/v1/admin/email", middleware.WrapFunc(adminH.EmailStatus, authMW))
		mux.Handle("POST /api/v1/admin/email/test", middleware.WrapFunc(adminH.SendTestEmail, authMW))
		mux.Handle("POST /api/v1/admin/search/reindex", middleware.WrapFunc(adminH.StartSearchReindex, authMW))
		mux.Handle("POST /api/v1/admin/search/rebuild-mapping", middleware.WrapFunc(adminH.StartSearchMappingRebuild, authMW))
	}
	if webhookH != nil {
		// Despite the path, not admin-only: anyone but a guest manages their
		// own webhooks, an admin everyone's (the service decides).
		mux.Handle("GET /api/v1/admin/webhooks", middleware.WrapFunc(webhookH.List, authMW))
		mux.Handle("POST /api/v1/admin/webhooks", middleware.WrapFunc(webhookH.Create, authMW, writeLimit))
		mux.Handle("POST /api/v1/admin/webhooks/preview", middleware.WrapFunc(webhookH.Preview, authMW, writeLimit))
		mux.Handle("PATCH /api/v1/admin/webhooks/{id}", middleware.WrapFunc(webhookH.Update, authMW, writeLimit))
		mux.Handle("DELETE /api/v1/admin/webhooks/{id}", middleware.WrapFunc(webhookH.Delete, authMW, writeLimit))
		mux.Handle("PUT /api/v1/admin/webhooks/{id}/templates/{key}", middleware.WrapFunc(webhookH.SaveTemplate, authMW, writeLimit))
		mux.Handle("DELETE /api/v1/admin/webhooks/{id}/templates/{key}", middleware.WrapFunc(webhookH.DeleteTemplate, authMW, writeLimit))
		// Public webhook ingress: throttle per IP to blunt ID-enumeration and
		// spam amplification (a touch higher than the auth limit since busy
		// integrations legitimately post more often).
		mux.Handle("POST /hooks/{id}", middleware.WrapFunc(webhookH.Execute, middleware.RateLimit(d.RateLimiter, middleware.PerMinute("webhook", 60, 60))))
		// Rich webhooks have their own URL, so the classic one above never
		// runs anything but the classic path.
		mux.Handle("POST /hooks/v2/{id}", middleware.WrapFunc(webhookH.ExecuteRich, middleware.RateLimit(d.RateLimiter, middleware.PerMinute("webhook", 60, 60))))
	}
	if ixH := d.Interaction; ixH != nil {
		// App interactivity, set up by whoever manages the webhook.
		mux.Handle("GET /api/v1/admin/webhooks/{id}/interactivity", middleware.WrapFunc(ixH.Status, authMW))
		mux.Handle("PUT /api/v1/admin/webhooks/{id}/interactivity/request-url", middleware.WrapFunc(ixH.SetRequestURL, authMW, writeLimit))
		mux.Handle("POST /api/v1/admin/webhooks/{id}/interactivity/bot-token", middleware.WrapFunc(ixH.RotateBotToken, authMW, writeLimit))
		mux.Handle("POST /api/v1/admin/webhooks/{id}/interactivity/signing-secret", middleware.WrapFunc(ixH.RotateSigningSecret, authMW, writeLimit))
		mux.Handle("PUT /api/v1/admin/webhooks/{id}/interactivity/email-sharing", middleware.WrapFunc(ixH.SetEmailSharing, authMW, writeLimit))
		mux.Handle("PUT /api/v1/admin/webhooks/{id}/interactivity/paused", middleware.WrapFunc(ixH.SetPaused, authMW, writeLimit))
		mux.Handle("POST /api/v1/admin/webhooks/{id}/interactivity/test", middleware.WrapFunc(ixH.SendTest, authMW, writeLimit))
		// Apps' answers to clicks: no session, the URL's token is the
		// credential; throttled per IP like the webhook ingress.
		mux.Handle("POST /api/v1/apps/respond/{token}", middleware.WrapFunc(ixH.Respond, middleware.RateLimit(d.RateLimiter, middleware.PerMinute("respond", 60, 60))))
		// Apps' calls: no session, the bot token is the credential, and each
		// app has its own budget (InteractionService.AuthenticateApp).
		// A per-IP limit in front keeps unauthenticated calls cheap.
		appIP := middleware.RateLimit(d.RateLimiter, middleware.PerMinute("appapi-ip", 600, 120))
		mux.Handle("POST /api/v1/apps/views.open", middleware.WrapFunc(ixH.ViewsOpen, appIP))
		mux.Handle("POST /api/v1/apps/views.update", middleware.WrapFunc(ixH.ViewsUpdate, appIP))
		mux.Handle("POST /api/v1/apps/views.push", middleware.WrapFunc(ixH.ViewsPush, appIP))
		mux.Handle("POST /api/v1/apps/messages.update", middleware.WrapFunc(ixH.MessagesUpdate, appIP))
		// A person's forms.
		mux.Handle("POST /api/v1/views/{id}/submit", middleware.WrapFunc(ixH.SubmitView, authMW, writeLimit))
		mux.Handle("POST /api/v1/views/{id}/close", middleware.WrapFunc(ixH.CloseView, authMW, writeLimit))
		mux.Handle("POST /api/v1/views/{id}/actions", middleware.WrapFunc(ixH.ViewAction, authMW, writeLimit))
		mux.Handle("POST /api/v1/admin/webhooks/preview-view", middleware.WrapFunc(ixH.PreviewView, authMW, writeLimit))
	}
	if userGroupH != nil {
		// Every member reads groups; managing them is the service's call.
		mux.Handle("GET /api/v1/usergroups", middleware.WrapFunc(userGroupH.List, authMW))
		mux.Handle("GET /api/v1/usergroups/{id}", middleware.WrapFunc(userGroupH.Get, authMW))
		mux.Handle("POST /api/v1/usergroups/{id}/enable", middleware.WrapFunc(userGroupH.Enable, authMW, writeLimit))
		mux.Handle("POST /api/v1/usergroups/{id}/disable", middleware.WrapFunc(userGroupH.Disable, authMW, writeLimit))
		mux.Handle("GET /api/v1/usergroup-permissions", middleware.WrapFunc(userGroupH.Permissions, authMW))
		mux.Handle("GET /api/v1/usergroup-sync", middleware.WrapFunc(userGroupH.SyncStatus, authMW))
		mux.Handle("POST /api/v1/usergroup-sync", middleware.WrapFunc(userGroupH.SyncNow, authMW, writeLimit))
		mux.Handle("GET /api/v1/users/{id}/usergroups", middleware.WrapFunc(userGroupH.ForUser, authMW))
	}
	if botH != nil {
		// Admin-only (the service decides).
		mux.Handle("GET /api/v1/admin/bots", middleware.WrapFunc(botH.List, authMW))
		mux.Handle("POST /api/v1/admin/bots", middleware.WrapFunc(botH.Create, authMW, writeLimit))
		mux.Handle("PATCH /api/v1/admin/bots/{id}", middleware.WrapFunc(botH.Update, authMW, writeLimit))
		mux.Handle("DELETE /api/v1/admin/bots/{id}", middleware.WrapFunc(botH.Delete, authMW, writeLimit))
		mux.Handle("POST /api/v1/admin/bots/{id}/enable", middleware.WrapFunc(botH.Enable, authMW, writeLimit))
		mux.Handle("POST /api/v1/admin/bots/{id}/disable", middleware.WrapFunc(botH.Disable, authMW, writeLimit))
		mux.Handle("GET /api/v1/admin/bots/{id}/tokens", middleware.WrapFunc(botH.ListTokens, authMW))
		mux.Handle("POST /api/v1/admin/bots/{id}/tokens", middleware.WrapFunc(botH.CreateToken, authMW, writeLimit))
		mux.Handle("DELETE /api/v1/admin/bots/{id}/tokens/{tokenID}", middleware.WrapFunc(botH.RevokeToken, authMW, writeLimit))
	}
	if mattermostH != nil {
		// The Mattermost-compatible API, for bots and their tokens only. Every
		// request costs a token lookup, so unauthenticated floods are capped
		// per IP; writes spend the bot's write budget like a person's sends.
		mmLimit := middleware.RateLimit(d.RateLimiter, middleware.PerMinute("mattermost-api", 600, 600))
		mmAuth := mattermostH.Authenticate
		mux.Handle("GET /api/v4/users/me", middleware.WrapFunc(mattermostH.Me, mmLimit, mmAuth))
		mux.Handle("GET /api/v4/users/email/{email}", middleware.WrapFunc(mattermostH.UserByEmail, mmLimit, mmAuth))
		mux.Handle("POST /api/v4/channels", middleware.WrapFunc(mattermostH.CreateChannel, mmLimit, mmAuth, writeLimit))
		mux.Handle("POST /api/v4/channels/direct", middleware.WrapFunc(mattermostH.CreateDirectChannel, mmLimit, mmAuth, writeLimit))
		mux.Handle("POST /api/v4/channels/{channel_id}/members", middleware.WrapFunc(mattermostH.AddChannelMember, mmLimit, mmAuth, writeLimit))
		mux.Handle("POST /api/v4/files", middleware.WrapFunc(mattermostH.UploadFile, mmLimit, mmAuth, writeLimit))
		mux.Handle("POST /api/v4/posts", middleware.WrapFunc(mattermostH.CreatePost, mmLimit, mmAuth, writeLimit))
	}

	// ------------------------------------------------------------------ Agents
	// Three token audiences, three middlewares: interactive sessions for the
	// SPA surface, runner-scoped tokens for ex-runner, run-scoped tokens for
	// one run's MCP tool calls. Each middleware accepts exactly its own scope,
	// so a leaked machine token can't reach the wrong API. Runner tokens are
	// also checked against their RunnerToken row on every request — that is
	// what lets one install be revoked on its own.
	runnerMW := middleware.AuthRunner(jwtMgr, d.RunnerToken.Checker())
	if d.Agent != nil {
		mux.Handle("GET /api/v1/agents", middleware.WrapFunc(d.Agent.List, authMW))
		mux.Handle("POST /api/v1/agents", middleware.WrapFunc(d.Agent.CreateAgent, authMW, middleware.RequireSystemRole(model.SystemRoleAdmin), writeLimit))
		mux.Handle("PATCH /api/v1/agents/{slug}", middleware.WrapFunc(d.Agent.RenameAgent, authMW, middleware.RequireSystemRole(model.SystemRoleAdmin), writeLimit))
		mux.Handle("PATCH /api/v1/agents/{slug}/prefs", middleware.WrapFunc(d.Agent.UpdatePrefs, authMW))
		mux.Handle("GET /api/v1/agents/{slug}/overrides", middleware.WrapFunc(d.Agent.CountOverrides, authMW, middleware.RequireSystemRole(model.SystemRoleAdmin)))
		mux.Handle("DELETE /api/v1/agents/{slug}/overrides", middleware.WrapFunc(d.Agent.ResetOverrides, authMW, middleware.RequireSystemRole(model.SystemRoleAdmin), writeLimit))
		mux.Handle("GET /api/v1/runs/thread", middleware.WrapFunc(d.Agent.ThreadTimeline, authMW))
		mux.Handle("GET /api/v1/runs/{id}", middleware.WrapFunc(d.Agent.Timeline, authMW))
		mux.Handle("GET /api/v1/runs/{id}/artifacts/{artifactID}", middleware.WrapFunc(d.Agent.GetArtifact, authMW))
		mux.Handle("POST /api/v1/runs/{id}/approvals/{approvalID}", middleware.WrapFunc(d.Agent.DecideApproval, authMW, writeLimit))
		mux.Handle("GET /api/v1/approvals/pending", middleware.WrapFunc(d.Agent.PendingApprovals, authMW))
		mux.Handle("POST /api/v1/runs/{id}/stop", middleware.WrapFunc(d.Agent.StopRun, authMW, writeLimit))
		mux.Handle("GET /api/v1/agents/{slug}/subscriptions", middleware.WrapFunc(d.Agent.ListSubscriptions, authMW))
		mux.Handle("POST /api/v1/agents/{slug}/subscriptions", middleware.WrapFunc(d.Agent.CreateSubscription, authMW, writeLimit))
		mux.Handle("PATCH /api/v1/agents/{slug}/subscriptions/{parentID}/{id}", middleware.WrapFunc(d.Agent.UpdateSubscription, authMW, writeLimit))
		mux.Handle("DELETE /api/v1/agents/{slug}/subscriptions/{parentID}/{id}", middleware.WrapFunc(d.Agent.DeleteSubscription, authMW, writeLimit))
		mux.Handle("GET /api/v1/channels/{id}/watchers", middleware.WrapFunc(d.Agent.ListParentWatchers, authMW))
		mux.Handle("GET /api/v1/conversations/{id}/watchers", middleware.WrapFunc(d.Agent.ListParentWatchers, authMW))
		mux.Handle("POST /api/v1/watchers/{parentID}/{id}/catchup", middleware.WrapFunc(d.Agent.DecideCatchUp, authMW, writeLimit))
		mux.Handle("GET /api/v1/skills", middleware.WrapFunc(d.Agent.ListSkills, authMW))
		mux.Handle("POST /api/v1/skills", middleware.WrapFunc(d.Agent.CreateSkill, authMW, writeLimit))
		mux.Handle("PATCH /api/v1/skills/{id}", middleware.WrapFunc(d.Agent.UpdateSkill, authMW, writeLimit))
		mux.Handle("DELETE /api/v1/skills/{id}", middleware.WrapFunc(d.Agent.DeleteSkill, authMW, writeLimit))
	}
	if d.RunnerToken != nil {
		// Pairing: the signed-in browser approves, the CLI redeems. The
		// exchange is public (the CLI has no session yet), so it is
		// throttled per IP like the other credential endpoints; a code is
		// single-use and worthless without its PKCE verifier anyway.
		mux.Handle("POST /api/v1/runner-tokens/grants", middleware.WrapFunc(d.RunnerToken.CreateGrant, authMW, writeLimit))
		mux.Handle("POST /api/v1/runner-tokens/exchange", middleware.WrapFunc(d.RunnerToken.Exchange, credentialLimit("runner-exchange")))
		mux.Handle("GET /api/v1/runner-tokens", middleware.WrapFunc(d.RunnerToken.List, authMW))
		mux.Handle("DELETE /api/v1/runner-tokens/{id}", middleware.WrapFunc(d.RunnerToken.Revoke, authMW, writeLimit))
		mux.Handle("POST /api/v1/runner-tokens/workbench", middleware.WrapFunc(d.RunnerToken.ConnectWorkbench, authMW, writeLimit))
		mux.Handle("GET /api/v1/runner-tokens/workbench", middleware.WrapFunc(d.RunnerToken.WorkbenchStatus, authMW))
		mux.Handle("POST /api/v1/agent/runner/renew", middleware.WrapFunc(d.RunnerToken.Renew, runnerMW))
		mux.Handle("POST /api/v1/agent/runner/revoke", middleware.WrapFunc(d.RunnerToken.RevokeSelf, runnerMW))
	}
	if d.AgentRunner != nil {
		mux.Handle("POST /api/v1/agent/runner/register", middleware.WrapFunc(d.AgentRunner.Register, runnerMW))
		mux.Handle("POST /api/v1/agent/runner/claim", middleware.WrapFunc(d.AgentRunner.Claim, runnerMW))
		mux.Handle("POST /api/v1/agent/runner/heartbeat", middleware.WrapFunc(d.AgentRunner.Heartbeat, runnerMW))
		mux.Handle("POST /api/v1/agent/runner/runs/{id}/events", middleware.WrapFunc(d.AgentRunner.Events, runnerMW))
		mux.Handle("POST /api/v1/agent/runner/runs/{id}/complete", middleware.WrapFunc(d.AgentRunner.Complete, runnerMW))
		mux.Handle("POST /api/v1/agent/runner/runs/{id}/fail", middleware.WrapFunc(d.AgentRunner.Fail, runnerMW))
	}
	if d.Connector != nil {
		mux.Handle("GET /api/v1/connectors", middleware.WrapFunc(d.Connector.List, authMW))
		mux.Handle("POST /api/v1/connectors", middleware.WrapFunc(d.Connector.Ingest, authMW, middleware.RequireSystemRole(model.SystemRoleAdmin), writeLimit))
		mux.Handle("POST /api/v1/connectors/sync", middleware.WrapFunc(d.Connector.Sync, authMW, middleware.RequireSystemRole(model.SystemRoleAdmin), writeLimit))
		mux.Handle("POST /api/v1/connectors/{slug}/install", middleware.WrapFunc(d.Connector.Install, authMW, writeLimit))
		mux.Handle("PATCH /api/v1/connectors/{slug}/install", middleware.WrapFunc(d.Connector.UpdateInstall, authMW, writeLimit))
		mux.Handle("POST /api/v1/connectors/{slug}/verify", middleware.WrapFunc(d.Connector.VerifyInstall, authMW, writeLimit))
		mux.Handle("DELETE /api/v1/connectors/{slug}/install", middleware.WrapFunc(d.Connector.Uninstall, authMW, writeLimit))
	}
	if d.AgentRunTool != nil {
		// A run token acts with its invoker's access: it dies with the
		// invoker's account, like a session does.
		runMW := middleware.AuthScope(jwtMgr, model.TokenScopeRun)
		if userH != nil && userH.userSvc != nil {
			runMW = middleware.AuthScopeWithUserStatus(jwtMgr, model.TokenScopeRun, userH.userSvc)
		}
		if d.Connector != nil {
			// Runner pulls the invoker's installed connectors (docs + tokens)
			// at run start — run-token scoped, so a run only sees the
			// connectors of the person it acts for.
			mux.Handle("GET /api/v1/agent/run/connectors", middleware.WrapFunc(d.Connector.RunnerConnectors, runMW))
			mux.Handle("POST /api/v1/agent/run/use-connector", middleware.WrapFunc(d.Connector.UseConnector, runMW, writeLimit))
		}
		// Agent posts share the per-user write limit so a runaway agent can't
		// out-post a human (keyed by the invoker's user id from the token).
		mux.Handle("POST /api/v1/agent/run/messages", middleware.WrapFunc(d.AgentRunTool.PostMessage, runMW, writeLimit))
		if d.AgentRunTool.attachments != nil {
			// Files: the invoking message's attachments down to the runner,
			// and the agent's own files up for its posts.
			mux.Handle("GET /api/v1/agent/run/attachments/{id}", middleware.WrapFunc(d.AgentRunTool.DownloadAttachment, runMW, middleware.ProgressDeadline(streamIdleTimeout)))
			mux.Handle("POST /api/v1/agent/run/attachments", middleware.WrapFunc(d.AgentRunTool.UploadAttachment, runMW, writeLimit))
		}
		mux.Handle("GET /api/v1/agent/run/thread", middleware.WrapFunc(d.AgentRunTool.GetThread, runMW))
		mux.Handle("GET /api/v1/agent/run/context", middleware.WrapFunc(d.AgentRunTool.GetContext, runMW))
		mux.Handle("POST /api/v1/agent/run/context", middleware.WrapFunc(d.AgentRunTool.WriteContext, runMW, writeLimit))
		mux.Handle("POST /api/v1/agent/run/state", middleware.WrapFunc(d.AgentRunTool.SetState, runMW))
		mux.Handle("POST /api/v1/agent/run/memory", middleware.WrapFunc(d.AgentRunTool.UpdateMemory, runMW, writeLimit))
		mux.Handle("POST /api/v1/agent/run/claims", middleware.WrapFunc(d.AgentRunTool.ClaimTask, runMW, writeLimit))
		mux.Handle("POST /api/v1/agent/run/approvals", middleware.WrapFunc(d.AgentRunTool.RequestApproval, runMW, writeLimit))
		mux.Handle("POST /api/v1/agent/run/propose-reply", middleware.WrapFunc(d.AgentRunTool.ProposeReply, runMW, writeLimit))
		mux.Handle("GET /api/v1/agent/run/approvals/{id}", middleware.WrapFunc(d.AgentRunTool.GetApproval, runMW))
		mux.Handle("POST /api/v1/agent/run/artifacts", middleware.WrapFunc(d.AgentRunTool.PublishArtifact, runMW, writeLimit))
		mux.Handle("GET /api/v1/agent/run/skills", middleware.WrapFunc(d.AgentRunTool.ListSkills, runMW))
		mux.Handle("POST /api/v1/agent/run/skills/{id}", middleware.WrapFunc(d.AgentRunTool.InvokeSkill, runMW))
		mux.Handle("POST /api/v1/agent/run/link-message", middleware.WrapFunc(d.AgentRunTool.LinkMessage, runMW))
		mux.Handle("GET /api/v1/agent/run/schedules", middleware.WrapFunc(d.AgentRunTool.ListSchedules, runMW))
		mux.Handle("POST /api/v1/agent/run/schedules", middleware.WrapFunc(d.AgentRunTool.CreateSchedule, runMW, writeLimit))
		mux.Handle("DELETE /api/v1/agent/run/schedules/{id}", middleware.WrapFunc(d.AgentRunTool.DeleteSchedule, runMW, writeLimit))
		if d.CodingTask != nil {
			// Coding tasks (plan-coding-agent.md): the run-scoped task tools…
			mux.Handle("POST /api/v1/agent/run/coding-task", middleware.WrapFunc(d.CodingTask.Create, runMW, writeLimit))
			mux.Handle("POST /api/v1/agent/run/coding-task/report", middleware.WrapFunc(d.CodingTask.Report, runMW, writeLimit))
			mux.Handle("POST /api/v1/agent/run/coding-task/test-plan", middleware.WrapFunc(d.CodingTask.TestPlan, runMW, writeLimit))
			mux.Handle("POST /api/v1/agent/run/coding-task/request-mr", middleware.WrapFunc(d.CodingTask.RequestMR, runMW, writeLimit))
			// …and the human surface (task card, sign-off, steering).
			mux.Handle("GET /api/v1/coding-tasks/{id}", middleware.WrapFunc(d.CodingTask.Get, authMW))
			mux.Handle("POST /api/v1/coding-tasks/{id}/signoff", middleware.WrapFunc(d.CodingTask.SignOff, authMW, writeLimit))
			mux.Handle("POST /api/v1/coding-tasks/{id}/close", middleware.WrapFunc(d.CodingTask.Close, authMW, writeLimit))
			mux.Handle("PATCH /api/v1/coding-tasks/{id}", middleware.WrapFunc(d.CodingTask.SetSteering, authMW, writeLimit))
			mux.Handle("GET /api/v1/channels/{id}/coding-tasks", middleware.WrapFunc(d.CodingTask.ListByChannel, authMW))
			mux.Handle("GET /api/v1/coding-projects", middleware.WrapFunc(d.CodingTask.ListProjects, authMW))
		}
		if d.Project != nil {
			// Projects page (plan-projects-design.md).
			mux.Handle("GET /api/v1/projects", middleware.WrapFunc(d.Project.List, authMW))
			mux.Handle("GET /api/v1/project-source", middleware.WrapFunc(d.Project.Source, authMW))
			mux.Handle("POST /api/v1/project-source/sync", middleware.WrapFunc(d.Project.Sync, authMW, writeLimit))
			mux.Handle("POST /api/v1/projects", middleware.WrapFunc(d.Project.Create, authMW, writeLimit))
			mux.Handle("GET /api/v1/projects/{key}", middleware.WrapFunc(d.Project.Get, authMW))
			mux.Handle("PATCH /api/v1/projects/{key}", middleware.WrapFunc(d.Project.Update, authMW, writeLimit))
			mux.Handle("DELETE /api/v1/projects/{key}", middleware.WrapFunc(d.Project.Delete, authMW, writeLimit))
			mux.Handle("POST /api/v1/projects/{key}/screens", middleware.WrapFunc(d.Project.AddScreen, authMW, writeLimit))
			mux.Handle("PATCH /api/v1/projects/{key}/screens/{id}", middleware.WrapFunc(d.Project.UpdateScreen, authMW, writeLimit))
			mux.Handle("DELETE /api/v1/projects/{key}/screens/{id}", middleware.WrapFunc(d.Project.DeleteScreen, authMW, writeLimit))
		}
		if d.AgentRunTool.workspace != nil {
			// Ex-wide tools: everything the INVOKER could do, done as the agent.
			mux.Handle("GET /api/v1/agent/run/channels", middleware.WrapFunc(d.AgentRunTool.ListChannels, runMW))
			mux.Handle("POST /api/v1/agent/run/channels", middleware.WrapFunc(d.AgentRunTool.CreateChannel, runMW, writeLimit))
			mux.Handle("POST /api/v1/agent/run/channels/{id}/join", middleware.WrapFunc(d.AgentRunTool.JoinChannel, runMW, writeLimit))
			mux.Handle("GET /api/v1/agent/run/channels/{id}/messages", middleware.WrapFunc(d.AgentRunTool.ReadChannel, runMW))
			mux.Handle("POST /api/v1/agent/run/channels/{id}/messages", middleware.WrapFunc(d.AgentRunTool.PostToChannel, runMW, writeLimit))
			mux.Handle("GET /api/v1/agent/run/channels/{id}/pins", middleware.WrapFunc(d.AgentRunTool.ReadPins, runMW))
			mux.Handle("GET /api/v1/agent/run/search", middleware.WrapFunc(d.AgentRunTool.SearchWorkspace, runMW))
			mux.Handle("POST /api/v1/agent/run/reactions", middleware.WrapFunc(d.AgentRunTool.React, runMW, writeLimit))
			mux.Handle("GET /api/v1/agent/run/users", middleware.WrapFunc(d.AgentRunTool.ListUsers, runMW))
			mux.Handle("POST /api/v1/agent/run/dm", middleware.WrapFunc(d.AgentRunTool.SendDM, runMW, writeLimit))
			mux.Handle("GET /api/v1/agent/run/dm/{userID}/messages", middleware.WrapFunc(d.AgentRunTool.ReadDM, runMW))
			mux.Handle("POST /api/v1/agent/run/reminders", middleware.WrapFunc(d.AgentRunTool.SetReminder, runMW, writeLimit))
			mux.Handle("GET /api/v1/agent/run/reminders", middleware.WrapFunc(d.AgentRunTool.ListReminders, runMW))
			mux.Handle("DELETE /api/v1/agent/run/reminders/{id}", middleware.WrapFunc(d.AgentRunTool.CancelReminder, runMW, writeLimit))
			mux.Handle("POST /api/v1/agent/run/pins", middleware.WrapFunc(d.AgentRunTool.PinMessage, runMW, writeLimit))
			mux.Handle("POST /api/v1/agent/run/notify", middleware.WrapFunc(d.AgentRunTool.NotifyOwner, runMW, writeLimit))
		}
	}
	if d.Context != nil {
		mux.Handle("GET /api/v1/context/{parentType}/{parentID}", middleware.WrapFunc(d.Context.List, authMW))
		mux.Handle("POST /api/v1/context/{parentType}/{parentID}", middleware.WrapFunc(d.Context.Create, authMW, writeLimit))
		mux.Handle("PATCH /api/v1/context/{parentType}/{parentID}/{itemID}", middleware.WrapFunc(d.Context.SetPinned, authMW, writeLimit))
		mux.Handle("DELETE /api/v1/context/{parentType}/{parentID}/{itemID}", middleware.WrapFunc(d.Context.Delete, authMW, writeLimit))
	}

	// ------------------------------------------------------------------ WebSocket
	// Browsers can't set an Authorization header on a WebSocket, so the
	// upgrade authenticates with a single-use ticket minted here (authed +
	// per-user rate limited on its OWN counter — sharing the write limiter's
	// let a burst of sends lock a user out of reconnecting, and a user
	// without a socket gets no desktop alerts). The upgrade route itself gets
	// a per-IP limit that runs BEFORE authentication, so failed ticket
	// guesses count, sized for a whole office reconnecting through one NAT
	// after a deploy. Only a ticket authenticates the upgrade.
	mux.Handle("POST /api/v1/ws/ticket", middleware.WrapFunc(wsH.MintTicket, authMW, middleware.RateLimitPerUser(d.RateLimiter, middleware.PerMinute("ws-ticket", 30, 30))))
	mux.Handle("GET /api/v1/ws", middleware.WrapFunc(wsH.Connect, middleware.RateLimit(d.RateLimiter, middleware.PerMinute("ws-upgrade", 300, 600)), wsH.UpgradeAuth))

	// ------------------------------------------------------------------ SPA
	var scriptHashes []string
	if frontendFS != nil {
		spa := newSPAHandler(frontendFS, appVersion, d.SentryFrontend)
		scriptHashes = spa.scriptHashes
		mux.Handle("/", spa)
	}

	var base http.Handler = mux
	if appVersion != "" {
		base = appVersionHeader(base, appVersion)
	}

	// Apply global middleware: SecurityHeaders, CORS, RequestID, Logging,
	// response compression (not for media streams or the WebSocket), and a 30s
	// per-request timeout (skips the WebSocket upgrade and the streaming
	// routes) so a hung dependency can't pin a request goroutine forever.
	handler := middleware.Wrap(base,
		middleware.SecurityHeadersWithOptions(d.cspOptions(scriptHashes)),
		middleware.CORS(allowOrigins...),
		middleware.RequestID,
		middleware.Logging(!d.DisableAccessLog),
		middleware.Compress(mediaRoutePrefix),
		middleware.RequestTimeout(30*time.Second, streamingRoutePrefixes...),
	)

	return handler
}

// Streaming routes: their bodies outlast any fixed request budget, so they
// skip RequestTimeout and carry a ProgressDeadline instead — a client that
// stops reading for streamIdleTimeout is cut off, one that keeps reading is
// not.
const (
	mediaRoutePrefix  = "/api/v1/media/"
	streamIdleTimeout = time.Minute
)

var streamingRoutePrefixes = []string{mediaRoutePrefix, htmlPreviewRoutePrefix, "/api/v1/agent/run/attachments/"}

func appVersionHeader(next http.Handler, version string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(AppVersionHeaderName, version)
		next.ServeHTTP(w, r)
	})
}

// spaHandler serves the embedded SPA. Static asset requests pass through
// to http.FileServer; navigations land on a pre-built index.html augmented
// with an app-version meta tag for reload detection and a build-version meta
// tag for display-only release metadata.
type spaHandler struct {
	fs         http.FileSystem
	fileServer http.Handler
	indexHTML  []byte
	// scriptHashes allow indexHTML's inline scripts in the page CSP.
	scriptHashes []string
}

func newSPAHandler(frontendFS fs.FS, version string, sentry SentryFrontendConfig) *spaHandler {
	httpFS := http.FS(frontendFS)
	h := &spaHandler{fs: httpFS, fileServer: http.FileServer(httpFS)}

	if f, err := frontendFS.Open("index.html"); err == nil {
		defer func() { _ = f.Close() }()
		if raw, err := io.ReadAll(f); err == nil {
			meta := []byte(`<meta name="` + AppVersionMetaName + `" content="` + version + `">` +
				`<meta name="` + BuildVersionMetaName + `" content="` + DisplayVersion(version) + `">`)
			if sentry.DSN != "" {
				// html.EscapeString defends the attribute even though the DSN
				// comes from trusted server config.
				meta = append(meta, []byte(`<meta name="`+SentryDSNMetaName+`" content="`+html.EscapeString(sentry.DSN)+`">`)...)
				// Sample rates ride along only when non-zero — absent means
				// off, and none of them mean anything without a DSN.
				for _, rate := range []struct {
					name  string
					value float64
				}{
					{SentryTracesSampleRateMetaName, sentry.TracesSampleRate},
					{SentryReplaySessionSampleRateMetaName, sentry.ReplaySessionSampleRate},
					{SentryReplayErrorSampleRateMetaName, sentry.ReplayErrorSampleRate},
				} {
					if rate.value > 0 {
						meta = append(meta, []byte(`<meta name="`+rate.name+`" content="`+strconv.FormatFloat(rate.value, 'g', -1, 64)+`">`)...)
					}
				}
			}
			// Insert just before </head>; if the marker isn't present
			// (extremely unlikely with Vite output) fall back to the
			// untouched bytes — the API endpoint still reports the
			// version and polling alone is enough for detection.
			if i := bytes.Index(raw, []byte("</head>")); i >= 0 {
				h.indexHTML = append(append(append([]byte{}, raw[:i]...), meta...), raw[i:]...)
			} else {
				h.indexHTML = raw
			}
			// From the exact bytes served: a hash of anything else would
			// block the page's own boot scripts.
			h.scriptHashes = inlineScriptHashes(h.indexHTML)
		}
	}
	return h
}

func (h *spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Don't serve SPA for API or auth routes.
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
		http.NotFound(w, r)
		return
	}

	path := r.URL.Path
	if path == "/" {
		path = "/index.html"
	}

	// SPA navigations (root or unknown route) get the version-augmented
	// index.html. Static assets pass through to http.FileServer.
	if path == "/index.html" || isUnknown(h.fs, path) {
		if h.indexHTML != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(h.indexHTML)
			return
		}
	}

	// The embedded FS has no mod times, so http.FileServer emits neither
	// validators nor freshness info — meaning every client re-downloaded the
	// multi-MB bundle on every app open. On a mobile webview waking its radio
	// that re-fetch regularly stalled, leaving the app blank (nothing cached
	// to fall back on). Vite content-hashes everything under /assets/, so
	// those files are immutable by construction: cache them for a year.
	// A new deploy ships a new hash via the (no-store) index.html above.
	// Other static files (favicon, manifest) are mutable-in-place — give them
	// a short TTL so updates propagate within the hour.
	if strings.HasPrefix(path, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}

	h.fileServer.ServeHTTP(w, r)
}

func isUnknown(httpFS http.FileSystem, path string) bool {
	f, err := httpFS.Open(strings.TrimPrefix(path, "/"))
	if err != nil {
		return true
	}
	_ = f.Close()
	return false
}
