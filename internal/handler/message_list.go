package handler

import (
	"net/http"

	"github.com/DigitalTolk/ex/internal/middleware"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
)

// listMessages is the shared body for /channels/{id}/messages and
// /conversations/{id}/messages. Pagination modes:
//   - ?around=<msgId>  – window centered on a message (deep link)
//   - ?after=<msgId>   – messages strictly newer than cursor
//   - ?cursor=<msgId>  – messages strictly older than cursor (default)
//
// Responses always carry hasMoreOlder + hasMoreNewer so the client can
// drive bidirectional infinite scroll without a second probe call. With
// ?files=1 they also carry the messages' attachments (see WindowAttachments).
func listMessages(
	w http.ResponseWriter,
	r *http.Request,
	parentType, parentID string,
	svc *service.MessageService,
) {
	userID := middleware.UserIDFromContext(r.Context())
	limit := clampInt(queryInt(r, "limit", 50), 1, service.MaxMessageListLimit)
	write := func(msgs []*model.Message, hasMoreOlder, hasMoreNewer bool) {
		var files map[string][]*model.Attachment
		if queryParam(r, "files", "") == "1" {
			files = svc.WindowAttachments(r.Context(), userID, parentID, parentType, msgs)
		}
		writeMessageWindow(w, msgs, files, hasMoreOlder, hasMoreNewer)
	}

	if around := queryParam(r, "around", ""); around != "" {
		before := clampInt(queryInt(r, "before", limit/2), 0, service.MaxMessageListLimit)
		after := clampInt(queryInt(r, "after_count", limit/2), 0, service.MaxMessageListLimit)
		msgs, hasMoreOlder, hasMoreNewer, err := svc.ListAround(r.Context(), userID, parentID, parentType, around, before, after)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		write(msgs, hasMoreOlder, hasMoreNewer)
		return
	}

	if after := queryParam(r, "after", ""); after != "" {
		msgs, hasMore, err := svc.ListAfter(r.Context(), userID, parentID, parentType, after, limit)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		write(msgs, false, hasMore)
		return
	}

	cursor := queryParam(r, "cursor", "")
	msgs, hasMore, err := svc.List(r.Context(), userID, parentID, parentType, cursor, limit)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	write(msgs, hasMore, false)
}

// writeMessageWindow encodes the bidirectional message list response.
// Both cursors are derived from the page bounds so the frontend can
// page in either direction with a single round-trip per scroll edge. files
// is nil unless the request asked for the attachments.
func writeMessageWindow(w http.ResponseWriter, msgs []*model.Message, files map[string][]*model.Attachment, hasMoreOlder, hasMoreNewer bool) {
	writeJSON(w, http.StatusOK, messageWindow(msgs, files, hasMoreOlder, hasMoreNewer))
}

func messageWindow(msgs []*model.Message, files map[string][]*model.Attachment, hasMoreOlder, hasMoreNewer bool) JSON {
	if msgs == nil {
		msgs = []*model.Message{}
	}
	var oldestID, newestID string
	if len(msgs) > 0 {
		// Service contract: messages newest-first.
		newestID = msgs[0].ID
		oldestID = msgs[len(msgs)-1].ID
	}
	body := JSON{
		"items":        msgs,
		"hasMoreOlder": hasMoreOlder,
		"hasMoreNewer": hasMoreNewer,
		"oldestID":     oldestID,
		"newestID":     newestID,
	}
	if files != nil {
		body["attachments"] = files
	}
	return body
}
