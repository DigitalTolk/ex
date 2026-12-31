package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/auth"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
)

type chatPreloadEnv struct {
	members  *dataMembershipStore
	messages *dataMessageStore
	get      func(query string) (int, []map[string]any)
}

func setupChatPreload(t *testing.T) *chatPreloadEnv {
	t.Helper()
	channels, members, messages := newDataChannelStore(), newDataMembershipStore(), newDataMessageStore()
	convs, broker := newDataConversationStore(), &mockBrokerForHandler{}
	msgSvc := service.NewMessageService(messages, members, convs, nil, broker)
	msgSvc.SetParentIndex(newParentIndexAdapterFromBacking(newDataParentIndexStore()))
	h := NewChatPreloadHandler(
		service.NewChannelService(channels, members, nil, messages, newMockCache(), broker, nil),
		service.NewConversationService(convs, newDataUserStoreForConv(), newMockCache(), broker, nil),
		msgSvc,
	)
	for _, id := range []string{"mine", "public"} {
		channels.channels[id] = &model.Channel{ID: id, Name: id, Slug: id, Type: model.ChannelTypePublic}
	}
	members.memberships["mine#u-1"] = &model.ChannelMembership{ChannelID: "mine", UserID: "u-1", Role: model.ChannelRoleMember}
	convs.conversations["dm"] = &model.Conversation{ID: "dm", Type: model.ConversationTypeDM, ParticipantIDs: []string{"u-1", "u-2"}}
	convs.conversations["others"] = &model.Conversation{ID: "others", Type: model.ConversationTypeDM, ParticipantIDs: []string{"u-2", "u-3"}}

	jwtMgr := auth.NewJWTManager("test-chat-preload-secret", 15*time.Minute, time.Hour)
	token := makeTokenForUser(jwtMgr, &model.User{ID: "u-1", Email: "u-1@example.com", SystemRole: model.SystemRoleMember})
	router := NewRouter(&Deps{
		Auth: &AuthHandler{}, User: &UserHandler{}, Channel: &ChannelHandler{}, Conversation: &ConversationHandler{}, WS: &WSHandler{},
		JWT: jwtMgr, AppVersion: "test", ChatPreload: h,
	})
	return &chatPreloadEnv{members: members, messages: messages, get: func(query string) (int, []map[string]any) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/preload?"+query, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var body struct {
			Chats []map[string]any `json:"chats"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return rec.Code, body.Chats
	}}
}

// Loading ahead answers with the chats the user is in, in the order asked,
// and leaves out the rest without letting anyone in.
func TestChatPreload_OnlyTheUsersOwnChats(t *testing.T) {
	env := setupChatPreload(t)
	env.messages.messages["mine#m-1"] = &model.Message{ID: "m-1", ParentID: "mine", AuthorID: "u-2", Body: "hello"}

	status, chats := env.get("channels=public,mine,gone&conversations=others,dm")
	if status != http.StatusOK || len(chats) != 2 {
		t.Fatalf("status = %d, chats = %v; want the channel and the DM", status, chats)
	}
	channel, dm := chats[0], chats[1]
	if channel["kind"] != "channel" || channel["id"] != "mine" || channel["channel"].(map[string]any)["slug"] != "mine" {
		t.Errorf("channel = %v", channel)
	}
	if dm["kind"] != "conversation" || dm["id"] != "dm" || dm["conversation"].(map[string]any)["id"] != "dm" {
		t.Errorf("conversation = %v", dm)
	}
	window := channel["messages"].(map[string]any)
	if items := window["items"].([]any); len(items) != 1 || window["newestID"] != "m-1" {
		t.Errorf("messages = %v", window)
	}
	if _, ok := window["attachments"]; !ok {
		t.Error("the messages' files are missing")
	}
	if _, joined := env.members.memberships["public#u-1"]; joined {
		t.Error("loading ahead joined a public channel")
	}
}

func TestChatPreload_Limits(t *testing.T) {
	env := setupChatPreload(t)
	if status, chats := env.get(""); status != http.StatusOK || chats == nil || len(chats) != 0 {
		t.Errorf("no chats: status = %d, chats = %v; want an empty list", status, chats)
	}
	if status, _ := env.get("channels=" + strings.Repeat("x,", chatPreloadMax) + "y"); status != http.StatusBadRequest {
		t.Errorf("too many: status = %d, want 400", status)
	}
}

// A chat whose messages can't be read is left out, not sent empty: the client
// would show it as a chat without messages.
func TestChatPreload_UnreadableMessagesLeaveTheChatOut(t *testing.T) {
	env := setupChatPreload(t)
	env.messages.listErr = errors.New("store down")
	if status, chats := env.get("channels=mine"); status != http.StatusOK || len(chats) != 0 {
		t.Errorf("status = %d, chats = %v; want none", status, chats)
	}
}
