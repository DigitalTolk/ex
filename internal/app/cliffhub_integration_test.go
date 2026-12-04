//go:build integration

package app

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// appCliffHubLog captures slog output for the test.
type appCliffHubLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *appCliffHubLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *appCliffHubLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// A CliffHub URL without a real key leaves projects in ex and says why; the
// boot never fails over a missing secret.
func TestBootWithCliffHubURLButNoKeyKeepsProjectsInEx(t *testing.T) {
	for _, key := range []string{"", "bar"} {
		t.Run("key "+key, func(t *testing.T) {
			cfg := baseConfig(t)
			cfg.CliffHubURL, cfg.CliffHubAPIKey = "https://cliffhub.example.com", key
			logs := &appCliffHubLog{}
			orig := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
			a := boot(t, cfg)
			slog.SetDefault(orig)
			if a.agents.cliffhubProjects != nil {
				t.Fatal("CliffHub projects came up without a real key")
			}
			if !strings.Contains(logs.String(), "CLIFFHUB_URL is set but CLIFFHUB_API_KEY is missing") {
				t.Fatalf("no warning logged: %s", logs.String())
			}
			a.close()
			a.jobs.Wait()
		})
	}
}

// Without a CliffHub URL nothing is said and nothing starts.
func TestBootWithoutCliffHubIsQuiet(t *testing.T) {
	cfg := baseConfig(t)
	logs := &appCliffHubLog{}
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	a := boot(t, cfg)
	slog.SetDefault(orig)
	if a.agents.cliffhubProjects != nil || strings.Contains(logs.String(), "CLIFFHUB") {
		t.Fatalf("cliffhub without a URL: projects %v, logs %s", a.agents.cliffhubProjects, logs.String())
	}
	a.close()
	a.jobs.Wait()
}
