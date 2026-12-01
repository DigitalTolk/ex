package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/DigitalTolk/ex/internal/middleware"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
	"github.com/DigitalTolk/ex/internal/storage"
	"github.com/DigitalTolk/ex/internal/store"
)

// UserHandler exposes HTTP endpoints for user operations.
type UserHandler struct {
	userSvc *service.UserService
	// s3 is an interface (satisfied by *storage.S3Client) so tests can inject a
	// signer whose presign fails, reaching the avatar presign-error branch a
	// real S3 client (which presigns locally) cannot.
	s3 uploadSigner
}

// NewUserHandler creates a UserHandler.
func NewUserHandler(userSvc *service.UserService, s3 *storage.S3Client) *UserHandler {
	if s3 == nil {
		// Keep nil-interface semantics so the h.s3 == nil guard fires.
		return &UserHandler{userSvc: userSvc}
	}
	return &UserHandler{userSvc: userSvc, s3: s3}
}

// ListFrequentPeople returns the IDs of the people the caller mentions and
// messages most, highest first, capped by the optional `limit` query
// parameter. The composer's @-list puts them first.
func (h *UserHandler) ListFrequentPeople(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	limit, _ := strconv.Atoi(queryParam(r, "limit", ""))
	ids, err := h.userSvc.FrequentPeople(r.Context(), userID, limit)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ids)
}

// GetMe returns the authenticated user's profile.
func (h *UserHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	user, err := h.userSvc.GetByID(r.Context(), userID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	// A deactivated user must not be able to act on the API. The JWT itself
	// is still cryptographically valid until expiry, so the handler is the
	// gate that turns it into a 401 — combined with refresh-token wipe in
	// SetStatus, this ends the session immediately.
	if user.Status == "deactivated" {
		writeError(w, http.StatusUnauthorized, "deactivated", "account has been deactivated")
		return
	}
	writeJSON(w, http.StatusOK, user)
}

// UpdateMe updates the authenticated user's profile.
func (h *UserHandler) UpdateMe(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var body struct {
		DisplayName   *string `json:"displayName"`
		AvatarKey     *string `json:"avatarKey"`
		EmojiSkinTone *string `json:"emojiSkinTone"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	user, err := h.userSvc.Update(r.Context(), userID, body.DisplayName, body.AvatarKey, body.EmojiSkinTone)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, user)
}

// SetMyNotificationSettings replaces the authenticated user's account-level
// notification settings (levels, toggles, keywords) and returns the updated
// profile. Body is the full NotificationSettings object.
func (h *UserHandler) SetMyNotificationSettings(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var settings model.NotificationSettings
	if err := readJSON(r, &settings); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	user, err := h.userSvc.SetNotificationSettings(r.Context(), userID, settings)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, user)
}

// SnoozeMyNotifications turns Do Not Disturb on for {"minutes": n}, or off
// with 0.
func (h *UserHandler) SnoozeMyNotifications(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var body struct {
		Minutes int64 `json:"minutes"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	// Bounded before it becomes a duration, so a huge number can't overflow
	// into a short or negative one.
	if body.Minutes < 0 || body.Minutes > int64(service.MaxSnooze/time.Minute) {
		writeError(w, http.StatusBadRequest, "invalid_minutes", "minutes is out of range")
		return
	}
	user, err := h.userSvc.SnoozeNotifications(r.Context(), userID, time.Duration(body.Minutes)*time.Minute)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

// SetMyUserStatus sets the authenticated user's visible status message.
func (h *UserHandler) SetMyUserStatus(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var body struct {
		Emoji             string `json:"emoji"`
		Text              string `json:"text"`
		ClearAfterSeconds *int64 `json:"clearAfterSeconds"`
		TimeZone          string `json:"timeZone"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	var clearAfter *time.Duration
	if body.ClearAfterSeconds != nil {
		d := time.Duration(*body.ClearAfterSeconds) * time.Second
		clearAfter = &d
	}
	user, err := h.userSvc.SetUserStatusMessage(r.Context(), userID, &model.UserStatus{
		Emoji: body.Emoji,
		Text:  body.Text,
	}, clearAfter, body.TimeZone)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

// ClearMyUserStatus clears the authenticated user's visible status message.
func (h *UserHandler) ClearMyUserStatus(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var body struct {
		TimeZone string `json:"timeZone"`
	}
	if r.Body != nil {
		_ = readJSON(r, &body)
	}
	user, err := h.userSvc.SetUserStatusMessage(r.Context(), userID, nil, nil, body.TimeZone)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

// GetUser returns a user by ID. Non-admin callers receive limited fields.
func (h *UserHandler) GetUser(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "user ID is required")
		return
	}

	user, err := h.userSvc.GetByID(r.Context(), id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	// Non-admins see the limited public projection.
	claims := middleware.ClaimsFromContext(r.Context())
	if claims == nil || claims.SystemRole != model.SystemRoleAdmin {
		writeJSON(w, http.StatusOK, publicUserJSON(r, user))
		return
	}

	writeJSON(w, http.StatusOK, user)
}

// BatchGetUsers returns users matching a list of IDs in a single request.
func (h *UserHandler) BatchGetUsers(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if len(body.IDs) == 0 {
		writeJSON(w, http.StatusOK, []*model.User{})
		return
	}
	if len(body.IDs) > 100 {
		writeError(w, http.StatusBadRequest, "too_many_ids", "maximum 100 IDs per request")
		return
	}

	// GetBatch is best-effort by design: per-user failures drop the row and
	// it always returns a make()-initialized slice with a nil error.
	users, _ := h.userSvc.GetBatch(r.Context(), body.IDs)

	// Return the same limited public projection as GetUser / ListUsers.
	writeJSON(w, http.StatusOK, publicUserList(r, users))
}

// listAllMaxRounds caps the inner pagination loop of a whole-list read
// (the public channel directory) so a misbehaving backend (or a wildly
// large workspace) can't pin the request indefinitely. 200 rounds * 500
// rows = up to 100k — well above any realistic team size, short enough to
// fail fast if something is wrong.
const listAllMaxRounds = 200
const listAllPageSize = 500

// publicUserJSON projects a user to the fields safe for ANY authenticated member
// (the limited shape BatchGetUsers returns to non-admins, plus email for mention
// matching). authProvider is admin-only and must never leak through a roster
// fetch by a regular member or guest. systemRole is deliberately PUBLIC
// (product decision 2026-07-17, reversing the 2026-06-28 audit redaction):
// who is an admin is org-visible information — the directory renders a role
// pill for every viewer, and omitting the field made members see empty
// badges.
//
// A GUEST caller gets no contact details at all (email, phone, manager):
// guests are outsiders invited into a few channels, and the roster must not
// hand them the organisation's address book. Their own record still comes
// back whole through /users/me.
func publicUserJSON(r *http.Request, u *model.User) JSON {
	out := publicUserFields(r, u)
	// A bot says so (the member list labels it), with its handle in place of
	// its undeliverable address.
	if u.IsBot {
		out["isBot"], out["username"] = true, u.Username
	}
	return out
}

func publicUserFields(r *http.Request, u *model.User) JSON {
	if callerIsGuest(r) && u.ID != middleware.UserIDFromContext(r.Context()) {
		return JSON{
			"id":          u.ID,
			"displayName": u.DisplayName,
			"email":       "",
			"avatarURL":   u.AvatarURL,
			"status":      u.Status,
			"systemRole":  u.SystemRole,
			"userStatus":  u.UserStatus,
			"timeZone":    u.TimeZone,
			"lastSeenAt":  u.LastSeenAt,
		}
	}
	return JSON{
		"id":          u.ID,
		"displayName": u.DisplayName,
		"email":       u.Email,
		"avatarURL":   u.AvatarURL,
		"status":      u.Status,
		"systemRole":  u.SystemRole,
		"userStatus":  u.UserStatus,
		"timeZone":    u.TimeZone,
		"lastSeenAt":  u.LastSeenAt,
		// Directory attributes synced from Microsoft 365 — profile-card
		// facts, visible to any member (like email above).
		"phone":      u.Phone,
		"manager":    u.Manager,
		"department": u.Department,
	}
}

func publicUserList(r *http.Request, users []*model.User) []JSON {
	out := make([]JSON, 0, len(users))
	for _, u := range users {
		out = append(out, publicUserJSON(r, u))
	}
	return out
}

// callerIsGuest reports whether the authenticated caller holds the guest
// role (the stored role — the auth middleware refreshes the claim).
func callerIsGuest(r *http.Request) bool {
	claims := middleware.ClaimsFromContext(r.Context())
	return claims != nil && claims.SystemRole == model.SystemRoleGuest
}

// usersForCaller returns the FULL user objects to an admin caller (the admin
// directory page needs authProvider to gate promote/demote) and the limited
// public projection to everyone else, so a regular member or guest can't read
// the remaining admin-only fields (systemRole is public — see publicUserJSON).
func usersForCaller(r *http.Request, users []*model.User) any {
	claims := middleware.ClaimsFromContext(r.Context())
	if claims != nil && claims.SystemRole == model.SystemRoleAdmin {
		return users
	}
	return publicUserList(r, users)
}

// ListUsers returns the whole roster, paged through internally. If the "q"
// query parameter is provided, it searches users by display name or email
// prefix instead. `?all=true` is the mention popup's copy, which it caches
// client-side, so it's ALWAYS the limited public projection. The directory
// (default + `?q=`) paths give the full record to admins and the public
// projection to everyone else (see usersForCaller). The default path used to
// return one page of 50 and drop the next cursor, so the directory never
// listed anyone past the first 50 accounts.
func (h *UserHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	q := queryParam(r, "q", "")
	if q != "" {
		search := h.userSvc.Search
		// Adding someone to a channel: bots too (they post only where they
		// are members, so this is how one gets in).
		if queryParam(r, "bots", "") == "true" {
			search = h.userSvc.SearchInvitable
		}
		users, err := search(r.Context(), q, 20)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, usersForCaller(r, users))
		return
	}

	users, err := h.userSvc.ListAll(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if queryParam(r, "all", "") == "true" {
		writeJSON(w, http.StatusOK, publicUserList(r, users))
		return
	}
	writeJSON(w, http.StatusOK, usersForCaller(r, users))
}

// UpdateUserRole changes a user's system role. Admin-only.
func (h *UserHandler) UpdateUserRole(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	targetID := pathParam(r, "id")
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "user ID is required")
		return
	}

	var body struct {
		Role string `json:"role"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	role := model.SystemRole(body.Role)
	if role != model.SystemRoleAdmin && role != model.SystemRoleMember && role != model.SystemRoleGuest {
		writeError(w, http.StatusBadRequest, "invalid_role", "role must be admin, member, or guest")
		return
	}

	user, err := h.userSvc.UpdateRole(r.Context(), middleware.UserIDFromContext(r.Context()), targetID, role)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, user)
}

// SetUserStatus deactivates or reactivates any account — SSO accounts
// included. Admin-only, and never the caller's own account (an admin could
// otherwise lock themselves out).
func (h *UserHandler) SetUserStatus(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	targetID := pathParam(r, "id")
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "missing_id", "user ID is required")
		return
	}
	if targetID == middleware.UserIDFromContext(r.Context()) {
		writeError(w, http.StatusBadRequest, "status_error", "you cannot change your own account status")
		return
	}

	var body struct {
		Deactivated bool `json:"deactivated"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	user, err := h.userSvc.SetStatus(r.Context(), targetID, body.Deactivated)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, user)
}

// RevokeAllSessions queues a run that signs every account except the
// caller's out of every device, and answers 202 with the queued run.
// Admin-only.
func (h *UserHandler) RevokeAllSessions(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	run, err := h.userSvc.StartRevokeAllSessions(r.Context(), middleware.UserIDFromContext(r.Context()))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

// SessionRevocationRun reports where a queued sign-everyone-out run is, with
// its result once done. Admin-only.
func (h *UserHandler) SessionRevocationRun(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	run, err := h.userSvc.SessionRevocationRun(r.Context(), pathParam(r, "id"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// CreateAvatarUploadURL returns a presigned PUT URL the browser can use to
// upload an avatar directly to S3 without the bytes passing through this
// server. The browser then PATCHes /users/me with the returned key to
// associate the new avatar with the user.
func (h *UserHandler) CreateAvatarUploadURL(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	if h.s3 == nil {
		writeError(w, http.StatusServiceUnavailable, "no_storage", "file storage not configured")
		return
	}

	var body struct {
		ContentType string `json:"contentType"`
		Size        int64  `json:"size"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if body.ContentType != "image/jpeg" && body.ContentType != "image/png" && body.ContentType != "image/webp" {
		writeError(w, http.StatusBadRequest, "invalid_type", "only JPEG, PNG, or WebP images allowed")
		return
	}
	if body.Size <= 0 || body.Size > service.MaxAvatarBytes {
		writeError(w, http.StatusBadRequest, "invalid_size", "avatar size is required and too large")
		return
	}

	key := "avatars/" + userID + "/" + store.NewID()
	url, err := h.s3.PresignedPutURL(r.Context(), key, body.ContentType, 10*time.Minute)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, JSON{
		"uploadURL": url,
		"key":       key,
	})
}
