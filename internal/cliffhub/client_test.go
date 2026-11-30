package cliffhub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const clientTestKey = "test-api-key-0123456789abcdef0123"

// clientTestServer serves h and returns a client pointed at it (with a
// trailing slash, which New trims).
func clientTestServer(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", clientTestKey)
}

func clientTestStr(s string) *string { return &s }

func TestConfigured(t *testing.T) {
	var nilClient *Client
	if nilClient.Configured() {
		t.Error("nil client reports configured")
	}
	if New("", "k").Configured() {
		t.Error("client without base URL reports configured")
	}
	if !New("https://cliffhub.example.com", "k").Configured() {
		t.Error("client with base URL reports not configured")
	}
}

func TestNotConfiguredCallsFail(t *testing.T) {
	c := New("", "")
	ctx := context.Background()
	if _, _, _, err := c.ListSystems(ctx, ""); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("ListSystems err = %v", err)
	}
	if _, err := c.CreateSystem(ctx, "a@example.com", SystemInput{}); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("CreateSystem err = %v", err)
	}
	if _, err := c.ScreenImage(ctx, "s1", "sc1"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("ScreenImage err = %v", err)
	}
	if _, err := c.CreateScreen(ctx, "a@example.com", "s1", ScreenInput{}, nil); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("CreateScreen err = %v", err)
	}
	if err := c.DeleteScreen(ctx, "a@example.com", "s1", "sc1"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("DeleteScreen err = %v", err)
	}
}

func TestListSystems(t *testing.T) {
	t.Run("full list with its ETag", func(t *testing.T) {
		c := clientTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/api/ex/systems" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			if r.Header.Get("Authorization") != "Bearer "+clientTestKey || r.Header.Get("Accept") != "application/json" {
				t.Errorf("headers = %v", r.Header)
			}
			if r.Header.Get("If-None-Match") != "" || r.Header.Get("X-Ex-Actor") != "" || r.Header.Get("Content-Type") != "" {
				t.Errorf("unexpected headers = %v", r.Header)
			}
			w.Header().Set("ETag", `"v2"`)
			_, _ = io.WriteString(w, `{"data":[{"id":"s1","name":"Shop","agent_instructions":"be nice",
				"agent_emails":["a@example.com"],"is_active":true,
				"repo_links":[{"label":"api","url":"https://git.example.com/api","role":"backend","default_branch":"main"}],
				"screens":[{"id":"sc1","page":"Home","image_sha256":"abc"}]}]}`)
		})
		systems, etag, notModified, err := c.ListSystems(context.Background(), "")
		if err != nil || notModified || etag != `"v2"` {
			t.Fatalf("etag = %q, notModified = %v, err = %v", etag, notModified, err)
		}
		if len(systems) != 1 {
			t.Fatalf("systems = %+v", systems)
		}
		s := systems[0]
		if s.ID != "s1" || s.Instructions != "be nice" || !s.IsActive || len(s.AgentEmails) != 1 ||
			len(s.RepoLinks) != 1 || s.RepoLinks[0].DefaultBranch != "main" || len(s.Screens) != 1 || s.Screens[0].ImageSHA256 != "abc" {
			t.Errorf("system = %+v", s)
		}
	})
	t.Run("not modified keeps the ETag", func(t *testing.T) {
		c := clientTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Errorf("If-None-Match = %q", r.Header.Get("If-None-Match"))
			}
			w.WriteHeader(http.StatusNotModified)
		})
		systems, etag, notModified, err := c.ListSystems(context.Background(), `"v1"`)
		if err != nil || !notModified || etag != `"v1"` || systems != nil {
			t.Fatalf("systems = %v, etag = %q, notModified = %v, err = %v", systems, etag, notModified, err)
		}
	})
	t.Run("refusal", func(t *testing.T) {
		c := clientTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"bad key"}`)
		})
		_, _, _, err := c.ListSystems(context.Background(), "")
		var ce *Error
		if !errors.As(err, &ce) || ce.Status != http.StatusUnauthorized || ce.Message != "bad key" {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("undecodable list", func(t *testing.T) {
		c := clientTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `not json`)
		})
		if _, _, _, err := c.ListSystems(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "decode systems") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestCreateAndUpdateSystem(t *testing.T) {
	type seen struct {
		method, path, actor, contentType string
		body                             map[string]any
	}
	var got seen
	c := clientTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = seen{method: r.Method, path: r.URL.Path, actor: r.Header.Get("X-Ex-Actor"), contentType: r.Header.Get("Content-Type")}
		_ = json.NewDecoder(r.Body).Decode(&got.body)
		_, _ = io.WriteString(w, `{"id":"s9","name":"Shop","agent_employees":[{"email":"a@example.com"}],"theme_css":"x{}"}`)
	})
	ctx := context.Background()

	sys, err := c.CreateSystem(ctx, "a@example.com", SystemInput{Name: clientTestStr("Shop")})
	if err != nil {
		t.Fatalf("CreateSystem: %v", err)
	}
	if sys.ID != "s9" || len(sys.AgentEmployees) != 1 || sys.AgentEmployees[0].Email != "a@example.com" || sys.ThemeCSS != "x{}" {
		t.Errorf("system = %+v", sys)
	}
	if got.method != http.MethodPost || got.path != "/api/ex/systems" || got.actor != "a@example.com" || got.contentType != "application/json" {
		t.Errorf("create request = %+v", got)
	}
	if len(got.body) != 1 || got.body["name"] != "Shop" {
		t.Errorf("create body = %v (only set fields are sent)", got.body)
	}

	links := []RepoLink{{Label: "api", URL: "https://git.example.com/api"}}
	if _, err := c.UpdateSystem(ctx, "b@example.com", "s9", SystemInput{RepoLinks: &links}); err != nil {
		t.Fatalf("UpdateSystem: %v", err)
	}
	if got.method != http.MethodPatch || got.path != "/api/ex/systems/s9" || got.actor != "b@example.com" {
		t.Errorf("update request = %+v", got)
	}
	if _, ok := got.body["repo_links"]; !ok || len(got.body) != 1 {
		t.Errorf("update body = %v", got.body)
	}
}

func TestWriteErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("refusal", func(t *testing.T) {
		c := clientTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"message":"invalid","errors":{"name":["name taken"]}}`)
		})
		_, err := c.CreateSystem(ctx, "a@example.com", SystemInput{})
		if err == nil || err.Error() != "cliffhub: 422 name taken" {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("undecodable response", func(t *testing.T) {
		c := clientTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `[`)
		})
		if _, err := c.UpdateSystem(ctx, "a@example.com", "s1", SystemInput{}); err == nil || !strings.Contains(err.Error(), "decode system") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("encode failure", func(t *testing.T) {
		orig := marshalJSON
		defer func() { marshalJSON = orig }()
		marshalJSON = func(any) ([]byte, error) { return nil, errors.New("boom") }
		c := clientTestServer(t, func(http.ResponseWriter, *http.Request) {
			t.Error("nothing should be sent")
		})
		if _, err := c.CreateSystem(ctx, "a@example.com", SystemInput{}); err == nil || !strings.Contains(err.Error(), "encode system") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestScreenImage(t *testing.T) {
	c := clientTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/ex/systems/s1/screens/sc1/image" {
			_, _ = w.Write([]byte("PNGDATA"))
			return
		}
		http.NotFound(w, r)
	})
	img, err := c.ScreenImage(context.Background(), "s1", "sc1")
	if err != nil || string(img) != "PNGDATA" {
		t.Fatalf("img = %q, err = %v", img, err)
	}
	if _, err := c.ScreenImage(context.Background(), "s1", "gone"); err == nil {
		t.Fatal("missing image: want an error")
	}
}

func TestScreenWrites(t *testing.T) {
	ctx := context.Background()
	in := ScreenInput{Page: "Home", Description: "landing", Viewport: "desktop", State: "empty", SeenBy: "guest", Route: "/"}
	type seen struct {
		method, path, actor string
		fields              map[string]string
		image               string
		hasImage            bool
	}
	var got seen
	c := clientTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = seen{method: r.Method, path: r.URL.Path, actor: r.Header.Get("X-Ex-Actor"), fields: map[string]string{}}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			t.Errorf("content type = %q", r.Header.Get("Content-Type"))
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse: %v", err)
		}
		for k, v := range r.MultipartForm.Value {
			got.fields[k] = v[0]
		}
		if f, _, err := r.FormFile("image"); err == nil {
			b, _ := io.ReadAll(f)
			got.image, got.hasImage = string(b), true
		}
		_, _ = io.WriteString(w, `{"id":"sc7","page":"Home","image_sha256":"def"}`)
	})

	sc, err := c.CreateScreen(ctx, "a@example.com", "s1", in, []byte("IMG"))
	if err != nil {
		t.Fatalf("CreateScreen: %v", err)
	}
	if sc.ID != "sc7" || sc.ImageSHA256 != "def" {
		t.Errorf("screen = %+v", sc)
	}
	want := map[string]string{"page": "Home", "description": "landing", "viewport": "desktop", "state": "empty", "seen_by": "guest", "route": "/"}
	if got.method != http.MethodPost || got.path != "/api/ex/systems/s1/screens" || got.actor != "a@example.com" ||
		!got.hasImage || got.image != "IMG" || fmt.Sprint(got.fields) != fmt.Sprint(want) {
		t.Errorf("create request = %+v", got)
	}

	if _, err := c.UpdateScreen(ctx, "a@example.com", "s1", "sc7", in, nil); err != nil {
		t.Fatalf("UpdateScreen: %v", err)
	}
	if got.method != http.MethodPatch || got.path != "/api/ex/systems/s1/screens/sc7" || got.hasImage {
		t.Errorf("update request = %+v (no image part without an image)", got)
	}
}

func TestScreenWriteErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("refusal", func(t *testing.T) {
		c := clientTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"message":"no","error_code":"unknown_actor"}`)
		})
		_, err := c.CreateScreen(ctx, "x@example.com", "s1", ScreenInput{}, nil)
		if !UnknownActor(err) {
			t.Fatalf("err = %v, want unknown actor", err)
		}
	})
	t.Run("undecodable response", func(t *testing.T) {
		c := clientTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `nope`)
		})
		if _, err := c.UpdateScreen(ctx, "a@example.com", "s1", "sc1", ScreenInput{}, nil); err == nil || !strings.Contains(err.Error(), "decode screen") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestDeleteScreen(t *testing.T) {
	ctx := context.Background()
	status := http.StatusNoContent
	var method, path, actor string
	c := clientTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, actor = r.Method, r.URL.Path, r.Header.Get("X-Ex-Actor")
		w.WriteHeader(status)
	})
	if err := c.DeleteScreen(ctx, "a@example.com", "s1", "sc1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if method != http.MethodDelete || path != "/api/ex/systems/s1/screens/sc1" || actor != "a@example.com" {
		t.Errorf("request = %s %s as %q", method, path, actor)
	}
	status = http.StatusNotFound
	if err := c.DeleteScreen(ctx, "a@example.com", "s1", "sc1"); err != nil {
		t.Fatalf("a screen already gone counts as removed, got %v", err)
	}
	status = http.StatusInternalServerError
	var ce *Error
	if err := c.DeleteScreen(ctx, "a@example.com", "s1", "sc1"); !errors.As(err, &ce) || ce.Status != http.StatusInternalServerError {
		t.Fatalf("err = %v", err)
	}
}

func TestDoTransportFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("bad base URL", func(t *testing.T) {
		c := New("http://bad\x7f host", clientTestKey)
		if _, err := c.ScreenImage(ctx, "s1", "sc1"); err == nil || !strings.Contains(err.Error(), "cliffhub: request") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		c := New(url, clientTestKey)
		if _, err := c.ScreenImage(ctx, "s1", "sc1"); err == nil || !strings.Contains(err.Error(), "GET /api/ex/systems/s1/screens/sc1/image") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("body cut short", func(t *testing.T) {
		c := clientTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(w, "short")
		})
		if _, err := c.ScreenImage(ctx, "s1", "sc1"); err == nil || !strings.Contains(err.Error(), "cliffhub: read") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestErrorDetails(t *testing.T) {
	for _, tc := range []struct {
		name, body, code, message string
	}{
		{"plain text body", "  gateway down \n", "", "gateway down"},
		{"message only", `{"message":"nope","error_code":"x"}`, "x", "nope"},
		{"first field error by name", `{"message":"invalid","errors":{"b":["b bad"],"a":[],"c":["c bad"]}}`, "", "b bad"},
		{"empty field errors fall back to message", `{"message":"invalid","errors":{"a":[]}}`, "", "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := errorCode([]byte(tc.body)); got != tc.code {
				t.Errorf("errorCode = %q, want %q", got, tc.code)
			}
			if got := errorMessage([]byte(tc.body)); got != tc.message {
				t.Errorf("errorMessage = %q, want %q", got, tc.message)
			}
		})
	}
}

func TestUnknownActor(t *testing.T) {
	if !UnknownActor(fmt.Errorf("wrapped: %w", &Error{Status: 403, Code: "unknown_actor"})) {
		t.Error("wrapped unknown_actor not recognised")
	}
	if UnknownActor(&Error{Status: 403, Code: "forbidden"}) {
		t.Error("other code taken as unknown actor")
	}
	if UnknownActor(errors.New("plain")) {
		t.Error("plain error taken as unknown actor")
	}
	if got := (&Error{Status: 404, Message: "gone"}).Error(); got != "cliffhub: 404 gone" {
		t.Errorf("Error() = %q", got)
	}
}
