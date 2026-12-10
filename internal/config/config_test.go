package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

// clearEnv unsets all config-relevant env vars and restores them after the test.
func clearEnv(t *testing.T) {
	t.Helper()

	envVars := []string{
		"PORT", "ENV", "AWS_REGION", "DYNAMODB_TABLE", "DYNAMODB_ENDPOINT",
		"REDIS_URL", "OIDC_ISSUER", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET",
		"JWT_SECRET", "JWT_ACCESS_TTL", "JWT_REFRESH_TTL",
		"SMTP_HOST", "SMTP_PORT", "SMTP_USER", "SMTP_PASS", "SMTP_FROM", "SMTP_TLS_POLICY",
		"BASE_URL", "ONESIGNAL_APP_ID", "ONESIGNAL_REST_API_KEY",
		"SENTRY_FRONTEND_DSN", "SENTRY_FRONTEND_TRACES_SAMPLE_RATE",
		"SENTRY_FRONTEND_REPLAY_SESSION_SAMPLE_RATE", "SENTRY_FRONTEND_REPLAY_ERROR_SAMPLE_RATE",
		"ACCESS_LOG_ENABLED", "GUEST_PASSWORD_EXPIRY",
		"MS_TENANT_ID", "MS_CLIENT_ID", "MS_CLIENT_SECRET", "MS_PROFILE_SYNC_INTERVAL", "MS_STATUS_SYNC_INTERVAL",
		"USERGROUP_ENTRA_PARENT_GROUP", "USERGROUP_SYNC_INTERVAL",
		"MS_TOKEN_KEY", "MS_SHAREPOINT_HOSTS",
		"EMAIL_PROVIDER", "EMAIL_FROM", "SES_CONFIGURATION_SET",
		"CONNECTOR_PRIVATE_DOMAINS",
	}

	saved := make(map[string]string)
	for _, k := range envVars {
		if v, ok := os.LookupEnv(k); ok {
			saved[k] = v
		}
		_ = os.Unsetenv(k)
	}

	t.Cleanup(func() {
		for _, k := range envVars {
			if v, ok := saved[k]; ok {
				_ = os.Setenv(k, v)
			} else {
				_ = os.Unsetenv(k)
			}
		}
	})
}

func TestLoadFailsClosedWithoutEnv(t *testing.T) {
	clearEnv(t)
	// Fail-closed: with ENV unset, Env defaults to production, so an unset
	// JWT_SECRET must abort startup rather than silently use the dev secret.
	if _, err := Load(); err == nil {
		t.Fatal("Load() with no ENV and no JWT_SECRET should fail closed, got nil error")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)
	t.Setenv("ENV", "development") // dev defaults are opt-in now (fail-closed)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Port != "8080" {
		t.Errorf("Port = %q, want %q", cfg.Port, "8080")
	}
	if cfg.Env != "development" {
		t.Errorf("Env = %q, want %q", cfg.Env, "development")
	}
	if cfg.AWSRegion != "us-east-1" {
		t.Errorf("AWSRegion = %q, want %q", cfg.AWSRegion, "us-east-1")
	}
	if cfg.DynamoDBTable != "ex" {
		t.Errorf("DynamoDBTable = %q, want %q", cfg.DynamoDBTable, "ex")
	}
	if cfg.RedisURL != "redis://localhost:6379" {
		t.Errorf("RedisURL = %q, want %q", cfg.RedisURL, "redis://localhost:6379")
	}
	if cfg.JWTAccessTTL != 15*time.Minute {
		t.Errorf("JWTAccessTTL = %v, want %v", cfg.JWTAccessTTL, 15*time.Minute)
	}
	if cfg.JWTRefreshTTL != 720*time.Hour {
		t.Errorf("JWTRefreshTTL = %v, want %v", cfg.JWTRefreshTTL, 720*time.Hour)
	}
	// In development mode without JWT_SECRET, it gets the dev default.
	if cfg.JWTSecret != "dev-secret-change-me" {
		t.Errorf("JWTSecret = %q, want %q", cfg.JWTSecret, "dev-secret-change-me")
	}
	if cfg.SMTPFrom != "noreply@example.com" {
		t.Errorf("SMTPFrom = %q, want %q", cfg.SMTPFrom, "noreply@example.com")
	}
	if cfg.BaseURL != "http://localhost:8080" {
		t.Errorf("BaseURL = %q, want %q", cfg.BaseURL, "http://localhost:8080")
	}
	if cfg.OneSignalAppID != "" {
		t.Errorf("OneSignalAppID = %q, want empty", cfg.OneSignalAppID)
	}
	if cfg.OneSignalRESTAPIKey != "" {
		t.Errorf("OneSignalRESTAPIKey = %q, want empty", cfg.OneSignalRESTAPIKey)
	}
	if cfg.TrustedProxyCount != 1 {
		t.Errorf("TrustedProxyCount = %d, want default 1", cfg.TrustedProxyCount)
	}
}

func TestLoadSentryFrontendDSN(t *testing.T) {
	clearEnv(t)
	t.Setenv("ENV", "development")
	t.Setenv("SENTRY_FRONTEND_DSN", "https://key@o0.ingest.sentry.io/42")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SentryFrontendDSN != "https://key@o0.ingest.sentry.io/42" {
		t.Errorf("SentryFrontendDSN = %q", cfg.SentryFrontendDSN)
	}
}

func TestLoadSentrySampleRates(t *testing.T) {
	t.Run("valid rates parse", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("SENTRY_FRONTEND_TRACES_SAMPLE_RATE", "0.2")
		t.Setenv("SENTRY_FRONTEND_REPLAY_SESSION_SAMPLE_RATE", "0.1")
		t.Setenv("SENTRY_FRONTEND_REPLAY_ERROR_SAMPLE_RATE", "1")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.SentryFrontendTracesSampleRate != 0.2 ||
			cfg.SentryFrontendReplaySessionSampleRate != 0.1 ||
			cfg.SentryFrontendReplayErrorSampleRate != 1 {
			t.Errorf("rates = %v/%v/%v", cfg.SentryFrontendTracesSampleRate, cfg.SentryFrontendReplaySessionSampleRate, cfg.SentryFrontendReplayErrorSampleRate)
		}
	})

	t.Run("unset means off", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.SentryFrontendTracesSampleRate != 0 {
			t.Errorf("TracesSampleRate = %v, want 0", cfg.SentryFrontendTracesSampleRate)
		}
	})

	// A typo must fail Load rather than silently disable (or full-throttle)
	// telemetry.
	for _, bad := range []string{"abc", "-0.1", "1.5"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("ENV", "development")
			t.Setenv("SENTRY_FRONTEND_TRACES_SAMPLE_RATE", bad)
			if _, err := Load(); err == nil {
				t.Fatalf("Load with rate %q should fail", bad)
			}
		})
	}

	// Each of the three rate vars has its own error arm in Load — exercise the
	// replay-session and replay-error arms too, not just traces.
	for _, envVar := range []string{
		"SENTRY_FRONTEND_REPLAY_SESSION_SAMPLE_RATE",
		"SENTRY_FRONTEND_REPLAY_ERROR_SAMPLE_RATE",
	} {
		for _, bad := range []string{"abc", "2.5"} {
			t.Run("rejects "+envVar+"="+bad, func(t *testing.T) {
				clearEnv(t)
				t.Setenv("ENV", "development")
				t.Setenv(envVar, bad)
				if _, err := Load(); err == nil {
					t.Fatalf("Load with %s=%q should fail", envVar, bad)
				}
			})
		}
	}
}

func TestLoadTrustedProxyCount(t *testing.T) {
	t.Run("custom value", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("TRUSTED_PROXY_COUNT", "2")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.TrustedProxyCount != 2 {
			t.Errorf("TrustedProxyCount = %d, want 2", cfg.TrustedProxyCount)
		}
	})

	for _, bad := range []string{"abc", "-1"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("ENV", "development")
			t.Setenv("TRUSTED_PROXY_COUNT", bad)
			if _, err := Load(); err == nil {
				t.Fatalf("Load with TRUSTED_PROXY_COUNT=%q should fail", bad)
			}
		})
	}
}

// CONNECTOR_PRIVATE_DOMAINS is plain text: whatever it holds, the server
// starts (unusable entries are dropped and logged at boot, in agents).
func TestLoadConnectorPrivateDomainsNeverFailsBoot(t *testing.T) {
	for _, v := range []string{"digitaltolk.net, digitaltolk.com", "digitaltolk.net,", "not a domain!", "10.0.0.0/8", " "} {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("CONNECTOR_PRIVATE_DOMAINS", v)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load with CONNECTOR_PRIVATE_DOMAINS=%q failed: %v", v, err)
		}
		if cfg.ConnectorPrivateDomains != v {
			t.Errorf("ConnectorPrivateDomains = %q, want %q", cfg.ConnectorPrivateDomains, v)
		}
	}
}

func TestLoadCustomEnv(t *testing.T) {
	clearEnv(t)

	t.Setenv("PORT", "3000")
	t.Setenv("ENV", "production")
	t.Setenv("JWT_SECRET", "my-prod-secret-with-at-least-32-chars")
	t.Setenv("JWT_ACCESS_TTL", "30m")
	t.Setenv("JWT_REFRESH_TTL", "168h")
	t.Setenv("BASE_URL", "https://example.com")
	t.Setenv("AWS_REGION", "eu-west-1")
	t.Setenv("ONESIGNAL_APP_ID", "onesignal-app")
	t.Setenv("ONESIGNAL_REST_API_KEY", "onesignal-secret")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Port != "3000" {
		t.Errorf("Port = %q, want %q", cfg.Port, "3000")
	}
	if cfg.Env != "production" {
		t.Errorf("Env = %q, want %q", cfg.Env, "production")
	}
	if cfg.JWTSecret != "my-prod-secret-with-at-least-32-chars" {
		t.Errorf("JWTSecret = %q, want %q", cfg.JWTSecret, "my-prod-secret-with-at-least-32-chars")
	}
	if cfg.JWTAccessTTL != 30*time.Minute {
		t.Errorf("JWTAccessTTL = %v, want %v", cfg.JWTAccessTTL, 30*time.Minute)
	}
	if cfg.JWTRefreshTTL != 168*time.Hour {
		t.Errorf("JWTRefreshTTL = %v, want %v", cfg.JWTRefreshTTL, 168*time.Hour)
	}
	if cfg.BaseURL != "https://example.com" {
		t.Errorf("BaseURL = %q, want %q", cfg.BaseURL, "https://example.com")
	}
	if cfg.AWSRegion != "eu-west-1" {
		t.Errorf("AWSRegion = %q, want %q", cfg.AWSRegion, "eu-west-1")
	}
	if cfg.OneSignalAppID != "onesignal-app" {
		t.Errorf("OneSignalAppID = %q, want onesignal-app", cfg.OneSignalAppID)
	}
	if cfg.OneSignalRESTAPIKey != "onesignal-secret" {
		t.Errorf("OneSignalRESTAPIKey = %q, want onesignal-secret", cfg.OneSignalRESTAPIKey)
	}
}

func TestLoadInvalidAccessDuration(t *testing.T) {
	clearEnv(t)
	t.Setenv("JWT_ACCESS_TTL", "invalid")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for invalid JWT_ACCESS_TTL")
	}
}

func TestLoadInvalidRefreshDuration(t *testing.T) {
	clearEnv(t)
	t.Setenv("JWT_REFRESH_TTL", "bad-duration")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for invalid JWT_REFRESH_TTL")
	}
}

func TestLoadMissingJWTSecretProduction(t *testing.T) {
	clearEnv(t)
	t.Setenv("ENV", "production")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for missing JWT_SECRET in production")
	}
}

func TestLoadWeakJWTSecretProduction(t *testing.T) {
	clearEnv(t)
	t.Setenv("ENV", "production")
	t.Setenv("JWT_SECRET", "short-secret")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for weak JWT_SECRET in production")
	}
}

func TestIsDev(t *testing.T) {
	tests := []struct {
		env  string
		want bool
	}{
		{"development", true},
		{"production", false},
		{"staging", false},
	}

	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			cfg := &Config{Env: tt.env}
			if got := cfg.IsDev(); got != tt.want {
				t.Errorf("IsDev() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestOIDCRedirectURL(t *testing.T) {
	tests := []struct {
		baseURL string
		want    string
	}{
		{"http://localhost:8080", "http://localhost:8080/auth/oidc/callback"},
		{"https://example.com", "https://example.com/auth/oidc/callback"},
	}

	for _, tt := range tests {
		t.Run(tt.baseURL, func(t *testing.T) {
			cfg := &Config{BaseURL: tt.baseURL}
			if got := cfg.OIDCRedirectURL(); got != tt.want {
				t.Errorf("OIDCRedirectURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadAccessLogEnabled(t *testing.T) {
	t.Run("defaults to enabled", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !cfg.AccessLogEnabled {
			t.Fatal("AccessLogEnabled should default to true")
		}
	})

	t.Run("disabled via env", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("ACCESS_LOG_ENABLED", "false")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.AccessLogEnabled {
			t.Fatal("ACCESS_LOG_ENABLED=false must disable the access log")
		}
	})

	t.Run("invalid value fails closed", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("ACCESS_LOG_ENABLED", "yes-please")
		if _, err := Load(); err == nil {
			t.Fatal("invalid ACCESS_LOG_ENABLED must fail Load")
		}
	})
}

func TestLoadPushWorkerConcurrency(t *testing.T) {
	t.Run("custom value", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("PUSH_WORKER_CONCURRENCY", "16")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.PushWorkerConcurrency != 16 {
			t.Errorf("PushWorkerConcurrency = %d, want 16", cfg.PushWorkerConcurrency)
		}
	})

	for _, bad := range []string{"abc", "-1"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("ENV", "development")
			t.Setenv("PUSH_WORKER_CONCURRENCY", bad)
			if _, err := Load(); err == nil {
				t.Fatalf("Load with PUSH_WORKER_CONCURRENCY=%q should fail", bad)
			}
		})
	}
}

func TestLoadMSGraph(t *testing.T) {
	t.Run("disabled by default", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.MSGraphEnabled() {
			t.Error("MSGraphEnabled() = true without MS_TENANT_ID")
		}
	})

	t.Run("credentials default to the OIDC app registration", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("MS_TENANT_ID", "tenant-1")
		t.Setenv("OIDC_CLIENT_ID", "oidc-client")
		t.Setenv("OIDC_CLIENT_SECRET", "oidc-secret")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !cfg.MSGraphEnabled() {
			t.Error("MSGraphEnabled() = false with MS_TENANT_ID set")
		}
		if cfg.MSClientID != "oidc-client" || cfg.MSClientSecret != "oidc-secret" {
			t.Errorf("MS credentials = %q/%q, want OIDC fallback", cfg.MSClientID, cfg.MSClientSecret)
		}
	})

	t.Run("explicit credentials override OIDC", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("MS_TENANT_ID", "tenant-1")
		t.Setenv("OIDC_CLIENT_ID", "oidc-client")
		t.Setenv("OIDC_CLIENT_SECRET", "oidc-secret")
		t.Setenv("MS_CLIENT_ID", "ms-client")
		t.Setenv("MS_CLIENT_SECRET", "ms-secret")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.MSClientID != "ms-client" || cfg.MSClientSecret != "ms-secret" {
			t.Errorf("MS credentials = %q/%q, want explicit overrides", cfg.MSClientID, cfg.MSClientSecret)
		}
	})

	t.Run("fails closed on tenant without credentials", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("MS_TENANT_ID", "tenant-1")
		if _, err := Load(); err == nil {
			t.Fatal("Load with MS_TENANT_ID but no credentials should fail")
		}
	})
}

func TestLoadMSProfileSyncInterval(t *testing.T) {
	t.Run("default 12h", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.MSProfileSyncInterval != 12*time.Hour {
			t.Errorf("MSProfileSyncInterval = %v, want 12h", cfg.MSProfileSyncInterval)
		}
	})
	t.Run("custom", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("MS_PROFILE_SYNC_INTERVAL", "30m")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.MSProfileSyncInterval != 30*time.Minute {
			t.Errorf("MSProfileSyncInterval = %v, want 30m", cfg.MSProfileSyncInterval)
		}
	})
	for _, bad := range []string{"abc", "-1h", "0"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("ENV", "development")
			t.Setenv("MS_PROFILE_SYNC_INTERVAL", bad)
			if _, err := Load(); err == nil {
				t.Fatalf("Load with MS_PROFILE_SYNC_INTERVAL=%q should fail", bad)
			}
		})
	}
}

func TestLoadMSStatusSyncInterval(t *testing.T) {
	t.Run("default 1h", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.MSStatusSyncInterval != time.Hour {
			t.Errorf("MSStatusSyncInterval = %v, want 1h", cfg.MSStatusSyncInterval)
		}
	})
	t.Run("custom", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("MS_STATUS_SYNC_INTERVAL", "30s")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.MSStatusSyncInterval != 30*time.Second {
			t.Errorf("MSStatusSyncInterval = %v, want 30s", cfg.MSStatusSyncInterval)
		}
	})
	for _, bad := range []string{"abc", "-1m", "0"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("ENV", "development")
			t.Setenv("MS_STATUS_SYNC_INTERVAL", bad)
			if _, err := Load(); err == nil {
				t.Fatalf("Load with MS_STATUS_SYNC_INTERVAL=%q should fail", bad)
			}
		})
	}
}

func TestLoadUserGroupSync(t *testing.T) {
	t.Run("off by default, every 30m", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.UserGroupEntraParentGroup != "" || cfg.UserGroupSyncInterval != 30*time.Minute {
			t.Errorf("parent = %q, interval = %v; want none, 30m", cfg.UserGroupEntraParentGroup, cfg.UserGroupSyncInterval)
		}
	})
	t.Run("configured", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("MS_TENANT_ID", "tenant-1")
		t.Setenv("MS_CLIENT_ID", "client-1")
		t.Setenv("MS_CLIENT_SECRET", "secret-1")
		t.Setenv("USERGROUP_ENTRA_PARENT_GROUP", "parent-1")
		t.Setenv("USERGROUP_SYNC_INTERVAL", "10m")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.UserGroupEntraParentGroup != "parent-1" || cfg.UserGroupSyncInterval != 10*time.Minute {
			t.Errorf("parent = %q, interval = %v", cfg.UserGroupEntraParentGroup, cfg.UserGroupSyncInterval)
		}
	})
	t.Run("a parent without Microsoft 365 is refused", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("USERGROUP_ENTRA_PARENT_GROUP", "parent-1")
		if _, err := Load(); err == nil {
			t.Fatal("Load without MS_TENANT_ID should fail")
		}
	})
	for _, bad := range []string{"abc", "-1m", "0"} {
		t.Run("rejects interval "+bad, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("ENV", "development")
			t.Setenv("USERGROUP_SYNC_INTERVAL", bad)
			if _, err := Load(); err == nil {
				t.Fatalf("Load with USERGROUP_SYNC_INTERVAL=%q should fail", bad)
			}
		})
	}
}

// A typo'd transport must abort the boot: silently sending no mail would look
// like "email is just broken" in production.
func TestLoadInvalidEmailProvider(t *testing.T) {
	clearEnv(t)
	t.Setenv("ENV", "development")
	t.Setenv("EMAIL_PROVIDER", "sendgrid")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for an unknown EMAIL_PROVIDER")
	}
}

// SMTP STARTTLS is MANDATORY unless the deployment says otherwise: only
// development (Mailpit, a local relay) defaults to opportunistic, and an
// explicit SMTP_TLS_POLICY always wins.
func TestLoadSMTPTLSPolicy(t *testing.T) {
	cases := []struct {
		name, env, policy, want string
	}{
		{"production defaults to mandatory", "production", "", "mandatory"},
		{"unset ENV (fail-closed production) defaults to mandatory", "", "", "mandatory"},
		{"development defaults to opportunistic", "development", "", "opportunistic"},
		{"explicit opportunistic in production", "production", "opportunistic", "opportunistic"},
		{"explicit none", "production", "none", "none"},
		{"explicit mandatory in development", "development", "mandatory", "mandatory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			if tc.env != "" {
				t.Setenv("ENV", tc.env)
			}
			t.Setenv("JWT_SECRET", "my-prod-secret-with-at-least-32-chars")
			if tc.policy != "" {
				t.Setenv("SMTP_TLS_POLICY", tc.policy)
			}
			c, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if c.SMTPTLSPolicy != tc.want {
				t.Errorf("SMTPTLSPolicy = %q, want %q", c.SMTPTLSPolicy, tc.want)
			}
		})
	}
}

// A typo'd policy must abort the boot rather than quietly picking one.
func TestLoadInvalidSMTPTLSPolicy(t *testing.T) {
	clearEnv(t)
	t.Setenv("ENV", "development")
	t.Setenv("SMTP_TLS_POLICY", "sometimes")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for an unknown SMTP_TLS_POLICY")
	}
}

func TestLoadEmailProviderAndFrom(t *testing.T) {
	t.Run("defaults to smtp and inherits SMTP_FROM", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("SMTP_FROM", "Ex <noreply@example.com>")

		c, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if c.EmailProvider != "smtp" {
			t.Errorf("EmailProvider = %q, want smtp", c.EmailProvider)
		}
		// An SMTP-era config must keep working without EMAIL_FROM.
		if c.EmailFrom != "Ex <noreply@example.com>" {
			t.Errorf("EmailFrom = %q, want the SMTP_FROM fallback", c.EmailFrom)
		}
	})

	t.Run("ses with an explicit sender and configuration set", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("EMAIL_PROVIDER", "ses")
		t.Setenv("EMAIL_FROM", "noreply@ses.example.com")
		t.Setenv("SES_CONFIGURATION_SET", "ex-transactional")

		c, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if c.EmailProvider != "ses" {
			t.Errorf("EmailProvider = %q, want ses", c.EmailProvider)
		}
		if c.EmailFrom != "noreply@ses.example.com" {
			t.Errorf("EmailFrom = %q, want the explicit EMAIL_FROM", c.EmailFrom)
		}
		if c.SESConfigurationSet != "ex-transactional" {
			t.Errorf("SESConfigurationSet = %q", c.SESConfigurationSet)
		}
	})
}

func TestLoadBedrockInferenceProfiles(t *testing.T) {
	const arn = "arn:aws:bedrock:eu-north-1:111122223333:application-inference-profile/abc123"

	t.Run("unset leaves model ids going to Bedrock as given", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(cfg.BedrockInferenceProfiles) != 0 {
			t.Fatalf("BedrockInferenceProfiles = %v, want none", cfg.BedrockInferenceProfiles)
		}
	})

	t.Run("a JSON object maps model ids to profile ARNs", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		// Model ids and ARNs both carry colons, which is why this is JSON and
		// not a key:value list.
		t.Setenv("BEDROCK_INFERENCE_PROFILES", `{"eu.example.model-v1:0":"`+arn+`"}`)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got := cfg.BedrockInferenceProfiles["eu.example.model-v1:0"]; got != arn {
			t.Fatalf("profile for the model = %q, want %q", got, arn)
		}
	})

	for name, value := range map[string]string{
		"not JSON":       "eu.example.model=" + arn,
		"not an object":  `["` + arn + `"]`,
		"empty model id": `{"":"` + arn + `"}`,
		"empty ARN":      `{"eu.example.model":""}`,
	} {
		t.Run("rejects "+name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("ENV", "development")
			t.Setenv("BEDROCK_INFERENCE_PROFILES", value)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), "invalid BEDROCK_INFERENCE_PROFILES") {
				t.Fatalf("Load() error = %v, want it to name BEDROCK_INFERENCE_PROFILES", err)
			}
		})
	}
}

func TestLoadGuestPasswordExpiry(t *testing.T) {
	t.Run("default 30 days", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.GuestPasswordExpiry != 720*time.Hour {
			t.Errorf("GuestPasswordExpiry = %v, want 720h", cfg.GuestPasswordExpiry)
		}
	})
	t.Run("custom", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("ENV", "development")
		t.Setenv("GUEST_PASSWORD_EXPIRY", "2160h")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.GuestPasswordExpiry != 2160*time.Hour {
			t.Errorf("GuestPasswordExpiry = %v, want 2160h", cfg.GuestPasswordExpiry)
		}
	})
	for _, bad := range []string{"abc", "-1h", "0"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("ENV", "development")
			t.Setenv("GUEST_PASSWORD_EXPIRY", bad)
			if _, err := Load(); err == nil {
				t.Fatalf("Load with GUEST_PASSWORD_EXPIRY=%q should fail", bad)
			}
		})
	}
}
