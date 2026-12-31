package service

import (
	"context"
	"log/slog"
	"slices"

	"golang.org/x/sync/errgroup"

	"github.com/DigitalTolk/ex/internal/model"
)

// windowAttachmentWorkers bounds how many attachments of one message window
// are made ready (media URLs) at a time.
const windowAttachmentWorkers = 16

// WindowAttachments returns the attachments of a message window userID was
// just allowed to list, by message ID and ready to show from that message, so
// the client draws files with the messages instead of asking once per
// message. It is a shortcut, never the only way: a message is left out when
// one of its files can't be read, or once the window has more files than one
// batch may ask for, and the client then asks for that message itself. A
// failed read leaves them all out rather than failing the list.
func (s *MessageService) WindowAttachments(ctx context.Context, userID, parentID, parentType string, msgs []*model.Message) map[string][]*model.Attachment {
	out := make(map[string][]*model.Attachment)
	if s.attachments == nil {
		return out
	}
	var ids []string
	for _, m := range msgs {
		if len(ids)+len(m.AttachmentIDs) > MaxAttachmentBatchIDs {
			break
		}
		ids = append(ids, m.AttachmentIDs...)
	}
	slices.Sort(ids)
	loaded, err := s.attachments.LoadMany(ctx, slices.Compact(ids))
	if err != nil {
		slog.WarnContext(ctx, "message: window attachments left out", "parentID", parentID, "error", err)
		return out
	}
	var g errgroup.Group
	g.SetLimit(windowAttachmentWorkers)
	for _, m := range msgs {
		files := copyAttachments(loaded, m.AttachmentIDs)
		if len(files) == 0 {
			continue
		}
		out[m.ID] = files
		grant := MediaGrant{UserID: userID, ParentID: parentID, ParentType: parentType, MessageID: m.ID}
		for _, a := range files {
			g.Go(func() error {
				s.attachments.ReadyForReader(ctx, a, grant)
				return nil
			})
		}
	}
	_ = g.Wait()
	return out
}

// copyAttachments returns ids' attachments, or nil when any is missing.
// Copies, because one file can sit on several messages of a window and each
// gets the URLs of its own message.
func copyAttachments(loaded map[string]*model.Attachment, ids []string) []*model.Attachment {
	files := make([]*model.Attachment, 0, len(ids))
	for _, id := range ids {
		a := loaded[id]
		if a == nil {
			return nil
		}
		row := *a
		files = append(files, &row)
	}
	return files
}
