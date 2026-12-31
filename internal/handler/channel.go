package handler

import (
	"context"
	"net/http"

	"github.com/DigitalTolk/ex/internal/middleware"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/paginate"
	"github.com/DigitalTolk/ex/internal/service"
)

// ChannelHandler exposes HTTP endpoints for channel operations.
type ChannelHandler struct {
	channelSvc *service.ChannelService
	messageSvc *service.MessageService
}

// NewChannelHandler creates a ChannelHandler.
func NewChannelHandler(channelSvc *service.ChannelService, messageSvc *service.MessageService) *ChannelHandler {
	return &ChannelHandler{channelSvc: channelSvc, messageSvc: messageSvc}
}

// Create creates a new channel.
func (h *ChannelHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var body struct {
		Name        string            `json:"name"`
		Type        model.ChannelType `json:"type"`
		Description string            `json:"description"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_body", "name is required")
		return
	}
	if body.Type == "" {
		body.Type = model.ChannelTypePublic
	}

	ch, err := h.channelSvc.Create(r.Context(), userID, body.Name, body.Type, body.Description)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, ch)
}

// ConvertConversation turns a group message into a private channel:
// POST /api/v1/conversations/{id}/convert {"name": "..."} → the channel.
func (h *ChannelHandler) ConvertConversation(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_body", "name is required")
		return
	}
	ch, err := h.channelSvc.ConvertGroupConversation(r.Context(), userID, r.PathValue("id"), body.Name)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, ch)
}

// List returns all channels the authenticated user belongs to.
func (h *ChannelHandler) List(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	channels, err := h.channelSvc.ListUserChannels(r.Context(), userID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if channels == nil {
		channels = []*model.UserChannel{}
	}

	writeJSON(w, http.StatusOK, channels)
}

// BrowsePublic returns a paginated list of public channels visible to
// the authenticated user. Guests get only the channels they belong to.
// When a `q` query param is supplied and OpenSearch is configured, the
// handler routes the query through it; otherwise it falls back to the
// paginated DDB scan so the directory's client-side filter still works.
func (h *ChannelHandler) BrowsePublic(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	q := queryParam(r, "q", "")

	if q != "" {
		hits, err := h.channelSvc.SearchPublic(r.Context(), userID, q, queryInt(r, "limit", 50))
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		if hits != nil {
			writeJSON(w, http.StatusOK, hits)
			return
		}
	}

	// Every public channel, paged through internally: the directory, the
	// channel browser and the webhook channel picker filter the whole list.
	// This used to return one page of 50, newest first, and drop the next
	// cursor — so older channels (an import keeps their original dates)
	// were never listed, though search found them.
	channels, err := paginate.All(r.Context(), func(ctx context.Context, cursor string) ([]*model.Channel, string, error) {
		return h.channelSvc.BrowsePublic(ctx, userID, listAllPageSize, cursor)
	}, listAllMaxRounds)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, channels)
}

// isULID returns true if s looks like a ULID (26 chars, Crockford base32).
func isULID(s string) bool {
	if len(s) != 26 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}

// Get returns a channel by ID or slug. If the path param is a 26-char ULID it
// looks up by ID; otherwise it treats the value as a slug.
func (h *ChannelHandler) Get(w http.ResponseWriter, r *http.Request) {
	val := pathParam(r, "id")
	if val == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID or slug is required")
		return
	}
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var ch *model.Channel
	var err error
	if isULID(val) {
		ch, err = h.channelSvc.GetVisibleByID(r.Context(), userID, val)
	} else {
		ch, err = h.channelSvc.GetVisibleBySlug(r.Context(), userID, val)
	}
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, ch)
}

// Update modifies a channel's name or description.
func (h *ChannelHandler) Update(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}

	var body struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	ch, err := h.channelSvc.Update(r.Context(), userID, id, body.Name, body.Description)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, ch)
}

// SetIcon sets or clears ({"icon": ""}) the emoji shown for the channel.
func (h *ChannelHandler) SetIcon(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}
	var body struct {
		Icon string `json:"icon"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	ch, err := h.channelSvc.SetIcon(r.Context(), userID, id, body.Icon)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

// NameAvailable answers whether a channel may be called {name}: the create
// and rename dialogs ask while the name is typed, so a taken name shows
// before submitting. ?channel= is the channel being renamed — its own name
// counts as available to it. Guests can't create channels, so they get no
// answer about which names exist.
func (h *ChannelHandler) NameAvailable(w http.ResponseWriter, r *http.Request) {
	if callerIsGuest(r) {
		writeError(w, http.StatusForbidden, "forbidden", "guests cannot create channels")
		return
	}
	available, err := h.channelSvc.NameAvailable(r.Context(), pathParam(r, "name"), queryParam(r, "channel", ""))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"available": available})
}

// MakePrivate turns a public channel private.
func (h *ChannelHandler) MakePrivate(w http.ResponseWriter, r *http.Request) {
	ch, err := h.channelSvc.MakePrivate(r.Context(), middleware.UserIDFromContext(r.Context()), pathParam(r, "id"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

// Archive marks a channel as archived.
func (h *ChannelHandler) Archive(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}

	if err := h.channelSvc.Archive(r.Context(), userID, id); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Unarchive makes an archived channel writable again.
func (h *ChannelHandler) Unarchive(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}

	if err := h.channelSvc.Unarchive(r.Context(), userID, id); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Join adds the authenticated user to a public channel.
func (h *ChannelHandler) Join(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}

	if err := h.channelSvc.Join(r.Context(), userID, id); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// SetMute toggles the muted flag for the authenticated user on a channel.
// Body: { "muted": true|false }. Mute is a per-user preference and only
// affects notification dispatch, not real-time event delivery.
// MarkRead catches the caller up to the channel's latest message, clearing the
// sidebar unread badge. Idempotent — safe to call on an already-read channel.
func (h *ChannelHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}
	if err := h.channelSvc.MarkChannelRead(r.Context(), userID, id); err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *ChannelHandler) SetMute(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}

	var body struct {
		Muted bool `json:"muted"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	if err := h.channelSvc.SetMute(r.Context(), userID, id, body.Muted); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// SetNotificationPrefs sets the authenticated user's per-channel notification
// overrides. Body is the override object: each field may be omitted/null to
// inherit the account default, or set to an explicit value.
func (h *ChannelHandler) SetNotificationPrefs(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}

	var override model.ChannelNotificationOverride
	if err := readJSON(r, &override); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	if err := h.channelSvc.SetNotificationPrefs(r.Context(), userID, id, override); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Leave removes the authenticated user from a channel.
func (h *ChannelHandler) Leave(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}

	if err := h.channelSvc.Leave(r.Context(), userID, id); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ListMembers returns all members of a channel.
func (h *ChannelHandler) ListMembers(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	members, err := h.channelSvc.ListMembers(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, members)
}

// AddMember adds a user to a channel with a given role.
func (h *ChannelHandler) AddMember(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}

	var body struct {
		UserID string `json:"userID"`
		Role   string `json:"role"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if body.UserID == "" {
		writeError(w, http.StatusBadRequest, "invalid_body", "userID is required")
		return
	}

	role := model.ParseChannelRole(body.Role)
	if err := h.channelSvc.AddMember(r.Context(), userID, id, body.UserID, role); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// RemoveMember removes a user from a channel.
func (h *ChannelHandler) RemoveMember(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	uid := pathParam(r, "uid")
	if id == "" || uid == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID and user ID are required")
		return
	}

	if err := h.channelSvc.RemoveMember(r.Context(), userID, id, uid); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UpdateMemberRole changes a member's role in a channel.
func (h *ChannelHandler) UpdateMemberRole(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	uid := pathParam(r, "uid")
	if id == "" || uid == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID and user ID are required")
		return
	}

	var body struct {
		Role string `json:"role"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	role := model.ParseChannelRole(body.Role)
	// ParseChannelRole reads anything unknown as member: a typo must not
	// demote someone.
	if role.String() != body.Role {
		writeError(w, http.StatusBadRequest, "invalid_role", "role must be owner, admin or member")
		return
	}
	if err := h.channelSvc.UpdateMemberRole(r.Context(), userID, id, uid, role); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ListMessages returns messages for a channel. Supports ?cursor= for
// older pagination, ?after= for newer pagination, and ?around=<msgId>
// for a centred window (used by deep-link search results). With ?by=slug the
// path names the channel by its slug: a page load knows only the address, and
// this saves it the round trip for the ID. Unlike opening the channel (Get),
// it never joins it: someone who isn't a member is refused as with an ID.
func (h *ChannelHandler) ListMessages(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}
	if queryParam(r, "by", "") == "slug" {
		ch, err := h.channelSvc.GetBySlug(r.Context(), id)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		id = ch.ID
	}
	listMessages(w, r, service.ParentChannel, id, h.messageSvc)
}

// SendMessage creates a new message in a channel.
func (h *ChannelHandler) SendMessage(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}

	var body struct {
		Body            string   `json:"body"`
		ParentMessageID string   `json:"parentMessageID"`
		AttachmentIDs   []string `json:"attachmentIDs"`
		// ClientTs is the retired client-clock field, once used to LWW-order
		// the send-fold draft clear. Parsed only so pre-gen clients' sends
		// still decode (readJSON rejects unknown fields); ignored — the fold
		// is unconditional now.
		ClientTs int64 `json:"clientTs"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if body.Body == "" && len(body.AttachmentIDs) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_body", "body or attachments required")
		return
	}

	msg, err := h.messageSvc.Send(withClientNonce(r), userID, id, service.ParentChannel, body.Body, body.ParentMessageID, body.AttachmentIDs...)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, msg)
}

// GetThread returns all messages in the thread rooted at msgId.
func (h *ChannelHandler) GetThread(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	msgID := pathParam(r, "msgId")
	if id == "" || msgID == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID and message ID are required")
		return
	}

	msgs, err := h.messageSvc.ListThreadMessages(r.Context(), userID, id, service.ParentChannel, msgID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, msgs)
}

// EditMessage updates a message in a channel.
func (h *ChannelHandler) EditMessage(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	msgID := pathParam(r, "msgId")
	if id == "" || msgID == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID and message ID are required")
		return
	}

	var body struct {
		Body          string    `json:"body"`
		AttachmentIDs *[]string `json:"attachmentIDs"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if body.Body == "" && body.AttachmentIDs == nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "body or attachments required")
		return
	}

	var attIDs []string
	if body.AttachmentIDs != nil {
		attIDs = *body.AttachmentIDs
	}
	msg, err := h.messageSvc.Edit(r.Context(), userID, id, service.ParentChannel, msgID, body.Body, attIDs)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, msg)
}

// ToggleReaction adds or removes the caller's reaction (emoji) on a message.
func (h *ChannelHandler) ToggleReaction(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	msgID := pathParam(r, "msgId")
	if id == "" || msgID == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID and message ID are required")
		return
	}

	var body struct {
		Emoji string `json:"emoji"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if body.Emoji == "" {
		writeError(w, http.StatusBadRequest, "invalid_body", "emoji is required")
		return
	}

	msg, err := h.messageSvc.ToggleReaction(r.Context(), userID, id, service.ParentChannel, msgID, body.Emoji)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

// SetPinned pins or unpins a message in a channel. Body: { "pinned": bool }.
func (h *ChannelHandler) SetPinned(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	msgID := pathParam(r, "msgId")
	if id == "" || msgID == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID and message ID are required")
		return
	}
	var body struct {
		Pinned bool `json:"pinned"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	msg, err := h.messageSvc.SetPinned(r.Context(), userID, id, service.ParentChannel, msgID, body.Pinned)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

// SetNoUnfurl flips the link-preview suppression flag on a channel
// message. Body: { "noUnfurl": bool }. Author-only.
func (h *ChannelHandler) SetNoUnfurl(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	msgID := pathParam(r, "msgId")
	if id == "" || msgID == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID and message ID are required")
		return
	}
	var body struct {
		NoUnfurl bool `json:"noUnfurl"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	msg, err := h.messageSvc.SetNoUnfurl(r.Context(), userID, id, service.ParentChannel, msgID, body.NoUnfurl)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

// ListPinned returns the channel's currently-pinned messages.
func (h *ChannelHandler) ListPinned(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}
	pinned, err := h.messageSvc.ListPinned(r.Context(), userID, id, service.ParentChannel)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pinned)
}

// ListFiles returns one page of the files shared in the channel, newest
// first (see fileQuery for the parameters).
func (h *ChannelHandler) ListFiles(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID is required")
		return
	}
	files, err := h.messageSvc.ListFiles(r.Context(), userID, id, service.ParentChannel, fileQuery(r))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, files)
}

// fileQuery reads a files page request: q filters by file name, cursor
// continues after an earlier page, limit caps the page.
func fileQuery(r *http.Request) service.FileQuery {
	return service.FileQuery{
		Query:  queryParam(r, "q", ""),
		Cursor: queryParam(r, "cursor", ""),
		Limit:  queryInt(r, "limit", 0),
	}
}

// DeleteMessage removes a message from a channel.
func (h *ChannelHandler) DeleteMessage(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	id := pathParam(r, "id")
	msgID := pathParam(r, "msgId")
	if id == "" || msgID == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "channel ID and message ID are required")
		return
	}

	if err := h.messageSvc.Delete(r.Context(), userID, id, service.ParentChannel, msgID); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
