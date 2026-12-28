package config

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/joho/godotenv"
)

func isolateTestEnv(t *testing.T) {
	t.Helper()
	tmpDir := t.TempDir()
	origDir, err := os.Getwd()
	if err == nil {
		if chErr := os.Chdir(tmpDir); chErr == nil {
			t.Cleanup(func() {
				_ = os.Chdir(origDir)
			})
		}
	}
	t.Setenv("AWS_SECRET_NAME", "")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DB_SSLMODE", "")
	t.Setenv("KEYCLOAK_SERVICE_ACCOUNTS", "")
	t.Setenv("SERVICE_ACCOUNTS_FILE", filepath.Join(tmpDir, "missing-service-accounts.json"))
}

func TestLoadConfigEnvironments(t *testing.T) {
	t.Run("defaults to prod", func(t *testing.T) {
		isolateTestEnv(t)
		t.Setenv("ENVIRONMENT", "")
		cfg := LoadConfig()
		if cfg.Environment != "prod" {
			t.Errorf("expected prod, got %s", cfg.Environment)
		}
		if !cfg.CookieSecure {
			t.Errorf("expected CookieSecure=true in prod")
		}
	})

	t.Run("normalizes aliases", func(t *testing.T) {
		isolateTestEnv(t)
		if got := LoadConfig("development").Environment; got != "dev" {
			t.Errorf("expected dev, got %s", got)
		}
		if got := LoadConfig("production").Environment; got != "prod" {
			t.Errorf("expected prod, got %s", got)
		}
		if got := LoadConfig("local").Environment; got != "local" {
			t.Errorf("expected local, got %s", got)
		}
	})
}

func TestLoadConfigKeycloakAndDatabaseURL(t *testing.T) {
	isolateTestEnv(t)
	t.Setenv("DB_USER", "app_user")
	t.Setenv("DB_PASSWORD", "p@ss#word/1?2%")
	t.Setenv("DB_HOST", "db.local")
	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_DATABASE", "appdb")
	t.Setenv("DB_SCHEMA", "app")
	t.Setenv("DB_SSLMODE", "require")
	t.Setenv("KEYCLOAK_BASE_URL", "auth.example.com/")
	t.Setenv("KEYCLOAK_AUTHN_CLIENT_ID", "app-authn")
	t.Setenv("KEYCLOAK_AUTHZ_CLIENT_ID", "authz")
	t.Setenv("BACKEND_BASE_URL", "http://localhost:8000")
	t.Setenv("KEYCLOAK_SERVICE_ACCOUNTS", `{"myrealm":{"clientID":"app-authn","clientSecret":"env-secret"}}`)

	cfg := LoadConfig("local")

	wantURL := "postgres://app_user:p%40ss%23word%2F1%3F2%25@db.local:5432/appdb?search_path=app&sslmode=require"
	if cfg.DatabaseURL != wantURL {
		t.Errorf("unexpected DatabaseURL:\ngot:  %s\nwant: %s", cfg.DatabaseURL, wantURL)
	}
	if cfg.KeycloakBaseURL != "https://auth.example.com" {
		t.Errorf("unexpected KeycloakBaseURL: %s", cfg.KeycloakBaseURL)
	}
	if cfg.KeycloakRedirectURI() != "http://localhost:8000/api/auth/callback" {
		t.Errorf("unexpected redirect URI: %s", cfg.KeycloakRedirectURI())
	}
	if cfg.KeycloakIssuerURL("myrealm") != "https://auth.example.com/realms/myrealm" {
		t.Errorf("unexpected issuer URL: %s", cfg.KeycloakIssuerURL("myrealm"))
	}
	cred, ok := cfg.GetServiceAccount("myrealm")
	if !ok || cred.ClientID != "app-authn" || cred.ClientSecret != "env-secret" {
		t.Fatalf("unexpected service account: %+v ok=%v", cred, ok)
	}
	if _, ok := cfg.GetServiceAccount(""); ok {
		t.Errorf("expected empty realm lookup to return false")
	}
	if got := ExtractRealmFromIssuer("https://auth.example.com/realms/myrealm/protocol/openid-connect"); got != "myrealm" {
		t.Errorf("expected realm myrealm, got %s", got)
	}
}

func TestFetchAndSaveServiceAccounts(t *testing.T) {
	isolateTestEnv(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/realms/master/protocol/openid-connect/token":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token": "master-admin-token",
				"token_type":   "Bearer",
				"expires_in":   300,
			})
		case r.Method == http.MethodGet && (r.URL.Path == "/admin/realms" || r.URL.Path == "/admin/realms/"):
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{
				{"realm": "master"},
				{"realm": "tenant-a"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/tenant-a/clients":
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{
				{"id": "uuid-a", "clientId": "app-authn"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/tenant-a/clients/uuid-a/client-secret":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"type":  "secret",
				"value": "secret-tenant-a",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	svcFile := filepath.Join(t.TempDir(), "nested", "service-accounts.json")
	t.Setenv("SERVICE_ACCOUNTS_FILE", svcFile)

	cfg := &Config{
		KeycloakBaseURL:       server.URL,
		KeycloakAuthnClientID: "app-authn",
		KeycloakAdminUsername: "admin",
		KeycloakAdminPassword: "admin-password",
	}

	if err := FetchAndSaveServiceAccounts(context.Background(), cfg); err != nil {
		t.Fatalf("FetchAndSaveServiceAccounts failed: %v", err)
	}

	loaded, err := LoadServiceAccounts()
	if err != nil {
		t.Fatalf("LoadServiceAccounts failed: %v", err)
	}
	if _, exists := loaded["master"]; exists {
		t.Errorf("expected master realm to be excluded")
	}
	if loaded["tenant-a"].ClientSecret != "secret-tenant-a" {
		t.Errorf("unexpected credentials: %+v", loaded["tenant-a"])
	}
}

func TestFormatSecretAsEnvPreservesSpecialCharacters(t *testing.T) {
	rawJSON := `{"DB_PASSWORD":"p@ss $VAR #not-comment","PORT":5432,"ENABLED":true}`
	formatted := formatSecretAsEnv(rawJSON)

	parsed, err := godotenv.Unmarshal(formatted)
	if err != nil {
		t.Fatalf("godotenv.Unmarshal failed: %v", err)
	}
	if parsed["DB_PASSWORD"] != "p@ss $VAR #not-comment" {
		t.Errorf("expected DB_PASSWORD preserved verbatim, got %q", parsed["DB_PASSWORD"])
	}
	if parsed["PORT"] != "5432" || parsed["ENABLED"] != "true" {
		t.Errorf("unexpected scalar values: PORT=%q ENABLED=%q", parsed["PORT"], parsed["ENABLED"])
	}
}

func TestParseDBPoolConfig(t *testing.T) {
	isolateTestEnv(t)
	t.Setenv("DB_POOL_MAX_CONNS", "10")
	t.Setenv("DB_POOL_MIN_CONNS", "1")
	t.Setenv("DB_POOL_MAX_CONN_IDLE_TIME", "5m")
	t.Setenv("DB_POOL_MAX_CONN_LIFETIME", "30m")

	cfg := LoadConfig("local")
	poolCfg, err := cfg.ParseDBPoolConfig()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if poolCfg.MaxConns != 10 || poolCfg.MinConns != 1 || poolCfg.MaxConnIdleTime != 5*time.Minute || poolCfg.MaxConnLifetime != 30*time.Minute {
		t.Fatalf("unexpected pool config: %+v", poolCfg)
	}

	invalid := Config{DBPoolMaxConns: "5", DBPoolMinConns: "6", DBPoolMaxConnIdleTime: "5m", DBPoolMaxConnLifetime: "30m"}
	if _, err := invalid.ParseDBPoolConfig(); err == nil {
		t.Fatalf("expected error when min > max")
	}
}

func TestCookiePolicyForOrigin(t *testing.T) {
	cfgCrossOriginSecure := &Config{
		FrontendBaseURL: "https://portal.platform.com",
		BackendBaseURL:  "https://api.platform.com",
		CookieSecure:    true,
	}

	// Same parent domain (.platform.com) uses shared cookie domain + SameSite=Lax
	domain, sameSite := cfgCrossOriginSecure.CookiePolicyForOrigin("https://tenant1.platform.com")
	if domain != ".platform.com" || sameSite != http.SameSiteLaxMode {
		t.Errorf("expected (.platform.com, SameSiteLaxMode), got (%q, %v)", domain, sameSite)
	}

	// Separate root domain (https://app-b.org -> https://api.platform.com) uses host-only Domain="" + SameSite=None when CookieSecure=true
	domainSep, sameSiteSep := cfgCrossOriginSecure.CookiePolicyForOrigin("https://app-b.org")
	if domainSep != "" || sameSiteSep != http.SameSiteNoneMode {
		t.Errorf("expected (\"\", SameSiteNoneMode) for separate root domain, got (%q, %v)", domainSep, sameSiteSep)
	}

	// Localhost over HTTP (CookieSecure=false) keeps SameSite=Lax so browsers don't reject SameSite=None without Secure
	cfgLocal := &Config{
		FrontendBaseURL: "http://localhost:3000",
		BackendBaseURL:  "http://127.0.0.1:8000",
		CookieSecure:    false,
	}
	domainLocal, sameSiteLocal := cfgLocal.CookiePolicyForOrigin("http://localhost:3001")
	if domainLocal != "" || sameSiteLocal != http.SameSiteLaxMode {
		t.Errorf("expected (\"\", SameSiteLaxMode) for insecure localhost, got (%q, %v)", domainLocal, sameSiteLocal)
	}

	// Multi-label public suffix (.co.uk, .vercel.app) must NOT return ".co.uk" or ".vercel.app" as a shared cookie domain
	cfgPublicSuffix := &Config{
		FrontendBaseURL: "https://app1.co.uk",
		BackendBaseURL:  "https://api.co.uk",
		CookieSecure:    true,
	}
	domainUK, sameSiteUK := cfgPublicSuffix.CookiePolicyForOrigin("https://app1.co.uk")
	if domainUK != "" || sameSiteUK != http.SameSiteNoneMode {
		t.Errorf("expected (\"\", SameSiteNoneMode) for separate .co.uk eTLD+1 roots, got (%q, %v)", domainUK, sameSiteUK)
	}

	// Subdomains under the same multi-label registrable domain (.example.co.uk) share ".example.co.uk"
	cfgSharedUK := &Config{
		FrontendBaseURL: "https://app.example.co.uk",
		BackendBaseURL:  "https://api.example.co.uk",
		CookieSecure:    true,
	}
	domainSharedUK, sameSiteSharedUK := cfgSharedUK.CookiePolicyForOrigin("https://app.example.co.uk")
	if domainSharedUK != ".example.co.uk" || sameSiteSharedUK != http.SameSiteLaxMode {
		t.Errorf("expected (\".example.co.uk\", SameSiteLaxMode), got (%q, %v)", domainSharedUK, sameSiteSharedUK)
	}

	// IPv4 literals must never produce a leading-dot cookie domain
	cfgIP := &Config{
		FrontendBaseURL: "http://192.168.1.10:3000",
		BackendBaseURL:  "http://192.168.1.10:8000",
		CookieSecure:    false,
	}
	if gotDomain := cfgIP.CookieDomain(); gotDomain != "" {
		t.Errorf("expected empty CookieDomain for IPv4 literal, got %q", gotDomain)
	}
}

func TestParseAWSOnboardingConfig(t *testing.T) {
	tests := []struct {
		name        string
		arn         string
		templateURL string
		want        AWSOnboardingConfig
		wantErrPart string
	}{
		{
			name:        "valid role ARN and https URL with whitespace trimmed",
			arn:         "  arn:aws:iam::123456789012:role/kumolens-scanner  ",
			templateURL: "  https://bucket.s3.amazonaws.com/v1/kumolens-readonly-role.yaml  ",
			want: AWSOnboardingConfig{
				ScannerPrincipalARN: "arn:aws:iam::123456789012:role/kumolens-scanner",
				TemplateURL:         "https://bucket.s3.amazonaws.com/v1/kumolens-readonly-role.yaml",
			},
		},
		{
			name:        "valid user ARN",
			arn:         "arn:aws:iam::123456789012:user/scanner",
			templateURL: "https://bucket.s3.amazonaws.com/v1/kumolens-readonly-role.yaml",
			want: AWSOnboardingConfig{
				ScannerPrincipalARN: "arn:aws:iam::123456789012:user/scanner",
				TemplateURL:         "https://bucket.s3.amazonaws.com/v1/kumolens-readonly-role.yaml",
			},
		},
		{
			name:        "empty ARN",
			arn:         "   ",
			templateURL: "https://bucket.s3.amazonaws.com/v1/kumolens-readonly-role.yaml",
			wantErrPart: "AWS_SCANNER_PRINCIPAL_ARN is required",
		},
		{
			name:        "empty URL",
			arn:         "arn:aws:iam::123456789012:role/kumolens-scanner",
			templateURL: "",
			wantErrPart: "AWS_ONBOARDING_TEMPLATE_URL is required",
		},
		{
			name:        "invalid ARN account id length",
			arn:         "arn:aws:iam::12345:role/x",
			templateURL: "https://bucket.s3.amazonaws.com/v1/kumolens-readonly-role.yaml",
			wantErrPart: "AWS_SCANNER_PRINCIPAL_ARN",
		},
		{
			name:        "non-https URL",
			arn:         "arn:aws:iam::123456789012:role/kumolens-scanner",
			templateURL: "http://bucket.s3.amazonaws.com/v1/kumolens-readonly-role.yaml",
			wantErrPart: "AWS_ONBOARDING_TEMPLATE_URL",
		},
		{
			name:        "https URL without host",
			arn:         "arn:aws:iam::123456789012:role/kumolens-scanner",
			templateURL: "https:///v1/kumolens-readonly-role.yaml",
			wantErrPart: "AWS_ONBOARDING_TEMPLATE_URL",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isolateTestEnv(t)
			t.Setenv("AWS_SCANNER_PRINCIPAL_ARN", tc.arn)
			t.Setenv("AWS_ONBOARDING_TEMPLATE_URL", tc.templateURL)

			cfg := LoadConfig("local")
			got, err := cfg.ParseAWSOnboardingConfig()
			if tc.wantErrPart != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErrPart)
				}
				if !strings.Contains(err.Error(), tc.wantErrPart) {
					t.Fatalf("expected error containing %q, got %q", tc.wantErrPart, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
