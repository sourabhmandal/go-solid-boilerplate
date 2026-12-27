package keycloak

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-backend-template/internal/config"
	"go-backend-template/internal/security"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
)

func setupTestAuthComponents(t *testing.T, baseURL string) (*config.Config, *Provider, Handler, *rsa.PrivateKey) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate RSA key: %v", err)
	}
	if baseURL == "" {
		baseURL = "https://auth.example.com"
	}

	cfg := &config.Config{
		KeycloakBaseURL:       baseURL,
		KeycloakAuthzClientID: "authz",
		ServiceAccounts: map[string]config.ServiceAccountCredential{
			"tenant-a": {
				ClientID:     "app-authn",
				ClientSecret: "test-client-secret",
			},
		},
		SessionSecretKey: "0123456789abcdef0123456789abcdef",
		FrontendBaseURL:  "http://localhost:3000",
		BackendBaseURL:   "http://localhost:8000",
		CookieSecure:     false,
	}

	keySet := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{privKey.Public()}}
	provider := NewProvider(cfg, WithKeySet(keySet))
	h := NewHandler(cfg, provider)
	return cfg, provider, h, privKey
}

func TestLoginRedirectAndPKCE(t *testing.T) {
	_, _, h, _ := setupTestAuthComponents(t, "")
	r := gin.New()
	r.GET("/api/auth/login", h.Login)

	// Missing realm returns 400
	wMissing := httptest.NewRecorder()
	r.ServeHTTP(wMissing, httptest.NewRequest(http.MethodGet, "/api/auth/login", nil))
	if wMissing.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when realm missing, got %d", wMissing.Code)
	}

	// Valid realm redirects with PKCE S256
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/auth/login?realm=tenant-a&kc_idp_hint=google&redirect_uri=http://localhost:3000/home", nil))
	if w.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d", w.Code)
	}

	parsed, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatalf("invalid redirect URL: %v", err)
	}
	if parsed.Query().Get("code_challenge_method") != "S256" || parsed.Query().Get("code_challenge") == "" {
		t.Errorf("expected PKCE S256 challenge in redirect URL: %s", parsed.String())
	}
	if parsed.Query().Get("kc_idp_hint") != "google" {
		t.Errorf("expected kc_idp_hint=google")
	}
}

func TestSanitizeReturnToBlocksOpenRedirect(t *testing.T) {
	base := "http://localhost:3000"
	wantFallback := "http://localhost:3000/home"
	if got := sanitizeReturnTo("", base); got != wantFallback {
		t.Errorf("expected empty returnTo to fall back to %s, got %s", wantFallback, got)
	}
	if got := sanitizeReturnTo("https://evil.example.com/phish", base); got != wantFallback {
		t.Errorf("expected external URL blocked, got %s", got)
	}
	if got := sanitizeReturnTo("//evil.example.com", base); got != wantFallback {
		t.Errorf("expected protocol-relative URL blocked, got %s", got)
	}
	if got := sanitizeReturnTo("/home", base); got != "http://localhost:3000/home" {
		t.Errorf("expected relative path resolved, got %s", got)
	}
	if got := sanitizeReturnTo("/users", base); got != "http://localhost:3000/users" {
		t.Errorf("expected relative path /users resolved, got %s", got)
	}
}

func TestCallbackSetsStatelessAuthCookies(t *testing.T) {
	var privKey *rsa.PrivateKey
	var serverURL string

	mockKC := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token") {
			_ = r.ParseForm()
			if r.FormValue("code_verifier") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			issuer := serverURL + "/realms/tenant-a"
			now := time.Now()
			accessToken := signTestRS256JWT(t, privKey, map[string]interface{}{
				"iss":   issuer,
				"sub":   "user-99",
				"typ":   "Bearer",
				"exp":   now.Add(time.Hour).Unix(),
				"iat":   now.Unix(),
				"email": "admin@example.com",
				"name":  "Admin User",
				"realm_access": map[string]interface{}{
					"roles": []string{"ADMIN"},
				},
			})
			idToken := signTestRS256JWT(t, privKey, map[string]interface{}{
				"iss":   issuer,
				"sub":   "user-99",
				"typ":   "ID",
				"exp":   now.Add(time.Hour).Unix(),
				"iat":   now.Unix(),
				"email": "admin@example.com",
			})
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token":       accessToken,
				"refresh_token":      "kc-refresh-123",
				"id_token":           idToken,
				"token_type":         "Bearer",
				"expires_in":         300,
				"refresh_expires_in": 1800,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockKC.Close()
	serverURL = mockKC.URL

	_, _, h, pk := setupTestAuthComponents(t, mockKC.URL)
	privKey = pk

	r := gin.New()
	r.GET("/api/auth/login", h.Login)
	r.GET("/api/auth/callback", h.Callback)

	loginW := httptest.NewRecorder()
	r.ServeHTTP(loginW, httptest.NewRequest(http.MethodGet, "/api/auth/login?realm=tenant-a&redirect_uri=http://localhost:3000/home", nil))
	loc, _ := url.Parse(loginW.Header().Get("Location"))
	stateParam := loc.Query().Get("state")

	var stateCookie *http.Cookie
	for _, ck := range loginW.Result().Cookies() {
		if ck.Name == config.CookieAuthState {
			stateCookie = ck
		}
	}
	if stateCookie == nil {
		t.Fatal("expected kc_auth_state cookie")
	}

	// Callback without state cookie must fail (CSRF protection)
	csrfW := httptest.NewRecorder()
	r.ServeHTTP(csrfW, httptest.NewRequest(http.MethodGet, "/api/auth/callback?code=code1&state="+url.QueryEscape(stateParam), nil))
	if csrfW.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without state cookie, got %d", csrfW.Code)
	}

	// Callback with state cookie succeeds and sets 3 HttpOnly cookies
	cbReq := httptest.NewRequest(http.MethodGet, "/api/auth/callback?code=code1&state="+url.QueryEscape(stateParam), nil)
	cbReq.AddCookie(stateCookie)
	cbW := httptest.NewRecorder()
	r.ServeHTTP(cbW, cbReq)

	if cbW.Code != http.StatusFound || cbW.Header().Get("Location") != "http://localhost:3000/home" {
		t.Fatalf("expected 302 to home, got %d loc=%q", cbW.Code, cbW.Header().Get("Location"))
	}

	gotCookies := make(map[string]string)
	for _, ck := range cbW.Result().Cookies() {
		gotCookies[ck.Name] = ck.Value
	}
	for _, name := range []string{config.CookieAccessToken, config.CookieRefreshToken, config.CookieIDToken} {
		if gotCookies[name] == "" {
			t.Errorf("expected cookie %q to be set", name)
		}
	}
}

func TestConcurrentRefreshFromCookieDeduplicatesSingleUseRefreshToken(t *testing.T) {
	var privKey *rsa.PrivateKey
	var serverURL string
	var tokenCalls atomic.Int32

	mockKC := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token") {
			callNum := tokenCalls.Add(1)
			time.Sleep(30 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			if callNum > 1 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
				return
			}
			newAccess := signTestRS256JWT(t, privKey, map[string]interface{}{
				"iss": serverURL + "/realms/tenant-a",
				"sub": "u-concurrent",
				"typ": "Bearer",
				"exp": time.Now().Add(time.Hour).Unix(),
				"iat": time.Now().Unix(),
			})
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token":       newAccess,
				"refresh_token":      "rotated-refresh-2",
				"token_type":         "Bearer",
				"expires_in":         300,
				"refresh_expires_in": 1800,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockKC.Close()
	serverURL = mockKC.URL

	cfg, provider, _, pk := setupTestAuthComponents(t, mockKC.URL)
	privKey = pk
	mw := security.NewMiddleware(provider, nil)

	r := gin.New()
	r.GET("/api/ping", mw.RequireAuth(), func(c *gin.Context) { c.Status(http.StatusOK) })

	expiredAccess := signTestRS256JWT(t, privKey, map[string]interface{}{
		"iss": cfg.KeycloakIssuerURL("tenant-a"),
		"sub": "u-concurrent",
		"typ": "Bearer",
		"exp": time.Now().Add(-time.Minute).Unix(),
		"iat": time.Now().Add(-10 * time.Minute).Unix(),
	})
	rotatingRefresh := signTestRS256JWT(t, privKey, map[string]interface{}{
		"iss": cfg.KeycloakIssuerURL("tenant-a"),
		"sub": "u-concurrent",
		"typ": "Refresh",
		"exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Unix(),
	})

	const parallel = 5
	var wg sync.WaitGroup
	codes := make([]int, parallel)
	for i := 0; i < parallel; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
			req.AddCookie(&http.Cookie{Name: config.CookieAccessToken, Value: expiredAccess})
			req.AddCookie(&http.Cookie{Name: config.CookieRefreshToken, Value: rotatingRefresh})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			codes[idx] = w.Code
		}(i)
	}
	wg.Wait()

	for i, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i, code)
		}
	}
	if got := tokenCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 Keycloak refresh call, got %d", got)
	}
}
