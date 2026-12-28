package uiconfig

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-backend-template/internal/security"

	"github.com/gin-gonic/gin"
)

func TestRegistryAndHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := NewRegistry()

	admin := security.Principal{UserID: "1", Role: "ADMIN"}
	user := security.Principal{UserID: "2", Role: "USER"}
	guest := security.Principal{UserID: "3", Role: "GUEST"}

	adminFlags := reg.EvaluateAll(context.Background(), admin)
	if !adminFlags["sidebar_nav_users"] || !adminFlags["user_list"] || !adminFlags["user_delete"] {
		t.Errorf("expected admin flags enabled: %+v", adminFlags)
	}

	userFlags := reg.EvaluateAll(context.Background(), user)
	if userFlags["sidebar_nav_users"] || userFlags["user_list"] {
		t.Errorf("expected admin-only flags disabled for USER: %+v", userFlags)
	}
	if !userFlags["sidebar_nav_home"] {
		t.Errorf("expected sidebar_nav_home enabled for USER")
	}

	guestFlags := reg.EvaluateAll(context.Background(), guest)
	if guestFlags["user_edit"] {
		t.Errorf("expected user_edit disabled for GUEST")
	}

	h := NewHandler(reg)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		security.SetPrincipalInGin(c, admin)
		c.Next()
	})
	r.GET("/api/config", h.GetConfig)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body map[string]bool
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode JSON: %v", err)
	}
	if !body["sidebar_nav_home"] || !body["user_list"] {
		t.Errorf("unexpected /api/config response: %+v", body)
	}
}

func TestRequirePermission(t *testing.T) {
	reg := NewRegistry()

	reader := security.Principal{
		UserID:      "u1",
		Role:        "USER",
		Permissions: []string{"aws_account#read"},
	}
	dev := security.Principal{
		UserID: "u2",
		Role:   "DEVELOPER",
	}
	guest := security.Principal{
		UserID:      "u3",
		Role:        "GUEST",
		Permissions: []string{"aws_account#read"},
	}
	anon := security.Principal{}

	readEval := RequirePermission("aws_account#read")
	manageEval := RequirePermission("aws_account#manage")

	if !readEval(context.Background(), reader) {
		t.Errorf("expected reader to have aws_account#read")
	}
	if manageEval(context.Background(), reader) {
		t.Errorf("expected reader NOT to have aws_account#manage")
	}
	if !readEval(context.Background(), dev) || !manageEval(context.Background(), dev) {
		t.Errorf("expected DEVELOPER to bypass permission checks")
	}
	if readEval(context.Background(), guest) {
		t.Errorf("expected GUEST to be denied")
	}
	if readEval(context.Background(), anon) {
		t.Errorf("expected unauthenticated principal to be denied")
	}

	flags := reg.EvaluateAll(context.Background(), reader)
	for _, key := range []string{"sidebar_nav_aws_accounts", "aws_view_accounts", "aws_manage_accounts"} {
		if _, ok := flags[key]; !ok {
			t.Errorf("expected EvaluateAll to contain %q", key)
		}
	}
	if !flags["sidebar_nav_aws_accounts"] || !flags["aws_view_accounts"] {
		t.Errorf("expected read flags to be true for reader: %+v", flags)
	}
	if flags["aws_manage_accounts"] {
		t.Errorf("expected aws_manage_accounts to be false for reader: %+v", flags)
	}
}

type stubAuthorizer struct {
	allowed map[string]bool
	err     error
}

func (s *stubAuthorizer) HasPermission(_ context.Context, _ security.Principal, permission string) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	return s.allowed[permission], nil
}

func (s *stubAuthorizer) HasRole(_ context.Context, _ security.Principal, _ string) (bool, error) {
	return false, nil
}

func TestRequirePermissionWithAuthorizer(t *testing.T) {
	principal := security.Principal{
		UserID: "u1",
		Role:   "USER",
		// Permissions intentionally empty (as produced by Claims.ToPrincipal()).
	}

	grantReg := NewRegistry(WithAuthorizer(&stubAuthorizer{
		allowed: map[string]bool{"aws_account#read": true},
	}))
	flags := grantReg.EvaluateAll(context.Background(), principal)
	if !flags["aws_view_accounts"] {
		t.Errorf("expected aws_view_accounts to be true when authorizer grants aws_account#read")
	}
	if flags["aws_manage_accounts"] {
		t.Errorf("expected aws_manage_accounts to be false when authorizer denies aws_account#manage")
	}

	errReg := NewRegistry(WithAuthorizer(&stubAuthorizer{
		err: errors.New("uma unavailable"),
	}))
	errFlags := errReg.EvaluateAll(context.Background(), principal)
	if errFlags["aws_view_accounts"] {
		t.Errorf("expected aws_view_accounts to be false when authorizer errors")
	}
}
