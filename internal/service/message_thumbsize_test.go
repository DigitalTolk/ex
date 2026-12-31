package service

import (
	"context"
	"errors"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
)

// A message whose one attachment shows as a large thumbnail carries that
// picture's size, read in one batch, so the client holds the box while the
// attachment loads; nothing else gets one.
func TestMessageService_StampThumbSizes(t *testing.T) {
	svc, _, _, _, _ := setupMessageService()
	refs := &fakeAttachmentRefMgr{atts: map[string]*model.Attachment{
		"img":     {ID: "img", ContentType: "image/png", ThumbnailS3Key: "t/img", Width: 1182, Height: 324},
		"vid":     {ID: "vid", ContentType: "video/mp4", ThumbnailS3Key: "t/vid", Width: 1280, Height: 720},
		"nothumb": {ID: "nothumb", ContentType: "image/png", Width: 10, Height: 10},
		"nosize":  {ID: "nosize", ContentType: "image/png", ThumbnailS3Key: "t/nosize"},
		"voice":   {ID: "voice", ContentType: "audio/mp4", Voice: &model.VoiceNote{DurationMs: 900, Waveform: []int{1}}},
		"pdf":     {ID: "pdf", ContentType: "application/pdf", ThumbnailS3Key: "t/pdf", Width: 600, Height: 800},
	}}
	svc.SetAttachmentManager(refs)
	msgs := []*model.Message{
		{ID: "m-img", AttachmentIDs: []string{"img"}},
		{ID: "m-vid", AttachmentIDs: []string{"vid"}},
		{ID: "m-nothumb", AttachmentIDs: []string{"nothumb"}},
		{ID: "m-nosize", AttachmentIDs: []string{"nosize"}},
		{ID: "m-pdf", AttachmentIDs: []string{"pdf"}},
		{ID: "m-voice", AttachmentIDs: []string{"voice"}},
		{ID: "m-gone", AttachmentIDs: []string{"missing"}},
		{ID: "m-two", AttachmentIDs: []string{"img", "vid"}},
		{ID: "m-deleted", AttachmentIDs: []string{"img"}, Deleted: true},
		{ID: "m-text", Body: "hi"},
		nil,
	}
	svc.attachRendered(context.Background(), msgs...)

	if len(refs.loads) != 1 || len(refs.loads[0]) != 7 {
		t.Fatalf("loads = %v, want one batch of the seven lone attachments", refs.loads)
	}
	want := map[string]*model.ThumbSize{"m-img": {Width: 1182, Height: 324}, "m-vid": {Width: 1280, Height: 720}}
	for _, m := range msgs[:10] {
		got, w := m.ThumbSize, want[m.ID]
		if (got == nil) != (w == nil) || (got != nil && *got != *w) {
			t.Errorf("%s: thumbSize = %+v, want %+v", m.ID, got, w)
		}
		if m.VoiceNote != (m.ID == "m-voice") {
			t.Errorf("%s: voiceNote = %t", m.ID, m.VoiceNote)
		}
	}
}

// Best effort: no attachment manager, nothing to look up, or a failed read
// leaves the sizes off and the messages otherwise untouched.
func TestMessageService_StampThumbSizes_BestEffort(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _ := setupMessageService()
	lone := &model.Message{ID: "m1", AttachmentIDs: []string{"img"}}
	svc.attachRendered(ctx, lone) // no attachment manager wired
	if lone.ThumbSize != nil {
		t.Fatalf("thumbSize without a manager = %+v", lone.ThumbSize)
	}

	refs := &fakeAttachmentRefMgr{loadErr: errors.New("dynamo down")}
	svc.SetAttachmentManager(refs)
	svc.attachRendered(ctx, &model.Message{ID: "m-text", Body: "no files"})
	if len(refs.loads) != 0 {
		t.Fatalf("a batch with no lone attachment read %v", refs.loads)
	}
	svc.attachRendered(ctx, lone)
	if lone.ThumbSize != nil || len(refs.loads) != 1 {
		t.Fatalf("after a failed read thumbSize = %+v, loads = %v", lone.ThumbSize, refs.loads)
	}
}
