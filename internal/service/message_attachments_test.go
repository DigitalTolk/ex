package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
)

func TestMessageService_WindowAttachments(t *testing.T) {
	ctx := context.Background()
	att := func(id string) *model.Attachment { return &model.Attachment{ID: id} }

	t.Run("each message gets its own copy of its files, in order", func(t *testing.T) {
		svc, _, _, _, _ := setupMessageService()
		refs := &fakeAttachmentRefMgr{atts: map[string]*model.Attachment{"a": att("a"), "b": att("b")}}
		svc.SetAttachmentManager(refs)
		got := svc.WindowAttachments(ctx, "u-1", "ch-1", ParentChannel, []*model.Message{
			{ID: "m-1", AttachmentIDs: []string{"b", "a"}},
			{ID: "m-2"},
			{ID: "m-3", AttachmentIDs: []string{"a"}},
			{ID: "m-4", AttachmentIDs: []string{"a", "gone"}},
		})
		urls := map[string][]string{}
		for id, files := range got {
			for _, f := range files {
				urls[id] = append(urls[id], f.URL)
			}
		}
		// A message with a file that can't be read is left for the client to ask about.
		want := map[string][]string{
			"m-1": {"https://media/b?m=m-1", "https://media/a?m=m-1"},
			"m-3": {"https://media/a?m=m-3"},
		}
		if !reflect.DeepEqual(urls, want) {
			t.Errorf("files = %v, want %v", urls, want)
		}
		if want := [][]string{{"a", "b", "gone"}}; !reflect.DeepEqual(refs.loads, want) {
			t.Errorf("reads = %v, want one read %v", refs.loads, want)
		}
		for _, g := range refs.readied {
			if g.UserID != "u-1" || g.ParentID != "ch-1" || g.ParentType != ParentChannel {
				t.Errorf("grant = %+v, want the reader's own", g)
			}
		}
	})

	t.Run("stops at one batch of files", func(t *testing.T) {
		svc, _, _, _, _ := setupMessageService()
		refs := &fakeAttachmentRefMgr{atts: map[string]*model.Attachment{}}
		var msgs []*model.Message
		for i := range MaxAttachmentBatchIDs + 1 {
			id := fmt.Sprintf("a-%02d", i)
			refs.atts[id] = att(id)
			msgs = append(msgs, &model.Message{ID: fmt.Sprintf("m-%02d", i), AttachmentIDs: []string{id}})
		}
		svc.SetAttachmentManager(refs)
		if got := svc.WindowAttachments(ctx, "u-1", "ch-1", ParentChannel, msgs); len(got) != MaxAttachmentBatchIDs {
			t.Errorf("messages with files = %d, want %d", len(got), MaxAttachmentBatchIDs)
		}
	})

	t.Run("a failed read or no attachment storage leaves them out", func(t *testing.T) {
		msgs := []*model.Message{{ID: "m-1", AttachmentIDs: []string{"a"}}}
		svc, _, _, _, _ := setupMessageService()
		if got := svc.WindowAttachments(ctx, "u-1", "ch-1", ParentChannel, msgs); got == nil || len(got) != 0 {
			t.Errorf("without storage = %v, want empty", got)
		}
		svc.SetAttachmentManager(&fakeAttachmentRefMgr{loadErr: errors.New("store down")})
		if got := svc.WindowAttachments(ctx, "u-1", "ch-1", ParentChannel, msgs); got == nil || len(got) != 0 {
			t.Errorf("failed read = %v, want empty", got)
		}
	})
}
