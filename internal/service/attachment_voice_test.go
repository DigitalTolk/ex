package service

import (
	"context"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
)

func voiceUpload() CreateUploadParams {
	return CreateUploadParams{
		UserID: "u1", Filename: "Voice note.m4a", ContentType: "audio/mp4", SHA256: testSHA256A, Size: 10,
		Voice: &model.VoiceNote{DurationMs: 4200, Waveform: []int{0, 40, 100}},
	}
}

// A voice note is kept with its length and waveform, and passes a workspace
// list of file types that has no audio in it.
func TestCreateUploadURL_VoiceNote(t *testing.T) {
	store := newMockAttachmentStore()
	svc := NewAttachmentService(store, &fakeAttachmentSigner{}, newMockPublisher())
	svc.SetUploadLimits(&fakeUploadLimits{allowExt: false, allowSize: true})
	res, err := svc.CreateUploadURL(context.Background(), voiceUpload())
	if err != nil {
		t.Fatal(err)
	}
	kept := store.byID[res.Attachment.ID]
	if kept.Voice == nil || kept.Voice.DurationMs != 4200 || len(kept.Voice.Waveform) != 3 {
		t.Fatalf("voice = %+v", kept.Voice)
	}
	plain := voiceUpload()
	plain.Voice, plain.SHA256 = nil, testSHA256B
	if _, err := svc.CreateUploadURL(context.Background(), plain); err == nil {
		t.Fatal("the same file, not a voice note, skipped the allowed list")
	}
}

func TestCreateUploadURL_VoiceNoteRefused(t *testing.T) {
	cases := map[string]func(*CreateUploadParams){
		"a script":              func(p *CreateUploadParams) { p.Filename, p.ContentType = "x.html", "text/html" },
		"another extension":     func(p *CreateUploadParams) { p.Filename = "note.exe" },
		"another type":          func(p *CreateUploadParams) { p.ContentType = "audio/ogg" },
		"no length":             func(p *CreateUploadParams) { p.Voice.DurationMs = 0 },
		"too long":              func(p *CreateUploadParams) { p.Voice.DurationMs = 12 * 60 * 1000 },
		"no waveform":           func(p *CreateUploadParams) { p.Voice.Waveform = nil },
		"a waveform too long":   func(p *CreateUploadParams) { p.Voice.Waveform = make([]int, 101) },
		"a level above the top": func(p *CreateUploadParams) { p.Voice.Waveform[1] = 101 },
		"a level below zero":    func(p *CreateUploadParams) { p.Voice.Waveform[1] = -1 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			svc := NewAttachmentService(newMockAttachmentStore(), &fakeAttachmentSigner{}, newMockPublisher())
			p := voiceUpload()
			change(&p)
			if _, err := svc.CreateUploadURL(context.Background(), p); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	// Too big is refused like any other file.
	svc := NewAttachmentService(newMockAttachmentStore(), &fakeAttachmentSigner{}, newMockPublisher())
	svc.SetUploadLimits(&fakeUploadLimits{allowExt: true, allowSize: false})
	if _, err := svc.CreateUploadURL(context.Background(), voiceUpload()); err == nil {
		t.Fatal("a voice note over the size limit was accepted")
	}
}

// A voice note's bytes must be the recording it says it is: nothing else gets
// past the allowed list under its name.
func TestProcessUpload_VoiceNoteMustBeOne(t *testing.T) {
	webm := append([]byte{0x1a, 0x45, 0xdf, 0xa3, 0x9f, 0x42, 0x86, 0x81, 0x01, 0x42, 0x82, 0x84}, "webm"...)
	cases := []struct {
		name, filename, contentType string
		body                        []byte
		ok                          bool
	}{
		{"recorded by Chrome", "Voice note.m4a", "audio/mp4", isoMedia("isom"), true},
		{"recorded by Safari", "Voice note.m4a", "audio/mp4", isoMedia("iso5"), true},
		{"an M4A", "Voice note.m4a", "audio/mp4", isoMedia("M4A "), true},
		{"recorded as WebM", "Voice note.webm", "audio/webm", webm, true},
		{"recorded by Firefox", "Voice note.ogg", "audio/ogg", []byte("OggS\x00\x02\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x01\x13OpusHead"), true},
		{"a program", "Voice note.m4a", "audio/mp4", []byte("MZ\x90\x00"), false},
		{"a page", "Voice note.webm", "audio/webm", []byte("<html><script>"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, signer, a := uploadFixture(t)
			a.Filename, a.ContentType, a.Voice = tc.filename, tc.contentType, &model.VoiceNote{DurationMs: 1, Waveform: []int{1}}
			a.SHA256, a.Size = sha256Hex(tc.body), int64(len(tc.body))
			signer.objects[a.S3Key] = tc.body
			signer.objectContentType = tc.contentType
			signer.checksums = map[string]string{a.S3Key: sha256Base64(a.SHA256)}
			_, err := svc.ProcessUpload(context.Background(), "u1", a.ID)
			if tc.ok && err != nil {
				t.Fatalf("ProcessUpload: %v", err)
			}
			if !tc.ok && (err == nil || !strings.Contains(err.Error(), "is not a voice note")) {
				t.Fatalf("expected a content rejection, got %v", err)
			}
		})
	}
}
