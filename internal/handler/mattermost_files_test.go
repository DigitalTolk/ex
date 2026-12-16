package handler

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
	"github.com/DigitalTolk/ex/internal/store"
)

// keepTypeSigner keeps each object's content type with it, as S3 does.
type keepTypeSigner struct{ *fakeSigner }

func (s keepTypeSigner) PutObject(ctx context.Context, key, contentType string, body []byte) error {
	s.objectTypes[key] = contentType
	return s.fakeSigner.PutObject(ctx, key, contentType, body)
}

// mmPart is one part of a multipart upload: a file when it has a file name.
type mmPart struct{ field, filename, body string }

// mmMultipart encodes parts in the order given, as Python's requests and
// Mattermost's own clients do.
func mmMultipart(t *testing.T, parts ...mmPart) (body *bytes.Buffer, contentType string) {
	t.Helper()
	body = &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	for _, p := range parts {
		var w io.Writer
		var err error
		if p.filename != "" {
			w, err = mw.CreateFormFile(p.field, p.filename)
		} else {
			w, err = mw.CreateFormField(p.field)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, p.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return body, mw.FormDataContentType()
}

// upload sends a request to POST /api/v4/files as the fixture's bot.
func (f *botAPIFixture) upload(query, contentType string, body io.Reader) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v4/files"+query, body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+f.botToken)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

func (f *botAPIFixture) uploadParts(t *testing.T, query string, parts ...mmPart) *httptest.ResponseRecorder {
	t.Helper()
	body, contentType := mmMultipart(t, parts...)
	return f.upload(query, contentType, body)
}

type mmUploadResponse struct {
	FileInfos []mmFileInfo `json:"file_infos"`
	ClientIDs []string     `json:"client_ids"`
}

func pngBytes(t *testing.T, w, h int) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// The uptime report's flow: upload a spreadsheet to the direct channel (the
// file before the channel_id, as requests encodes it), then post it.
func TestMattermostAPI_UploadFileThenPostIt(t *testing.T) {
	f := newBotAPIFixture(t)
	rec := f.uploadParts(t, "",
		mmPart{field: "files", filename: "uptime-report-20261204-132740.xlsx", body: "PK\x03\x04 sheet"},
		mmPart{field: "channel_id", body: "dm-1"},
	)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"client_ids":[]`) {
		t.Errorf("client_ids must be an empty list, got %s", rec.Body.String())
	}
	got := decodeBody[mmUploadResponse](t, rec)
	if len(got.FileInfos) != 1 {
		t.Fatalf("file_infos = %+v", got.FileInfos)
	}
	info := got.FileInfos[0]
	if info.ID == "" || info.UserID != f.bot.ID || info.ChannelID != "dm-1" || info.Name != "uptime-report-20261204-132740.xlsx" ||
		info.Extension != "xlsx" || info.Size != int64(len("PK\x03\x04 sheet")) || info.CreateAt == 0 || info.UpdateAt != info.CreateAt ||
		info.MimeType != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("file info = %+v", info)
	}
	if a := f.stored.byID[info.ID]; a == nil || a.CreatedBy != f.bot.ID || a.VerifiedETag == "" {
		t.Fatalf("stored row = %+v, want the bot's verified upload", a)
	}

	rec = f.do(http.MethodPost, "/api/v4/posts", "Bearer "+f.botToken,
		fmt.Sprintf(`{"channel_id":"dm-1","message":"Uptime report","file_ids":[%q]}`, info.ID))
	if rec.Code != http.StatusCreated {
		t.Fatalf("post = %d %s", rec.Code, rec.Body.String())
	}
	if post := decodeBody[mmPost](t, rec); !slices.Equal(post.FileIDs, []string{info.ID}) {
		t.Fatalf("post file_ids = %v", post.FileIDs)
	}
	if len(f.messages.files) != 1 || !slices.Equal(f.messages.files[0], []string{info.ID}) {
		t.Fatalf("sent with files %v", f.messages.files)
	}
}

// The channel may come first, as a form field or in the query; client_ids
// come back in the order given, and an image reports its size.
func TestMattermostAPI_UploadFileForms(t *testing.T) {
	f := newBotAPIFixture(t)
	rec := f.uploadParts(t, "",
		mmPart{field: "channel_id", body: "ch-incidents"},
		mmPart{field: "client_ids", body: "c-1"},
		mmPart{field: "files", filename: "graph.png", body: pngBytes(t, 3, 2)},
		mmPart{field: "client_ids", body: "c-2"},
		mmPart{field: "files", filename: "notes.txt", body: "all green"},
		mmPart{field: "comment", body: "ignored"},
	)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
	}
	got := decodeBody[mmUploadResponse](t, rec)
	if !slices.Equal(got.ClientIDs, []string{"c-1", "c-2"}) || len(got.FileInfos) != 2 {
		t.Fatalf("response = %+v", got)
	}
	if png := got.FileInfos[0]; png.Width != 3 || png.Height != 2 || png.MimeType != "image/png" || png.ChannelID != "ch-incidents" {
		t.Fatalf("image info = %+v", png)
	}
	if txt := got.FileInfos[1]; txt.Width != 0 || txt.Extension != "txt" || txt.MimeType != "text/plain" {
		t.Fatalf("text info = %+v", txt)
	}

	rec = f.uploadParts(t, "?channel_id=ch-incidents",
		mmPart{field: "channel_id", body: "ch-incidents"},
		mmPart{field: "files", filename: "a.txt", body: "a"},
	)
	if rec.Code != http.StatusCreated || decodeBody[mmUploadResponse](t, rec).FileInfos[0].ChannelID != "ch-incidents" {
		t.Fatalf("channel in the query = %d %s", rec.Code, rec.Body.String())
	}
}

// zeros is an endless body of zero bytes.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestMattermostAPI_UploadFileRefusals(t *testing.T) {
	file := mmPart{field: "files", filename: "a.txt", body: "a"}
	channel := mmPart{field: "channel_id", body: "ch-incidents"}

	t.Run("malformed requests", func(t *testing.T) {
		f := newBotAPIFixture(t)
		const boundary = "b0undary"
		truncated := func(disposition string) io.Reader {
			return strings.NewReader("--" + boundary + "\r\nContent-Disposition: form-data; " + disposition + "\r\n\r\nch-inc")
		}
		multipartType := "multipart/form-data; boundary=" + boundary
		for name, c := range map[string]struct {
			contentType string
			body        io.Reader
		}{
			"not a form":       {"application/json", strings.NewReader(`{}`)},
			"truncated field":  {multipartType, truncated(`name="channel_id"`)},
			"truncated file":   {multipartType, truncated(`name="files"; filename="a.txt"`)},
			"broken file part": {multipartType, strings.NewReader("--" + boundary + "\r\nbroken header\r\n\r\n")},
		} {
			rec := f.upload("", c.contentType, c.body)
			if e := decodeBody[mmError](t, rec); rec.Code != http.StatusBadRequest || e.ID != mmErrUploadRead {
				t.Errorf("%s = %d %+v", name, rec.Code, e)
			}
		}
	})

	t.Run("a request over the limit", func(t *testing.T) {
		f := newBotAPIFixture(t)
		head := "--b\r\nContent-Disposition: form-data; name=\"files\"; filename=\"big.txt\"\r\n\r\n"
		rec := f.upload("", "multipart/form-data; boundary=b", io.MultiReader(strings.NewReader(head), io.LimitReader(zeros{}, mmUploadMaxBody)))
		if e := decodeBody[mmError](t, rec); rec.Code != http.StatusRequestEntityTooLarge || e.ID != mmErrUploadSize {
			t.Fatalf("oversized = %d %+v", rec.Code, e)
		}
	})

	t.Run("form errors", func(t *testing.T) {
		f := newBotAPIFixture(t)
		tooMany := []mmPart{channel}
		for range service.MaxAttachmentsPerMessage + 1 {
			tooMany = append(tooMany, file)
		}
		for name, c := range map[string]struct {
			query string
			parts []mmPart
			id    string
		}{
			"no channel":           {"", []mmPart{file}, mmErrParam},
			"conflicting channels": {"?channel_id=ch-other", []mmPart{channel, file}, mmErrUploadChannel},
			"no files":             {"", []mmPart{channel}, mmErrUploadCount},
			"client_ids mismatch":  {"", []mmPart{channel, {field: "client_ids", body: "c-1"}, file, file}, mmErrUploadCount},
			"too many files":       {"", tooMany, mmErrUploadCount},
		} {
			rec := f.uploadParts(t, c.query, c.parts...)
			if e := decodeBody[mmError](t, rec); rec.Code != http.StatusBadRequest || e.ID != c.id {
				t.Errorf("%s = %d %+v, want 400 %s", name, rec.Code, e, c.id)
			}
		}
		if len(f.stored.byID) != 0 {
			t.Fatalf("stored %d files from refused requests", len(f.stored.byID))
		}
	})

	t.Run("refused by the services", func(t *testing.T) {
		for name, c := range map[string]struct {
			setup  func(f *botAPIFixture)
			file   mmPart
			status int
			id     string
		}{
			"not a member": {func(f *botAPIFixture) {
				f.messages.accessErr = fmt.Errorf("message: not a channel member: %w", service.ErrForbidden)
			}, file, http.StatusForbidden, mmErrPermissions},
			"no such chat": {func(f *botAPIFixture) {
				f.messages.accessErr = fmt.Errorf("message: get conversation: %w", store.ErrNotFound)
			}, file, http.StatusNotFound, mmErrNoChannel},
			"type not allowed": {func(*botAPIFixture) {}, mmPart{field: "files", filename: "run.sh", body: "echo"}, http.StatusUnsupportedMediaType, mmErrParam},
			"empty file":       {func(*botAPIFixture) {}, mmPart{field: "files", filename: "a.txt"}, http.StatusBadRequest, mmErrParam},
			"over the workspace limit": {func(f *botAPIFixture) {
				svc := service.NewAttachmentService(f.stored, &fakeSigner{}, nil)
				svc.SetUploadLimits(fixedLimitsH{ext: true, size: false})
				f.files.MattermostFiles = svc
			}, file, http.StatusRequestEntityTooLarge, mmErrUploadSize},
			"over the upload limit": {func(*botAPIFixture) {}, mmPart{field: "files", filename: "a.txt", body: strings.Repeat("x", model.UploadMaxBytes+1)}, http.StatusRequestEntityTooLarge, mmErrUploadSize},
			"no storage": {func(f *botAPIFixture) {
				f.files.MattermostFiles = service.NewAttachmentService(f.stored, nil, nil)
			}, file, http.StatusNotImplemented, mmErrUploadOff},
		} {
			f := newBotAPIFixture(t)
			c.setup(f)
			rec := f.uploadParts(t, "", channel, c.file)
			if e := decodeBody[mmError](t, rec); rec.Code != c.status || e.ID != c.id {
				t.Errorf("%s = %d %+v, want %d %s", name, rec.Code, e, c.status, c.id)
			}
		}
	})
}
