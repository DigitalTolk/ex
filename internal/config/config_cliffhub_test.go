package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

// cliffHubClearEnv unsets every CLIFFHUB_* variable for the test and
// restores it afterwards.
func cliffHubClearEnv(t *testing.T) {
	t.Helper()
	clearEnv(t)
	for _, k := range []string{
		"CLIFFHUB_URL", "CLIFFHUB_API_KEY", "CLIFFHUB_WEB_URL", "CLIFFHUB_FALLBACK_ACTOR",
		"CLIFFHUB_EMAIL_MAP", "CLIFFHUB_SYNC_INTERVAL",
	} {
		t.Setenv(k, "") // registers the restore
		_ = os.Unsetenv(k)
	}
	t.Setenv("ENV", "development")
}

func TestLoadCliffHub(t *testing.T) {
	t.Run("off by default, every minute", func(t *testing.T) {
		cliffHubClearEnv(t)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.CliffHubURL != "" || cfg.CliffHubAPIKey != "" || cfg.CliffHubEnabled() {
			t.Errorf("url = %q, key = %q, enabled = %v; want off", cfg.CliffHubURL, cfg.CliffHubAPIKey, cfg.CliffHubEnabled())
		}
		if cfg.CliffHubSyncInterval != time.Minute {
			t.Errorf("interval = %v, want 1m", cfg.CliffHubSyncInterval)
		}
	})
	t.Run("configured", func(t *testing.T) {
		cliffHubClearEnv(t)
		t.Setenv("CLIFFHUB_URL", "https://cliffhub.example.com")
		t.Setenv("CLIFFHUB_API_KEY", strings.Repeat("k", 32))
		t.Setenv("CLIFFHUB_WEB_URL", "https://app.example.com")
		t.Setenv("CLIFFHUB_FALLBACK_ACTOR", "dev@example.com")
		t.Setenv("CLIFFHUB_EMAIL_MAP", "a@example.com=b@example.com,c@example.com=d@example.com")
		t.Setenv("CLIFFHUB_SYNC_INTERVAL", "5m")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !cfg.CliffHubEnabled() {
			t.Error("CliffHubEnabled = false with a URL and a 32-char key")
		}
		if cfg.CliffHubWebURL != "https://app.example.com" || cfg.CliffHubFallbackActor != "dev@example.com" ||
			cfg.CliffHubEmailMap != "a@example.com=b@example.com,c@example.com=d@example.com" ||
			cfg.CliffHubSyncInterval != 5*time.Minute {
			t.Errorf("cfg = %+v", cfg)
		}
	})
	for _, bad := range []string{"abc", "-1m", "0"} {
		t.Run("rejects interval "+bad, func(t *testing.T) {
			cliffHubClearEnv(t)
			t.Setenv("CLIFFHUB_SYNC_INTERVAL", bad)
			if _, err := Load(); err == nil {
				t.Fatalf("Load with CLIFFHUB_SYNC_INTERVAL=%q should fail", bad)
			}
		})
	}
}

func TestCliffHubEnabled(t *testing.T) {
	for _, tc := range []struct {
		name, url, key string
		want           bool
	}{
		{"url and real key", "https://cliffhub.example.com", strings.Repeat("k", 32), true},
		{"no url", "", strings.Repeat("k", 40), false},
		{"placeholder key", "https://cliffhub.example.com", "bar", false},
		{"key one short", "https://cliffhub.example.com", strings.Repeat("k", 31), false},
		{"no key", "https://cliffhub.example.com", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Config{CliffHubURL: tc.url, CliffHubAPIKey: tc.key}
			if got := c.CliffHubEnabled(); got != tc.want {
				t.Errorf("CliffHubEnabled = %v, want %v", got, tc.want)
			}
		})
	}
}
