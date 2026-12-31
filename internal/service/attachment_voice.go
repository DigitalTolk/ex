package service

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/DigitalTolk/ex/internal/apperr"
)

const (
	// maxVoiceNote is the longest voice note taken. The client stops
	// recording at ten minutes; the rest is slack for its clock.
	maxVoiceNote = 11 * time.Minute
	// maxVoiceWaveform bounds the bars a voice note is drawn with.
	maxVoiceWaveform = 100
)

// voiceKinds are the formats browsers record in. The bytes must be that
// container: mimetype names an MP4 or a WebM by its container, so one with
// only sound in it still reads as video.
var voiceKinds = []claimedKind{
	{name: "a voice note", contentType: "audio/mp4", extensions: []string{".m4a"}, detected: []string{"audio/mp4", "audio/x-m4a", "video/mp4"}},
	{name: "a voice note", contentType: "audio/webm", extensions: []string{".webm"}, detected: []string{"audio/webm", "video/webm"}},
	{name: "a voice note", contentType: "audio/ogg", extensions: []string{".ogg"}, detected: []string{"audio/ogg", "application/ogg"}},
}

// voiceKindOf is the voice note format of a content type and file name that
// agree on one, or nil.
func voiceKindOf(contentType, filename string) *claimedKind {
	declared, ext := normalizeContentType(contentType), strings.ToLower(filepath.Ext(filename))
	for i := range voiceKinds {
		if k := &voiceKinds[i]; declared == k.contentType && slices.Contains(k.extensions, ext) {
			return k
		}
	}
	return nil
}

// validateVoiceNote checks what a client says about a voice note. A voice
// note skips the workspace's list of allowed file types, so nothing but a
// recording's own formats may claim to be one; its bytes are checked once
// uploaded (claimedKindOf).
func validateVoiceNote(p CreateUploadParams) error {
	if p.Voice == nil {
		return nil
	}
	if voiceKindOf(p.ContentType, p.Filename) == nil {
		return apperr.Invalid("attachment: not a voice note format")
	}
	if p.Voice.DurationMs <= 0 || p.Voice.DurationMs > int(maxVoiceNote.Milliseconds()) {
		return apperr.Invalid("attachment: invalid voice note length")
	}
	if n := len(p.Voice.Waveform); n == 0 || n > maxVoiceWaveform || slices.ContainsFunc(p.Voice.Waveform, func(v int) bool { return v < 0 || v > 100 }) {
		return apperr.Invalid("attachment: invalid voice note waveform")
	}
	return nil
}
