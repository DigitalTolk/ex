package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DigitalTolk/ex/internal/middleware"
	"github.com/DigitalTolk/ex/internal/model"
)

// A page load knows only the channel's address. ?by=slug must answer a member
// as the ID does, and must not let anyone in: opening the channel joins a
// public one, reading its messages never does.
func TestChannelHandlerFull_ListMessages_BySlug(t *testing.T) {
	env := setupChannelHandlerFull(t)
	env.channels.channels["ch-1"] = &model.Channel{ID: "ch-1", Name: "general", Slug: "general", Type: model.ChannelTypePublic}
	env.memberships.memberships["ch-1#u-member"] = &model.ChannelMembership{ChannelID: "ch-1", UserID: "u-member", Role: model.ChannelRoleMember}
	handler := middleware.Auth(env.jwtMgr)(http.HandlerFunc(env.handler.ListMessages))

	for _, tc := range []struct {
		name, user, slug, query string
		status                  int
		files                   bool
	}{
		{"member", "u-member", "general", "by=slug", http.StatusOK, false},
		{"member asking for files", "u-member", "general", "by=slug&files=1", http.StatusOK, true},
		{"not a member", "u-stranger", "general", "by=slug", http.StatusForbidden, false},
		{"unknown channel", "u-member", "nope", "by=slug", http.StatusNotFound, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := makeTokenForUser(env.jwtMgr, &model.User{ID: tc.user, Email: tc.user + "@example.com", SystemRole: model.SystemRoleMember})
			req := httptest.NewRequest(http.MethodGet, "/api/v1/channels/"+tc.slug+"/messages?"+tc.query, nil)
			req.SetPathValue("id", tc.slug)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tc.status, rec.Body.String())
			}
			var body map[string]any
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if _, ok := body["attachments"]; ok != tc.files {
				t.Errorf("attachments present = %v, want %v", ok, tc.files)
			}
		})
	}
	if _, joined := env.memberships.memberships["ch-1#u-stranger"]; joined {
		t.Error("reading by address joined the channel")
	}
}
