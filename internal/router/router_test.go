package router

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"go-backend-template/internal/awsaccounts"
	"go-backend-template/internal/config"
	"go-backend-template/internal/core"
	"go-backend-template/internal/repository"
	"go-backend-template/internal/security"
	"go-backend-template/internal/security/keycloak"
	"go-backend-template/internal/uiconfig"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
)

type stubDB struct {
	status string
}

func (s stubDB) Health() map[string]string { return map[string]string{"status": s.status} }
func (s stubDB) Close() error              { return nil }

type stubAuth struct{}

func (stubAuth) Authenticate(_ context.Context, _ string) (security.Principal, error) {
	return security.Principal{}, security.ErrUnauthenticated
}

func TestRouterWiring_PublicAndProtectedRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{
		Environment:     "local",
		FrontendBaseURL: "http://localhost:3000",
		BackendBaseURL:  "http://localhost:8000",
		KeycloakBaseURL: "https://auth.example.com",
		OtelSDKDisabled: true,
	}

	kcProvider := keycloak.NewProvider(cfg)
	engine := New(Dependencies{
		Config:         cfg,
		AuthMiddleware: security.NewMiddleware(stubAuth{}, nil),
		AuthHandler:    keycloak.NewHandler(cfg, kcProvider),
		ConfigHandler:  uiconfig.NewHandler(uiconfig.NewRegistry()),
		HealthHandler:  core.NewHealthHandler("0.1.0", stubDB{status: "up"}),
	})

	t.Run("GET /health returns 200 ok", func(t *testing.T) {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		var resp core.HealthResponseDTO
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to decode health response: %v", err)
		}
		if resp.Status != "ok" || resp.Version != "0.1.0" {
			t.Errorf("unexpected health response: %+v", resp)
		}
	})

	t.Run("GET /api/config succeeds anonymously", func(t *testing.T) {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/config", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
	})

	t.Run("GET /api/auth/me requires authentication", func(t *testing.T) {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", w.Code)
		}
	})
}

type staticRealmOriginStore struct {
	rows []*repository.ListActiveRealmOriginsRow
}

func (s staticRealmOriginStore) ListActiveRealmOrigins(_ context.Context) ([]*repository.ListActiveRealmOriginsRow, error) {
	return s.rows, nil
}

func signRouterTestJWT(t *testing.T, priv *rsa.PrivateKey, payload map[string]interface{}) string {
	t.Helper()
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	body, _ := json.Marshal(payload)
	in := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(body)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestMultiRealmEndToEndOriginResolutionAndServiceAccounts(t *testing.T) {
	gin.SetMode(gin.TestMode)

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	keySet := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{privKey.Public()}}

	var kcURL string
	mockKC := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = r.ParseForm()
		user, pass, ok := r.BasicAuth()
		if !ok {
			user = r.FormValue("client_id")
			pass = r.FormValue("client_secret")
		}

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/realms/tenant-b/protocol/openid-connect/token":
			switch r.FormValue("grant_type") {
			case "authorization_code", "refresh_token":
				if user != "client-b" || pass != "secret-b" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				now := time.Now()
				iss := kcURL + "/realms/tenant-b"
				access := signRouterTestJWT(t, privKey, map[string]interface{}{
					"iss": iss, "sub": "user-b-1", "typ": "Bearer",
					"exp": now.Add(time.Hour).Unix(), "iat": now.Unix(),
					"email": "b@app-b.org", "realm_access": map[string]interface{}{"roles": []string{"ADMIN"}},
				})
				refresh := signRouterTestJWT(t, privKey, map[string]interface{}{
					"iss": iss, "sub": "user-b-1", "typ": "Refresh",
					"exp": now.Add(2 * time.Hour).Unix(), "iat": now.Unix(),
				})
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"access_token":       access,
					"refresh_token":      refresh,
					"token_type":         "Bearer",
					"expires_in":         300,
					"refresh_expires_in": 1800,
				})
			case "client_credentials":
				if user != "client-b" || pass != "secret-b" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"access_token": "sa-admin-token-b",
					"token_type":   "Bearer",
					"expires_in":   300,
				})
			case "urn:ietf:params:oauth:grant-type:uma-ticket":
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"result": true})
			default:
				w.WriteHeader(http.StatusBadRequest)
			}
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/tenant-b/users":
			if r.Header.Get("Authorization") != "Bearer sa-admin-token-b" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{
				{"id": "user-b-1", "username": "alice-b", "email": "b@app-b.org", "enabled": true},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/realms/tenant-b/users/count":
			if r.Header.Get("Authorization") != "Bearer sa-admin-token-b" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte("1"))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/admin/realms/tenant-b/users/user-b-1/role-mappings/realm"):
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{{"name": "ADMIN"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockKC.Close()
	kcURL = mockKC.URL

	cfg := &config.Config{
		Environment:           "prod",
		FrontendBaseURL:       "https://default.platform.com",
		BackendBaseURL:        "https://api.platform.com",
		CookieSecure:          true,
		SessionSecretKey:      "0123456789abcdef0123456789abcdef",
		KeycloakBaseURL:       kcURL,
		KeycloakAuthzClientID: "authz",
		OtelSDKDisabled:       true,
		ServiceAccounts: map[string]config.ServiceAccountCredential{
			"tenant-a": {ClientID: "client-a", ClientSecret: "secret-a"},
			"tenant-b": {ClientID: "client-b", ClientSecret: "secret-b"},
		},
	}

	resolver := security.NewRealmResolver(staticRealmOriginStore{
		rows: []*repository.ListActiveRealmOriginsRow{
			{Origin: "https://app-a.io", Realm: "tenant-a"},
			{Origin: "https://app-b.org", Realm: "tenant-b"},
		},
	}, cfg, time.Minute)

	kcProvider := keycloak.NewProvider(cfg, keycloak.WithKeySet(keySet), keycloak.WithRealmResolver(resolver))
	engine := New(Dependencies{
		Config:         cfg,
		RealmResolver:  resolver,
		AuthMiddleware: security.NewMiddleware(kcProvider, kcProvider),
		AuthHandler:    keycloak.NewHandler(cfg, kcProvider),
		ConfigHandler:  uiconfig.NewHandler(uiconfig.NewRegistry()),
		HealthHandler:  core.NewHealthHandler("1.0.0", stubDB{status: "up"}),
	})

	// 1. Dynamic CORS allows https://app-b.org without listing it in CORS_ALLOWED_ORIGINS
	corsReq := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	corsReq.Header.Set("Origin", "https://app-b.org")
	corsW := httptest.NewRecorder()
	engine.ServeHTTP(corsW, corsReq)
	if corsW.Code != http.StatusOK || corsW.Header().Get("Access-Control-Allow-Origin") != "https://app-b.org" {
		t.Fatalf("expected 200 and dynamic CORS header for app-b.org, got code=%d cors=%q", corsW.Code, corsW.Header().Get("Access-Control-Allow-Origin"))
	}

	// 2. Login without ?realm= resolves tenant-b from redirect_uri/Origin and uses client-b
	loginReq := httptest.NewRequest(http.MethodGet, "/api/auth/login?redirect_uri=https://app-b.org/home", nil)
	loginW := httptest.NewRecorder()
	engine.ServeHTTP(loginW, loginReq)
	if loginW.Code != http.StatusFound {
		t.Fatalf("expected 302 from /api/auth/login, got %d: %s", loginW.Code, loginW.Body.String())
	}
	authLoc, err := url.Parse(loginW.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse login redirect: %v", err)
	}
	if !strings.Contains(authLoc.Path, "/realms/tenant-b/protocol/openid-connect/auth") || authLoc.Query().Get("client_id") != "client-b" {
		t.Fatalf("expected redirect to tenant-b with client-b, got %s", authLoc.String())
	}

	// 3. Login with conflicting ?realm=tenant-a from Origin https://app-b.org fails with 403 REALM_MISMATCH
	conflictLoginReq := httptest.NewRequest(http.MethodGet, "/api/auth/login?realm=tenant-a&redirect_uri=https://app-b.org/home", nil)
	conflictLoginReq.Header.Set("Origin", "https://app-b.org")
	conflictLoginW := httptest.NewRecorder()
	engine.ServeHTTP(conflictLoginW, conflictLoginReq)
	if conflictLoginW.Code != http.StatusForbidden {
		t.Fatalf("expected 403 REALM_MISMATCH on conflicting login realm, got %d: %s", conflictLoginW.Code, conflictLoginW.Body.String())
	}

	// 4. Callback exchanges code with tenant-b secret, sets host-only SameSite=None; Secure cookies, and redirects to https://app-b.org/home
	var stateCookie *http.Cookie
	for _, ck := range loginW.Result().Cookies() {
		if ck.Name == config.CookieAuthState {
			stateCookie = ck
		}
	}
	if stateCookie == nil {
		t.Fatal("expected state cookie on login")
	}
	if stateCookie.Domain != "" || stateCookie.SameSite != http.SameSiteNoneMode || !stateCookie.Secure {
		t.Errorf("expected state cookie host-only SameSite=None Secure, got domain=%q sameSite=%v secure=%v", stateCookie.Domain, stateCookie.SameSite, stateCookie.Secure)
	}

	cbReq := httptest.NewRequest(http.MethodGet, "/api/auth/callback?code=test-code&state="+url.QueryEscape(authLoc.Query().Get("state")), nil)
	cbReq.Header.Set("Referer", kcURL+"/realms/tenant-b/login-actions/authenticate")
	cbReq.AddCookie(stateCookie)
	cbW := httptest.NewRecorder()
	engine.ServeHTTP(cbW, cbReq)
	if cbW.Code != http.StatusFound || cbW.Header().Get("Location") != "https://app-b.org/home" {
		t.Fatalf("expected 302 to https://app-b.org/home, got %d loc=%q body=%s", cbW.Code, cbW.Header().Get("Location"), cbW.Body.String())
	}

	cookiesByName := make(map[string]*http.Cookie)
	for _, ck := range cbW.Result().Cookies() {
		cookiesByName[ck.Name] = ck
	}
	accessCk := cookiesByName[config.CookieAccessToken]
	refreshCk := cookiesByName[config.CookieRefreshToken]
	if accessCk == nil || refreshCk == nil {
		t.Fatal("expected access_token and refresh_token cookies on callback")
	}
	if accessCk.Domain != "" || accessCk.SameSite != http.SameSiteNoneMode || !accessCk.Secure {
		t.Errorf("expected cross-origin access_token host-only SameSite=None Secure, got domain=%q sameSite=%v secure=%v", accessCk.Domain, accessCk.SameSite, accessCk.Secure)
	}

	// 5. Cross-realm refresh attempt from Origin https://app-a.io with tenant-b refresh cookie fails with 403 REALM_MISMATCH
	crossRefreshReq := httptest.NewRequest(http.MethodPost, "/api/auth/refresh", nil)
	crossRefreshReq.Header.Set("Origin", "https://app-a.io")
	crossRefreshReq.AddCookie(refreshCk)
	crossRefreshW := httptest.NewRecorder()
	engine.ServeHTTP(crossRefreshW, crossRefreshReq)
	if crossRefreshW.Code != http.StatusForbidden {
		t.Fatalf("expected 403 REALM_MISMATCH on cross-realm refresh, got %d: %s", crossRefreshW.Code, crossRefreshW.Body.String())
	}

	// 6. Cross-realm logout attempt from Origin https://app-a.io with tenant-b refresh cookie fails with 403 REALM_MISMATCH
	crossLogoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	crossLogoutReq.Header.Set("Origin", "https://app-a.io")
	crossLogoutReq.AddCookie(refreshCk)
	crossLogoutW := httptest.NewRecorder()
	engine.ServeHTTP(crossLogoutW, crossLogoutReq)
	if crossLogoutW.Code != http.StatusForbidden {
		t.Fatalf("expected 403 REALM_MISMATCH on cross-realm logout, got %d: %s", crossLogoutW.Code, crossLogoutW.Body.String())
	}

	// 7. Browser GET /api/users from https://app-b.org uses tenant-b service account (client-b/secret-b)
	usersBrowserReq := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	usersBrowserReq.Header.Set("Origin", "https://app-b.org")
	usersBrowserReq.AddCookie(accessCk)
	usersBrowserW := httptest.NewRecorder()
	engine.ServeHTTP(usersBrowserW, usersBrowserReq)
	if usersBrowserW.Code != http.StatusOK {
		t.Fatalf("expected 200 on browser /api/users for tenant-b, got %d: %s", usersBrowserW.Code, usersBrowserW.Body.String())
	}

	// 8. Non-browser GET /api/users without Origin header falls back to Bearer JWT iss realm (tenant-b) and uses client-b/secret-b
	usersCLIReq := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	usersCLIReq.Header.Set("Authorization", "Bearer "+accessCk.Value)
	usersCLIW := httptest.NewRecorder()
	engine.ServeHTTP(usersCLIW, usersCLIReq)
	if usersCLIW.Code != http.StatusOK {
		t.Fatalf("expected 200 on non-browser Bearer /api/users for tenant-b, got %d: %s", usersCLIW.Code, usersCLIW.Body.String())
	}

	// 9. Warm-cache RefreshFromCookie replay from cross-realm Origin must return 403 REALM_MISMATCH WITH NO Set-Cookie leakage
	kcServerRefreshAdded := signRouterTestJWT(t, privKey, map[string]interface{}{
		"iss": kcURL + "/realms/tenant-b", "sub": "user-b-1", "typ": "Refresh",
		"exp": time.Now().Add(2 * time.Hour).Unix(), "iat": time.Now().Unix(),
	})
	// First warm refreshCache legitimately on tenant-b
	warmReq := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	warmReq.Header.Set("Origin", "https://app-b.org")
	warmReq.AddCookie(&http.Cookie{Name: config.CookieRefreshToken, Value: kcServerRefreshAdded})
	warmW := httptest.NewRecorder()
	engine.ServeHTTP(warmW, warmReq)
	if warmW.Code != http.StatusOK {
		t.Fatalf("expected 200 warming refreshCache on tenant-b, got %d: %s", warmW.Code, warmW.Body.String())
	}

	// Immediately replay the SAME tenant-b refresh cookie from Origin https://app-a.io while refreshCache is warm
	crossCookieReplayReq := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	crossCookieReplayReq.Header.Set("Origin", "https://app-a.io")
	crossCookieReplayReq.AddCookie(&http.Cookie{Name: config.CookieRefreshToken, Value: kcServerRefreshAdded})
	crossCookieReplayW := httptest.NewRecorder()
	engine.ServeHTTP(crossCookieReplayW, crossCookieReplayReq)
	if crossCookieReplayW.Code != http.StatusForbidden {
		t.Fatalf("expected 403 REALM_MISMATCH on cross-realm cookie refresh, got %d: %s", crossCookieReplayW.Code, crossCookieReplayW.Body.String())
	}
	if len(crossCookieReplayW.Result().Cookies()) > 0 {
		t.Fatalf("expected zero Set-Cookie headers on cross-realm 403 response, got %v", crossCookieReplayW.Result().Cookies())
	}

	// 10. Callback error redirect returns user to sealed AuthState.FrontendOrigin (not default FrontendBaseURL)
	errLoginReq := httptest.NewRequest(http.MethodGet, "/api/auth/login?redirect_uri=https://app-b.org/home", nil)
	errLoginW := httptest.NewRecorder()
	engine.ServeHTTP(errLoginW, errLoginReq)
	errLoc, _ := url.Parse(errLoginW.Header().Get("Location"))
	errState := errLoc.Query().Get("state")
	var errStateCk *http.Cookie
	for _, ck := range errLoginW.Result().Cookies() {
		if ck.Name == config.CookieAuthState {
			errStateCk = ck
		}
	}
	cbErrReq := httptest.NewRequest(http.MethodGet, "/api/auth/callback?error=access_denied&error_description=cancelled&state="+url.QueryEscape(errState), nil)
	cbErrReq.AddCookie(errStateCk)
	cbErrW := httptest.NewRecorder()
	engine.ServeHTTP(cbErrW, cbErrReq)
	if cbErrW.Code != http.StatusFound || !strings.HasPrefix(cbErrW.Header().Get("Location"), "https://app-b.org/?error=access_denied") {
		t.Fatalf("expected callback error redirect to https://app-b.org, got %d loc=%q", cbErrW.Code, cbErrW.Header().Get("Location"))
	}

	// 11. POST /api/auth/callback from a mismatched Origin (https://app-a.io trying to exchange https://app-b.org's state) is rejected with 403 ORIGIN_MISMATCH
	postLoginReq := httptest.NewRequest(http.MethodGet, "/api/auth/login?redirect_uri=https://app-b.org/home", nil)
	postLoginW := httptest.NewRecorder()
	engine.ServeHTTP(postLoginW, postLoginReq)
	postLoc, _ := url.Parse(postLoginW.Header().Get("Location"))
	postState := postLoc.Query().Get("state")
	var postStateCk *http.Cookie
	for _, ck := range postLoginW.Result().Cookies() {
		if ck.Name == config.CookieAuthState {
			postStateCk = ck
		}
	}
	postBody := strings.NewReader(`{"code":"test-code","state":"` + postState + `"}`)
	postCbReq := httptest.NewRequest(http.MethodPost, "/api/auth/callback", postBody)
	postCbReq.Header.Set("Content-Type", "application/json")
	postCbReq.Header.Set("Origin", "https://app-a.io")
	// Include a shadowing first kc_auth_state cookie to also test multi-cookie ConsumeStateCookie handling
	postCbReq.AddCookie(&http.Cookie{Name: config.CookieAuthState, Value: "shadowing-other-domain-cookie"})
	postCbReq.AddCookie(postStateCk)
	postCbW := httptest.NewRecorder()
	engine.ServeHTTP(postCbW, postCbReq)
	if postCbW.Code != http.StatusForbidden {
		t.Fatalf("expected 403 ORIGIN_MISMATCH on cross-origin POST /api/auth/callback, got %d: %s", postCbW.Code, postCbW.Body.String())
	}

	// Same POST /api/auth/callback from matching Origin https://app-b.org succeeds even with shadowing kc_auth_state cookie present
	postCbValidReq := httptest.NewRequest(http.MethodPost, "/api/auth/callback", strings.NewReader(`{"code":"test-code","state":"`+postState+`"}`))
	postCbValidReq.Header.Set("Content-Type", "application/json")
	postCbValidReq.Header.Set("Origin", "https://app-b.org")
	postCbValidReq.AddCookie(&http.Cookie{Name: config.CookieAuthState, Value: "shadowing-other-domain-cookie"})
	postCbValidReq.AddCookie(postStateCk)
	postCbValidW := httptest.NewRecorder()
	engine.ServeHTTP(postCbValidW, postCbValidReq)
	if postCbValidW.Code != http.StatusOK {
		t.Fatalf("expected 200 on matching-origin POST /api/auth/callback with shadowing cookie, got %d: %s", postCbValidW.Code, postCbValidW.Body.String())
	}
}

type stubAWSHandler struct{}

func (stubAWSHandler) GetOnboarding(c *gin.Context)    { c.Status(http.StatusOK) }
func (stubAWSHandler) ListAccounts(c *gin.Context)     { c.Status(http.StatusOK) }
func (stubAWSHandler) CreateConnection(c *gin.Context) { c.Status(http.StatusCreated) }
func (stubAWSHandler) Recheck(c *gin.Context)          { c.Status(http.StatusAccepted) }
func (stubAWSHandler) DeleteConnection(c *gin.Context) { c.Status(http.StatusNoContent) }

type permAuth struct {
	principal security.Principal
}

func (a permAuth) Authenticate(_ context.Context, _ string) (security.Principal, error) {
	return a.principal, nil
}

func (a permAuth) Authorize(_ context.Context, _ string, permission string) (bool, error) {
	return a.principal.HasPermission(permission), nil
}

func (a permAuth) HasPermission(_ context.Context, p security.Principal, permission string) (bool, error) {
	return p.HasPermission(permission), nil
}

func (a permAuth) HasRole(_ context.Context, p security.Principal, role string) (bool, error) {
	return p.HasRole(role), nil
}

func TestRouterWiring_AWSRoutesRequirePermission(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{
		Environment:     "local",
		FrontendBaseURL: "http://localhost:3000",
		BackendBaseURL:  "http://localhost:8000",
		KeycloakBaseURL: "https://auth.example.com",
		OtelSDKDisabled: true,
	}

	makeEngine := func(p security.Principal) *gin.Engine {
		auth := permAuth{principal: p}
		kcProvider := keycloak.NewProvider(cfg)
		return New(Dependencies{
			Config:         cfg,
			AuthMiddleware: security.NewMiddleware(auth, auth),
			AuthHandler:    keycloak.NewHandler(cfg, kcProvider),
			ConfigHandler:  uiconfig.NewHandler(uiconfig.NewRegistry()),
			HealthHandler:  core.NewHealthHandler("0.1.0", stubDB{status: "up"}),
			AWSHandler:     awsaccounts.Handler(stubAWSHandler{}),
		})
	}

	t.Run("lacking permissions returns 403", func(t *testing.T) {
		engine := makeEngine(security.Principal{UserID: "u1", Realm: "acme", Role: "USER"})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/aws/accounts", nil)
		req.Header.Set("Authorization", "Bearer tok")
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", w.Code)
		}
	})

	t.Run("with aws_account#read returns 200", func(t *testing.T) {
		engine := makeEngine(security.Principal{
			UserID:      "u1",
			Realm:       "acme",
			Role:        "USER",
			Permissions: []string{"aws_account#read"},
		})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/aws/accounts", nil)
		req.Header.Set("Authorization", "Bearer tok")
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
	})
}
