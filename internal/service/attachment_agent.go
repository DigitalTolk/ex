package service

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/DigitalTolk/ex/internal/apperr"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/store"
)

// Agent uploads: an agent run stores a file it produced (a screenshot, a
// generated report) so it can attach it to a post. Unlike a browser upload the
// bytes come THROUGH the server — a runner holds no S3 credentials — and the
// whole file is bounded by model.UploadMaxBytes, so buffering it is fine.
//
// The row is bound to the run (Attachment.RunID) and owned by the agent user;
// ForRunPost is what lets exactly that run attach it. The same verification
// as a human upload runs on the stored object (ensureVerified: size, hash,
// content sniff, thumbnails), so an agent cannot get a file into chat that a
// person could not.
//
// Bot uploads (the Mattermost API's POST /api/v4/files) go the same way: the
// bytes come through the server, under the same allow-list, limits and
// checks. The row is the bot's, so only the bot can put it on a message.

// machineUploadTypes is the output allow-list for agents and bots: the
// extension decides the content type, never the caller. No scripts, archives,
// SVG or media — the formats agents and integrations actually produce and
// viewers can open safely (HTML stays download-only in the media handler).
var machineUploadTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".pdf":  "application/pdf",
	".txt":  "text/plain",
	".md":   "text/markdown",
	".csv":  "text/csv",
	".json": "application/json",
	".html": "text/html",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
}

// ErrUnsupportedUploadType rejects an agent or bot upload outside
// machineUploadTypes or the workspace's allowed extensions.
var ErrUnsupportedUploadType = errors.New("attachment: file type not allowed for agent and bot uploads")

// ErrUploadTooLarge rejects an agent or bot upload over model.UploadMaxBytes
// or the workspace's size limit.
var ErrUploadTooLarge = errors.New("attachment: file exceeds the upload limit")

// ErrStorageNotConfigured: there is no object storage to upload to.
var ErrStorageNotConfigured = errors.New("attachment: storage not configured")

const maxUploadFilenameLen = 120

// AgentUploadParams is one run-scoped upload.
type AgentUploadParams struct {
	RunID    string
	AgentID  string // the agent user the run posts as (CreatedBy)
	Filename string // untrusted; sanitised to a base name
	Size     int64  // declared; the bytes must match exactly
	Body     io.Reader
}

// UploadForAgent stores and verifies one file for a run.
func (s *AttachmentService) UploadForAgent(ctx context.Context, p AgentUploadParams) (*model.Attachment, error) {
	if p.RunID == "" || p.AgentID == "" {
		return nil, apperr.Invalid("attachment: run and agent required")
	}
	filename, contentType, err := s.machineUploadType(ctx, p.Filename)
	if err != nil {
		return nil, err
	}
	if !s.machineUploadSizeOK(ctx, p.Size) {
		return nil, ErrUploadTooLarge
	}
	// One byte past the declared size proves a lie without reading further.
	data, err := io.ReadAll(io.LimitReader(p.Body, p.Size+1))
	if err != nil {
		return nil, fmt.Errorf("attachment: read upload: %w", err)
	}
	if int64(len(data)) != p.Size {
		return nil, apperr.Invalid("attachment: upload size mismatch: got %d want %d", len(data), p.Size)
	}
	a := newMachineAttachment(filename, contentType, data, p.AgentID)
	a.RunID = p.RunID
	return s.storeVerified(ctx, a, contentType, data)
}

// BotUploadParams is one file a bot uploads to post.
type BotUploadParams struct {
	BotID    string
	Filename string // untrusted; sanitised to a base name
	Data     []byte
}

// UploadForBot stores and verifies one file a bot will put on its posts,
// under the agent uploads' allow-list, limits and checks.
func (s *AttachmentService) UploadForBot(ctx context.Context, p BotUploadParams) (*model.Attachment, error) {
	filename, contentType, err := s.machineUploadType(ctx, p.Filename)
	if err != nil {
		return nil, err
	}
	if len(p.Data) == 0 {
		return nil, apperr.Invalid("attachment: %s is empty", filename)
	}
	if !s.machineUploadSizeOK(ctx, int64(len(p.Data))) {
		return nil, ErrUploadTooLarge
	}
	return s.storeVerified(ctx, newMachineAttachment(filename, contentType, p.Data, p.BotID), contentType, p.Data)
}

// machineUploadType vets the name of a file an agent or a bot uploads: there
// must be storage, and the extension must be on the allow-list and allowed in
// the workspace. It returns the sanitised name and the type the extension
// decides.
func (s *AttachmentService) machineUploadType(ctx context.Context, name string) (filename, contentType string, err error) {
	if s.signer == nil {
		return "", "", ErrStorageNotConfigured
	}
	filename = sanitizeUploadFilename(name)
	contentType, ok := machineUploadTypes[strings.ToLower(path.Ext(filename))]
	if !ok || s.limits != nil && !s.limits.AllowsExtension(ctx, filename) {
		return "", "", ErrUnsupportedUploadType
	}
	return filename, contentType, nil
}

// machineUploadSizeOK reports whether an agent or bot upload of size bytes
// fits model.UploadMaxBytes and the workspace's limit.
func (s *AttachmentService) machineUploadSizeOK(ctx context.Context, size int64) bool {
	return size > 0 && size <= model.UploadMaxBytes && (s.limits == nil || s.limits.AllowsSize(ctx, size))
}

// newMachineAttachment is the row for bytes the server stores itself.
func newMachineAttachment(filename, contentType string, data []byte, createdBy string) *model.Attachment {
	sum := sha256.Sum256(data)
	id := store.NewID()
	return &model.Attachment{
		ID:          id,
		SHA256:      hex.EncodeToString(sum[:]),
		Size:        int64(len(data)),
		ContentType: contentType,
		Filename:    filename,
		S3Key:       "attachments/" + id,
		CreatedBy:   createdBy,
		CreatedAt:   time.Now(),
	}
}

// storeVerified stores the bytes of a new attachment row and verifies them
// exactly as ProcessUpload does a browser upload, removing both again if
// they fail.
func (s *AttachmentService) storeVerified(ctx context.Context, a *model.Attachment, contentType string, data []byte) (*model.Attachment, error) {
	// The same content checks a browser upload gets at process time, on the
	// bytes in hand: a PNG must decode as a PNG, a PDF must start like one.
	cfg, _, release, err := inspectContent(ctx, a, contentType, bufio.NewReader(bytes.NewReader(data)), false)
	release()
	if err != nil {
		return nil, err
	}
	a.Width, a.Height = cfg.Width, cfg.Height
	if err := s.signer.PutObject(ctx, a.S3Key, contentType, data); err != nil {
		return nil, fmt.Errorf("attachment: store upload: %w", err)
	}
	if err := s.attachments.Create(ctx, a); err != nil {
		s.discardObject(ctx, a.S3Key)
		return nil, fmt.Errorf("attachment: create: %w", err)
	}
	// Records the verified ETag and writes thumbnails from the stored object,
	// exactly as ProcessUpload does for a browser upload.
	if err := s.ensureVerified(ctx, a); err != nil {
		s.discardObject(ctx, a.S3Key)
		if delErr := s.attachments.Delete(ctx, a.ID); delErr != nil {
			slog.WarnContext(ctx, "agent upload: row cleanup failed", "attachmentID", a.ID, "error", delErr)
		}
		return nil, err
	}
	return a, nil
}

// importImageTypes are the image types the server may import.
var importImageTypes = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp",
}

// ImportImageParams is one image the server fetched itself.
type ImportImageParams struct {
	Name      string // a base name without extension; the type adds one
	CreatedBy string
	Data      []byte
}

// ImportImage stores an image the server fetched from an integration (a
// CliffHub system's screenshot), typed by its bytes and verified like any
// upload. The row is nobody's draft: the caller takes a reference on it.
func (s *AttachmentService) ImportImage(ctx context.Context, p ImportImageParams) (*model.Attachment, error) {
	if s.signer == nil {
		return nil, ErrStorageNotConfigured
	}
	if len(p.Data) == 0 || int64(len(p.Data)) > model.UploadMaxBytes {
		return nil, ErrUploadTooLarge
	}
	contentType := http.DetectContentType(p.Data)
	ext, ok := importImageTypes[contentType]
	if !ok {
		return nil, ErrUnsupportedUploadType
	}
	a := newMachineAttachment(sanitizeUploadFilename(p.Name)+ext, contentType, p.Data, p.CreatedBy)
	return s.storeVerified(ctx, a, contentType, p.Data)
}

func (s *AttachmentService) discardObject(ctx context.Context, key string) {
	if err := s.signer.DeleteObject(ctx, key); err != nil {
		slog.WarnContext(ctx, "agent upload: object cleanup failed", "key", key, "error", err)
	}
}

// sanitizeUploadFilename reduces an untrusted name to a plain base name: no
// directories, no control characters, no leading dots, bounded length, the
// extension kept intact so the type lookup sees it.
func sanitizeUploadFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	name = strings.TrimLeft(strings.TrimSpace(b.String()), ".")
	if name == "" || name == "/" {
		return "file"
	}
	if len(name) > maxUploadFilenameLen {
		ext := path.Ext(name)
		name = name[:maxUploadFilenameLen-len(ext)] + ext
	}
	return name
}
