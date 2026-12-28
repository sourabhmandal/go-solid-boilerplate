package awsaccounts

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-backend-template/internal/repository"
	"go-backend-template/internal/security"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func newTestRouter(svc *Service, withPrincipal bool, realm string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if withPrincipal {
		r.Use(func(c *gin.Context) {
			security.SetPrincipalInGin(c, security.Principal{
				UserID: "user-1",
				Realm:  realm,
				Role:   "ADMIN",
			})
			c.Next()
		})
	}
	h := NewHandler(svc)
	r.GET("/api/aws/onboarding", h.GetOnboarding)
	r.GET("/api/aws/accounts", h.ListAccounts)
	r.POST("/api/aws/connections", h.CreateConnection)
	r.POST("/api/aws/checks", h.Recheck)
	r.DELETE("/api/aws/connections/:id", h.DeleteConnection)
	return r
}

func newHTTPTestSetup() (*Service, *fakeStore, *fakeRunner) {
	store := newFakeStore()
	runner := &fakeRunner{}
	return newTestService(store, runner), store, runner
}

func TestHandler_CreateConnection(t *testing.T) {
	t.Run("valid request returns 201 with root_account_id", func(t *testing.T) {
		svc, _, _ := newHTTPTestSetup()
		r := newTestRouter(svc, true, "acme")

		body := bytes.NewBufferString(`{"kind":"single","root_account_id":"1234-5678-9012"}`)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/aws/connections", body)
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		if w.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
		}
		var resp ConnectionDTO
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp.RootAccountID != "123456789012" {
			t.Errorf("expected root_account_id 123456789012, got %q", resp.RootAccountID)
		}
	})

	t.Run("malformed JSON returns 400 with code field", func(t *testing.T) {
		svc, _, _ := newHTTPTestSetup()
		r := newTestRouter(svc, true, "acme")

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/aws/connections", bytes.NewBufferString(`{bad json`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", w.Code)
		}
		var errResp map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("decode error: %v", err)
		}
		if _, ok := errResp["code"]; !ok {
			t.Errorf("expected code field in error response: %+v", errResp)
		}
	})

	t.Run("invalid account ID returns 400", func(t *testing.T) {
		svc, _, _ := newHTTPTestSetup()
		r := newTestRouter(svc, true, "acme")

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/aws/connections", bytes.NewBufferString(`{"kind":"single","root_account_id":"123"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("already taken returns 409", func(t *testing.T) {
		svc, store, _ := newHTTPTestSetup()
		connID := uuid.New()
		store.connections[connID] = &repository.AwsConnection{
			ID:            connID,
			Realm:         "acme",
			Kind:          "single",
			RootAccountID: "123456789012",
		}
		r := newTestRouter(svc, true, "acme")

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/aws/connections", bytes.NewBufferString(`{"kind":"single","root_account_id":"123456789012"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		if w.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestHandler_RealmFromPrincipalOnly(t *testing.T) {
	svc, store, _ := newHTTPTestSetup()
	r := newTestRouter(svc, true, "principal-realm")

	body := bytes.NewBufferString(`{"realm":"other","kind":"single","root_account_id":"123456789012"}`)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/aws/connections", body)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	if _, ok := store.workspaces["other"]; ok {
		t.Errorf("expected realm 'other' from body to be ignored")
	}
	if _, ok := store.workspaces["principal-realm"]; !ok {
		t.Errorf("expected workspace to be created under 'principal-realm'")
	}
}

func TestHandler_NoPrincipal(t *testing.T) {
	svc, _, _ := newHTTPTestSetup()
	r := newTestRouter(svc, false, "")

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/aws/onboarding"},
		{http.MethodGet, "/api/aws/accounts"},
		{http.MethodPost, "/api/aws/connections"},
		{http.MethodPost, "/api/aws/checks"},
		{http.MethodDelete, "/api/aws/connections/" + uuid.New().String()},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: expected 401, got %d", tc.method, tc.path, w.Code)
		}
	}
}

func TestHandler_Recheck(t *testing.T) {
	t.Run("empty body returns 202", func(t *testing.T) {
		svc, store, _ := newHTTPTestSetup()
		store.workspaces["acme"] = &repository.AwsWorkspace{Realm: "acme", ExternalID: "ext-1"}
		connID := uuid.New()
		store.connections[connID] = &repository.AwsConnection{
			ID:            connID,
			Realm:         "acme",
			Kind:          "single",
			RootAccountID: "123456789012",
		}
		r := newTestRouter(svc, true, "acme")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/aws/checks", nil))

		if w.Code != http.StatusAccepted {
			t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
		}
		var resp RecheckAcceptedDTO
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp.Status != "accepted" {
			t.Errorf("expected status 'accepted', got %q", resp.Status)
		}
	})

	t.Run("claimed returns 409", func(t *testing.T) {
		svc, store, _ := newHTTPTestSetup()
		store.workspaces["acme"] = &repository.AwsWorkspace{Realm: "acme", ExternalID: "ext-1"}
		connID := uuid.New()
		store.connections[connID] = &repository.AwsConnection{
			ID:             connID,
			Realm:          "acme",
			Kind:           "single",
			RootAccountID:  "123456789012",
			CheckStartedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
		}
		r := newTestRouter(svc, true, "acme")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/aws/checks", nil))

		if w.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestHandler_DeleteConnection(t *testing.T) {
	t.Run("bad UUID returns 404", func(t *testing.T) {
		svc, _, _ := newHTTPTestSetup()
		r := newTestRouter(svc, true, "acme")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/aws/connections/not-a-uuid", nil))

		if w.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", w.Code)
		}
	})

	t.Run("valid delete returns 204", func(t *testing.T) {
		svc, store, _ := newHTTPTestSetup()
		connID := uuid.New()
		store.connections[connID] = &repository.AwsConnection{
			ID:            connID,
			Realm:         "acme",
			Kind:          "single",
			RootAccountID: "123456789012",
		}
		r := newTestRouter(svc, true, "acme")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/aws/connections/"+connID.String(), nil))

		if w.Code != http.StatusNoContent {
			t.Fatalf("expected 204, got %d: %s", w.Code, w.Body.String())
		}
	})
}
