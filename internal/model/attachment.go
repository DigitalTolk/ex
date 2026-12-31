package model

import "time"

// Attachment is a file uploaded to object storage and tracked in DynamoDB so
// messages can reference it by ID. SHA256 dedupes uploads of the same content
// to a single S3 object; MessageIDs is the (Dynamo string-set-backed) refcount
// — when it drops to zero the S3 object and Attachment row are removed.
type Attachment struct {
	ID          string `json:"id" dynamodbav:"id"`
	SHA256      string `json:"sha256" dynamodbav:"sha256"`
	Size        int64  `json:"size" dynamodbav:"size"`
	ContentType string `json:"contentType" dynamodbav:"contentType"`
	Filename    string `json:"filename" dynamodbav:"filename"`
	S3Key       string `json:"-" dynamodbav:"s3Key"`
	URL         string `json:"url,omitempty" dynamodbav:"-"`         // resolved at fetch time, inline (used by <img>/preview)
	DownloadURL string `json:"downloadURL,omitempty" dynamodbav:"-"` // resolved at fetch time, forces Content-Disposition: attachment
	// ThumbnailS3Key is a 2x WebP preview for the large single-image
	// message attachment renderer. SquareThumbnailS3Key is a 2x WebP
	// square crop for compact multi-attachment rows and sidebars.
	ThumbnailS3Key       string `json:"-" dynamodbav:"thumbnailS3Key,omitempty"`
	SquareThumbnailS3Key string `json:"-" dynamodbav:"squareThumbnailS3Key,omitempty"`
	ThumbnailURL         string `json:"thumbnailURL,omitempty" dynamodbav:"-"`
	SquareThumbnailURL   string `json:"squareThumbnailURL,omitempty" dynamodbav:"-"`
	// Width and Height are the intrinsic pixel dimensions of an
	// image attachment. Detected at upload time from the image's
	// own headers and persisted so the frontend can render the
	// <img> with explicit width/height attributes — that reserves
	// the layout box on first paint and stops the message list
	// from shifting as the image decodes. Zero for non-image
	// attachments and for image attachments uploaded before this
	// field existed (lazy-backfilled on next read).
	Width  int `json:"width,omitempty" dynamodbav:"width,omitempty"`
	Height int `json:"height,omitempty" dynamodbav:"height,omitempty"`
	// Voice is set on a voice note, recorded in the message box.
	Voice     *VoiceNote `json:"voice,omitempty" dynamodbav:"voice,omitempty"`
	CreatedBy string     `json:"createdBy" dynamodbav:"createdBy"`
	CreatedAt time.Time  `json:"createdAt" dynamodbav:"createdAt"`
	// MessageIDs is the set of message IDs currently referencing this
	// attachment. Maintained as a Dynamo string set; never serialized to JSON.
	MessageIDs []string `json:"-" dynamodbav:"messageIDs,omitempty,stringset"`
	// MultipartUploadID is the S3 multipart upload in progress for S3Key, so
	// re-attaching the same file resumes it instead of starting over.
	MultipartUploadID string `json:"-" dynamodbav:"multipartUploadId,omitempty"`
	// VerifiedETag is the ETag of the object version the server verified
	// (size, SHA-256, content type). Later uses only re-read the object when
	// its current ETag differs.
	VerifiedETag string `json:"-" dynamodbav:"verifiedEtag,omitempty"`
	// RunID is set on files an agent run uploaded through the run-scoped
	// API. Only that run may attach them to its posts: CreatedBy is the agent
	// user, which is shared, so the run binding is what keeps one invoker's
	// output out of another invoker's thread.
	RunID string `json:"-" dynamodbav:"runID,omitempty"`
}

// VoiceNote is what a voice note shows before any of its audio is loaded,
// measured by the recording client.
type VoiceNote struct {
	DurationMs int `json:"durationMs" dynamodbav:"durationMs"`
	// Waveform is the loudness over the note, evenly spaced, 0 to 100.
	Waveform []int `json:"waveform" dynamodbav:"waveform"`
}

// IsImage returns true when the content type starts with "image/".
func (a *Attachment) IsImage() bool {
	if a == nil {
		return false
	}
	return len(a.ContentType) >= 6 && a.ContentType[:6] == "image/"
}
