package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/DigitalTolk/ex/internal/middleware"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
)

const (
	// chatPreloadMax bounds the chats one request may ask for.
	chatPreloadMax = 15
	// chatPreloadWorkers bounds how many of them are read at a time.
	chatPreloadWorkers = 4
	// chatPreloadMessages is the page a chat opens with (the client's limit).
	chatPreloadMessages = 50
)

// ChatPreloadHandler loads several chats in one request.
type ChatPreloadHandler struct {
	channels      *service.ChannelService
	conversations *service.ConversationService
	messages      *service.MessageService
}

// NewChatPreloadHandler builds a ChatPreloadHandler.
func NewChatPreloadHandler(channels *service.ChannelService, conversations *service.ConversationService, messages *service.MessageService) *ChatPreloadHandler {
	return &ChatPreloadHandler{channels: channels, conversations: conversations, messages: messages}
}

type preloadedChat struct {
	Kind         string              `json:"kind"`
	ID           string              `json:"id"`
	Channel      *model.Channel      `json:"channel,omitempty"`
	Conversation *model.Conversation `json:"conversation,omitempty"`
	Messages     JSON                `json:"messages"`
}

// Get handles GET /api/v1/chats/preload?channels=a,b&conversations=c: what
// each chat opens with (its details, newest messages and their files), so the
// client loads the chats the user is likely to open next in one request
// instead of several per chat. It reads as the user, joins nothing and marks
// nothing read. A chat that can't be read (left meanwhile, deleted) is left
// out: opening it asks for it the usual way and reports why.
func (h *ChatPreloadHandler) Get(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	channels := splitIDs(queryParam(r, "channels", ""))
	conversations := splitIDs(queryParam(r, "conversations", ""))
	if len(channels)+len(conversations) > chatPreloadMax {
		writeError(w, http.StatusBadRequest, "too_many_ids", "too many chats")
		return
	}

	chats := make([]*preloadedChat, 0, len(channels)+len(conversations))
	for _, id := range channels {
		chats = append(chats, &preloadedChat{Kind: service.ParentChannel, ID: id})
	}
	for _, id := range conversations {
		chats = append(chats, &preloadedChat{Kind: service.ParentConversation, ID: id})
	}
	loaded := make([]bool, len(chats))
	var g errgroup.Group
	g.SetLimit(chatPreloadWorkers)
	for i, chat := range chats {
		g.Go(func() error {
			if err := h.load(r.Context(), userID, chat); err != nil {
				slog.DebugContext(r.Context(), "chat preload: left out", "kind", chat.Kind, "id", chat.ID, "error", err)
				return nil
			}
			loaded[i] = true
			return nil
		})
	}
	_ = g.Wait()

	out := make([]*preloadedChat, 0, len(chats))
	for i, chat := range chats {
		if loaded[i] {
			out = append(out, chat)
		}
	}
	writeJSON(w, http.StatusOK, JSON{"chats": out})
}

func (h *ChatPreloadHandler) load(ctx context.Context, userID string, chat *preloadedChat) error {
	var err error
	if chat.Kind == service.ParentChannel {
		chat.Channel, err = h.channels.GetAsMember(ctx, userID, chat.ID)
	} else {
		chat.Conversation, err = h.conversations.GetByID(ctx, userID, chat.ID)
	}
	if err != nil {
		return err
	}
	msgs, hasMoreOlder, err := h.messages.List(ctx, userID, chat.ID, chat.Kind, "", chatPreloadMessages)
	if err != nil {
		return err
	}
	files := h.messages.WindowAttachments(ctx, userID, chat.ID, chat.Kind, msgs)
	chat.Messages = messageWindow(msgs, files, hasMoreOlder, false)
	return nil
}

func splitIDs(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool { return r == ',' })
}
