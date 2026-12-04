package service

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
)

func TestImportImage_StoresAndVerifiesTypedByBytes(t *testing.T) {
	svc, st, signer := newAgentUploadSvc()
	data := agentPNG(t)
	a, err := svc.ImportImage(context.Background(), ImportImageParams{Name: "../shots/Home page", CreatedBy: "u-1", Data: data})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if a.ContentType != "image/png" || a.Filename != "Home page.png" || a.CreatedBy != "u-1" || a.RunID != "" {
		t.Fatalf("row = %+v", a)
	}
	if a.Size != int64(len(data)) || a.SHA256 != sha256Hex(data) || a.S3Key != "attachments/"+a.ID || a.Width != 2 || a.Height != 2 {
		t.Fatalf("row = %+v", a)
	}
	if got := signer.objects[a.S3Key]; !bytes.Equal(got, data) {
		t.Fatal("object bytes differ")
	}
	if st.byID[a.ID].VerifiedETag == "" {
		t.Fatalf("not verified: %+v", st.byID[a.ID])
	}
}

func TestImportImage_Rejections(t *testing.T) {
	ctx := context.Background()
	t.Run("no storage", func(t *testing.T) {
		svc := NewAttachmentService(newMockAttachmentStore(), nil, nil)
		if _, err := svc.ImportImage(ctx, ImportImageParams{Name: "a", Data: agentPNG(t)}); err == nil || !strings.Contains(err.Error(), "storage not configured") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("size bounds", func(t *testing.T) {
		svc, _, _ := newAgentUploadSvc()
		for _, data := range [][]byte{nil, make([]byte, model.UploadMaxBytes+1)} {
			if _, err := svc.ImportImage(ctx, ImportImageParams{Name: "a", Data: data}); !errors.Is(err, ErrUploadTooLarge) {
				t.Fatalf("size %d: %v", len(data), err)
			}
		}
	})
	t.Run("not an image", func(t *testing.T) {
		svc, _, signer := newAgentUploadSvc()
		if _, err := svc.ImportImage(ctx, ImportImageParams{Name: "a", Data: []byte("hello, plain text")}); !errors.Is(err, ErrUnsupportedUploadType) {
			t.Fatalf("err = %v", err)
		}
		if len(signer.objects) != 0 {
			t.Fatal("refused bytes were stored")
		}
	})
	t.Run("bytes that only look like an image fail verification", func(t *testing.T) {
		svc, st, _ := newAgentUploadSvc()
		data := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
		if _, err := svc.ImportImage(ctx, ImportImageParams{Name: "a", Data: data}); err == nil {
			t.Fatal("expected verification error")
		}
		if len(st.byID) != 0 {
			t.Fatalf("row left behind: %v", st.byID)
		}
	})
}
