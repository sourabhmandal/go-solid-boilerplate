package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"sambhav-support-chat/internal/config"
	"sambhav-support-chat/internal/core"
	"sambhav-support-chat/internal/security"
	"sambhav-support-chat/internal/security/keycloak"
	"sambhav-support-chat/internal/uiconfig"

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
