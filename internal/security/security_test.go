package security

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"sambhav-support-chat/internal/config"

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
