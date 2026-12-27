package security

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"go-backend-template/internal/config"
	"go-backend-template/internal/core"
	"go-backend-template/internal/repository"

	"github.com/gin-gonic/gin"
)

type mockAuthenticator struct {
	principal Principal
	err       error
}

func (m *mockAuthenticator) Authenticate(_ context.Context, _ string) (Principal, error) {
	return m.principal, m.err
}

func TestPrincipalMethods(t *testing.T) {
	p := Principal{
		UserID:      "u-100",
		Username:    "alex",
		Email:       "alex@example.com",
		Role:        "ADMIN",
		Roles:       []string{"ADMIN", "USER"},
		Permissions: []string{"user#read", "user#write"},
	}

	if !p.IsAuthenticated() {
		t.Error("expected principal to be authenticated")
	}
	if !p.HasRole("admin") || !p.HasRole("USER") {
		t.Error("expected principal to have roles ADMIN and USER")
	}
	if p.HasRole("GUEST") {
		t.Error("did not expect principal to have role GUEST")
	}
	if !p.HasPermission("user#read") {
		t.Error("expected principal to have permission user#read")
	}
	if p.HasPermission("user#delete") {
		t.Error("did not expect principal to have permission user#delete")
	}
	if !p.IsAdminOrDeveloper() {
		t.Error("expected IsAdminOrDeveloper to be true")
	}
}

func TestRequireAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("missing credentials returns 401", func(t *testing.T) {
		mw := NewMiddleware(&mockAuthenticator{}, nil)
		r := gin.New()
		r.GET("/protected", mw.RequireAuth(), func(c *gin.Context) { c.Status(http.StatusOK) })

		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/protected", nil))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401, got %d", w.Code)
		}
	})

	t.Run("infrastructure error returns 503", func(t *testing.T) {
		mw := NewMiddleware(&mockAuthenticator{err: ErrAuthUnavailable}, nil)
		r := gin.New()
		r.GET("/protected", mw.RequireAuth(), func(c *gin.Context) { c.Status(http.StatusOK) })

		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer some-token")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("expected 503, got %d", w.Code)
		}
	})

	t.Run("valid cookie injects Principal into context", func(t *testing.T) {
		expected := Principal{UserID: "sub-100", Role: "USER"}
		mw := NewMiddleware(&mockAuthenticator{principal: expected}, nil)
		r := gin.New()
		r.GET("/protected", mw.RequireAuth(), func(c *gin.Context) {
			p, ok := PrincipalFromContext(c.Request.Context())
			if !ok || p.UserID != "sub-100" {
				c.AbortWithStatus(http.StatusUnauthorized)
				return
			}
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.AddCookie(&http.Cookie{Name: config.CookieAccessToken, Value: "valid-jwt"})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("expected 200, got %d", w.Code)
		}
	})
}

func TestRequireRoleAndPermissionAndCheckAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)

	user := Principal{
		UserID:      "u-1",
		Role:        "USER",
		Roles:       []string{"USER"},
		Permissions: []string{"item#read"},
	}

	mw := NewMiddleware(&mockAuthenticator{principal: user}, nil)
	r := gin.New()
	r.GET("/admin", mw.RequireAuth(), mw.RequireRole("ADMIN"), func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/user", mw.RequireAuth(), mw.RequireRole("USER"), func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/items", mw.RequireAuth(), mw.RequirePermission("item#write"), func(c *gin.Context) { c.Status(http.StatusCreated) })
	r.GET("/items", mw.RequireAuth(), mw.RequirePermission("item#read"), func(c *gin.Context) { c.Status(http.StatusOK) })

	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/admin", http.StatusForbidden},
		{http.MethodGet, "/user", http.StatusOK},
		{http.MethodPost, "/items", http.StatusForbidden},
		{http.MethodGet, "/items", http.StatusOK},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.AddCookie(&http.Cookie{Name: config.CookieAccessToken, Value: "tok"})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s %s: expected %d, got %d", tc.method, tc.path, tc.want, w.Code)
		}
	}

	t.Run("CheckAuth proceeds when unauthenticated", func(t *testing.T) {
		mwFail := NewMiddleware(&mockAuthenticator{err: errors.New("invalid")}, nil)
		r2 := gin.New()
		r2.GET("/config", mwFail.CheckAuth(), func(c *gin.Context) {
			_, ok := PrincipalFromGin(c)
			c.JSON(http.StatusOK, gin.H{"authenticated": ok})
		})
		w := httptest.NewRecorder()
		r2.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/config", nil))
		if w.Code != http.StatusOK {
			t.Errorf("expected 200, got %d", w.Code)
		}
	})
}

type stubRealmOriginStore struct {
	rows  []*repository.ListActiveRealmOriginsRow
	err   error
	calls atomic.Int32
}

func (s *stubRealmOriginStore) ListActiveRealmOrigins(_ context.Context) ([]*repository.ListActiveRealmOriginsRow, error) {
	s.calls.Add(1)
	if s.err != nil {
		return nil, s.err
	}
	return s.rows, nil
}

func TestNormalizeOrigin(t *testing.T) {
	validCases := []struct {
		raw  string
		want string
	}{
		{"https://App1.Example.com:443/home?x=1", "https://app1.example.com"},
		{"http://localhost:3000/", "http://localhost:3000"},
		{"http://EXAMPLE.com:80", "http://example.com"},
		{"  https://portal.school.edu:8443/auth/callback  ", "https://portal.school.edu:8443"},
	}
	for _, tc := range validCases {
		got, ok := NormalizeOrigin(tc.raw)
		if !ok || got != tc.want {
			t.Errorf("NormalizeOrigin(%q) = (%q, %v), want (%q, true)", tc.raw, got, ok, tc.want)
		}
	}

	invalidCases := []string{
		"",
		"   ",
		"null",
		"NULL",
		"/home",
		"//evil.com",
		"javascript:alert(1)",
		"ftp://files.example.com",
		"https://user:pass@app.example.com",
		"https://",
	}
	for _, raw := range invalidCases {
		if got, ok := NormalizeOrigin(raw); ok {
			t.Errorf("NormalizeOrigin(%q) = (%q, true), expected invalid", raw, got)
		}
	}
}

func TestRealmResolverSnapshotTTLAndStaleFallback(t *testing.T) {
	cfg := &config.Config{
		ServiceAccounts: map[string]config.ServiceAccountCredential{
			"tenant-a": {ClientID: "app", ClientSecret: "sec-a"},
			"tenant-b": {ClientID: "app", ClientSecret: "sec-b"},
		},
	}

	t.Run("cold-start store failure returns error and 503 in middleware", func(t *testing.T) {
		store := &stubRealmOriginStore{err: errors.New("db connection refused")}
		resolver := NewRealmResolver(store, cfg, 60*time.Second)

		if _, _, _, err := resolver.ResolveOrigin(context.Background(), "https://app-a.com"); err == nil {
			t.Fatal("expected cold-start ResolveOrigin error when DB fails")
		}

		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(resolver.Middleware())
		r.GET("/api/config", func(c *gin.Context) { c.Status(http.StatusOK) })

		req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
		req.Header.Set("Origin", "https://app-a.com")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 on cold-start DB failure, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("caches snapshot within TTL and serves stale snapshot on transient refresh failure", func(t *testing.T) {
		store := &stubRealmOriginStore{
			rows: []*repository.ListActiveRealmOriginsRow{
				{Origin: "https://app-a.com", Realm: "tenant-a"},
			},
		}
		resolver := NewRealmResolver(store, cfg, 40*time.Millisecond)

		for i := 0; i < 5; i++ {
			orig, realm, ok, err := resolver.ResolveOrigin(context.Background(), "https://APP-A.com:443")
			if err != nil || !ok || orig != "https://app-a.com" || realm != "tenant-a" {
				t.Fatalf("unexpected ResolveOrigin result: orig=%q realm=%q ok=%v err=%v", orig, realm, ok, err)
			}
		}
		if got := store.calls.Load(); got != 1 {
			t.Fatalf("expected 1 DB fetch within TTL, got %d", got)
		}

		// Simulate transient DB outage after TTL expires: stale snapshot must still succeed
		store.err = errors.New("temporary network blip")
		time.Sleep(55 * time.Millisecond)

		callsBeforeOutage := store.calls.Load()
		for i := 0; i < 4; i++ {
			_, realm, ok, err := resolver.ResolveOrigin(context.Background(), "https://app-a.com")
			if err != nil || !ok || realm != "tenant-a" {
				t.Fatalf("expected stale snapshot fallback, got realm=%q ok=%v err=%v", realm, ok, err)
			}
		}
		if got := store.calls.Load() - callsBeforeOutage; got != 1 {
			t.Fatalf("expected stale-on-error backoff to throttle DB retries to 1 call, got %d", got)
		}

		// Canceled caller context must not abort background snapshot refresh
		store.err = nil
		store.rows = []*repository.ListActiveRealmOriginsRow{
			{Origin: "https://app-b.com", Realm: "tenant-b"},
		}
		time.Sleep(60 * time.Millisecond)
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()
		if !resolver.IsAllowedOrigin(canceledCtx, "https://app-b.com") {
			t.Fatal("expected snapshot refresh to succeed despite canceled caller context")
		}
		if resolver.IsAllowedOrigin(context.Background(), "https://app-a.com") {
			t.Error("expected deactivated app-a.com to no longer be allowed after refresh")
		}
	})
}

func TestRealmResolverMiddlewareAndCrossRealmGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{
		ServiceAccounts: map[string]config.ServiceAccountCredential{
			"tenant-a": {ClientID: "client-a", ClientSecret: "secret-a"},
			"tenant-b": {ClientID: "client-b", ClientSecret: "secret-b"},
		},
	}
	store := &stubRealmOriginStore{
		rows: []*repository.ListActiveRealmOriginsRow{
			{Origin: "https://app-a.com", Realm: "tenant-a"},
			{Origin: "https://app-b.com", Realm: "tenant-b"},
			{Origin: "https://orphan.com", Realm: "unconfigured-realm"},
		},
	}
	resolver := NewRealmResolver(store, cfg, time.Minute)

	authTenantB := NewMiddleware(&mockAuthenticator{
		principal: Principal{UserID: "u-2", Role: "USER", Realm: "tenant-b"},
	}, nil)

	r := gin.New()
	api := r.Group("/api")
	api.Use(resolver.Middleware())
	{
		api.GET("/auth/login", func(c *gin.Context) {
			realm, _ := RealmFromContext(c.Request.Context())
			origin, _ := OriginFromContext(c.Request.Context())
			c.JSON(http.StatusOK, gin.H{"origin": origin, "realm": realm})
		})
		api.GET("/config", authTenantB.CheckAuth(), func(c *gin.Context) {
			realm, _ := RealmFromContext(c.Request.Context())
			_, hasPrincipal := PrincipalFromGin(c)
			c.JSON(http.StatusOK, gin.H{"realm": realm, "authenticated": hasPrincipal})
		})
		api.GET("/protected", authTenantB.RequireAuth(), func(c *gin.Context) {
			p, _ := PrincipalFromGin(c)
			realm, hasOriginRealm := RealmFromContext(c.Request.Context())
			c.JSON(http.StatusOK, gin.H{
				"principal_realm":  p.Realm,
				"origin_realm":     realm,
				"has_origin_realm": hasOriginRealm,
			})
		})
	}

	assertErrorCode := func(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
		t.Helper()
		if w.Code != wantStatus {
			t.Fatalf("expected status %d, got %d: %s", wantStatus, w.Code, w.Body.String())
		}
		var dto core.ErrorDetailsResponseDTO
		if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil {
			t.Fatalf("failed to decode ErrorDetailsResponseDTO: %v (body=%s)", err, w.Body.String())
		}
		if dto.Code != wantCode {
			t.Fatalf("expected error code %q, got %q (%+v)", wantCode, dto.Code, dto)
		}
	}

	t.Run("mapped Origin resolves realm and matching token succeeds", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
		req.Header.Set("Origin", "https://app-b.com")
		req.Header.Set("Authorization", "Bearer tok-b")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("Origin: null is rejected with 403 ORIGIN_NOT_ALLOWED", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
		req.Header.Set("Origin", "null")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assertErrorCode(t, w, http.StatusForbidden, "ORIGIN_NOT_ALLOWED")
	})

	t.Run("unmapped Origin is rejected with 403 ORIGIN_NOT_ALLOWED", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
		req.Header.Set("Origin", "https://evil.com")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assertErrorCode(t, w, http.StatusForbidden, "ORIGIN_NOT_ALLOWED")
	})

	t.Run("mapped Origin without service-accounts.json entry fails with 403 REALM_SERVICE_ACCOUNT_NOT_CONFIGURED", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
		req.Header.Set("Origin", "https://orphan.com")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assertErrorCode(t, w, http.StatusForbidden, "REALM_SERVICE_ACCOUNT_NOT_CONFIGURED")
	})

	t.Run("login without Origin resolves from Referer or redirect_uri and blocks mismatch", func(t *testing.T) {
		reqRef := httptest.NewRequest(http.MethodGet, "/api/auth/login", nil)
		reqRef.Header.Set("Referer", "https://App-A.com:443/welcome?next=1")
		wRef := httptest.NewRecorder()
		r.ServeHTTP(wRef, reqRef)
		if wRef.Code != http.StatusOK {
			t.Fatalf("expected 200 via Referer, got %d: %s", wRef.Code, wRef.Body.String())
		}

		reqRedir := httptest.NewRequest(http.MethodGet, "/api/auth/login?redirect_uri=https://app-b.com/home", nil)
		wRedir := httptest.NewRecorder()
		r.ServeHTTP(wRedir, reqRedir)
		if wRedir.Code != http.StatusOK {
			t.Fatalf("expected 200 via redirect_uri, got %d: %s", wRedir.Code, wRedir.Body.String())
		}

		reqMismatch := httptest.NewRequest(http.MethodGet, "/api/auth/login?redirect_uri=https://app-b.com/home", nil)
		reqMismatch.Header.Set("Origin", "https://app-a.com")
		wMismatch := httptest.NewRecorder()
		r.ServeHTTP(wMismatch, reqMismatch)
		assertErrorCode(t, wMismatch, http.StatusForbidden, "ORIGIN_MISMATCH")
	})

	t.Run("non-browser request without Origin/Referer falls back to Bearer JWT realm", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
		req.Header.Set("Authorization", "Bearer tok-b")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 for non-browser Bearer client, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("cross-realm token from mapped browser Origin is rejected on RequireAuth and CheckAuth", func(t *testing.T) {
		reqProtected := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
		reqProtected.Header.Set("Origin", "https://app-a.com")
		reqProtected.Header.Set("Authorization", "Bearer tok-b")
		wProtected := httptest.NewRecorder()
		r.ServeHTTP(wProtected, reqProtected)
		assertErrorCode(t, wProtected, http.StatusForbidden, "REALM_MISMATCH")

		reqCheck := httptest.NewRequest(http.MethodGet, "/api/config", nil)
		reqCheck.Header.Set("Origin", "https://app-a.com")
		reqCheck.Header.Set("Authorization", "Bearer tok-b")
		wCheck := httptest.NewRecorder()
		r.ServeHTTP(wCheck, reqCheck)
		assertErrorCode(t, wCheck, http.StatusForbidden, "REALM_MISMATCH")
	})

	t.Run("RequirePermission cookie refresh enforces realm match and propagates ErrRealmMismatch as 403", func(t *testing.T) {
		refMismatchAuth := &mockRefreshAuthenticator{
			mockAuthenticator: mockAuthenticator{
				principal: Principal{UserID: "u-1", Role: "USER", Realm: "tenant-a"},
			},
			refreshErr: ErrRealmMismatch,
		}
		unauthAuthorizer := &mockAuthorizer{permErr: ErrUnauthenticated}
		mwMismatch := NewMiddleware(refMismatchAuth, unauthAuthorizer)

		rPerm := gin.New()
		rPerm.Use(resolver.Middleware())
		rPerm.GET("/api/items", mwMismatch.RequireAuth(), mwMismatch.RequirePermission("item#read"), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/api/items", nil)
		req.Header.Set("Origin", "https://app-a.com")
		req.Header.Set("Authorization", "Bearer tok-a")
		w := httptest.NewRecorder()
		rPerm.ServeHTTP(w, req)
		assertErrorCode(t, w, http.StatusForbidden, "REALM_MISMATCH")

		// Also reject if RefreshFromCookie returns a principal belonging to a different realm
		refCrossPrincipal := &mockRefreshAuthenticator{
			mockAuthenticator: mockAuthenticator{
				principal: Principal{UserID: "u-1", Role: "USER", Realm: "tenant-a"},
			},
			refreshPrincipal: Principal{UserID: "u-2", Role: "USER", Realm: "tenant-b"},
		}
		mwCross := NewMiddleware(refCrossPrincipal, unauthAuthorizer)
		rCross := gin.New()
		rCross.Use(resolver.Middleware())
		rCross.GET("/api/items", mwCross.RequireAuth(), mwCross.RequirePermission("item#read"), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
		wCross := httptest.NewRecorder()
		rCross.ServeHTTP(wCross, req)
		assertErrorCode(t, wCross, http.StatusForbidden, "REALM_MISMATCH")
	})
}

type mockRefreshAuthenticator struct {
	mockAuthenticator
	refreshPrincipal Principal
	refreshErr       error
}

func (m *mockRefreshAuthenticator) AuthenticateRequest(c *gin.Context) (Principal, error) {
	return m.Authenticate(c.Request.Context(), "tok")
}

func (m *mockRefreshAuthenticator) RefreshFromCookie(_ *gin.Context) (Principal, error) {
	return m.refreshPrincipal, m.refreshErr
}

type mockAuthorizer struct {
	permAllowed bool
	permErr     error
}

func (m *mockAuthorizer) HasRole(_ context.Context, p Principal, role string) (bool, error) {
	return p.HasRole(role), nil
}

func (m *mockAuthorizer) HasPermission(_ context.Context, _ Principal, _ string) (bool, error) {
	return m.permAllowed, m.permErr
}
