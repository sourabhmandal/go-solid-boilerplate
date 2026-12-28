package uiconfig

import (
	"context"
	"strings"

	"go-backend-template/internal/security"

	"github.com/gin-gonic/gin"
)

// Evaluator is a predicate function that determines if a UI component or action is permitted for a Principal.
type Evaluator func(ctx context.Context, principal security.Principal) bool

// RequireRole returns an Evaluator checking if the principal's role matches any of the allowed roles.
// Note: DEVELOPER is automatically granted access.
func RequireRole(allowedRoles ...string) Evaluator {
	return func(_ context.Context, principal security.Principal) bool {
		if !principal.IsAuthenticated() || strings.EqualFold(principal.Role, "GUEST") {
			return false
		}
		if principal.HasRole("DEVELOPER") {
			return true
		}
		return principal.HasAnyRole(allowedRoles...)
	}
}

type authorizerContextKey struct{}

func withAuthorizer(ctx context.Context, a security.Authorizer) context.Context {
	return context.WithValue(ctx, authorizerContextKey{}, a)
}

func authorizerFromContext(ctx context.Context) security.Authorizer {
	if ctx == nil {
		return nil
	}
	a, _ := ctx.Value(authorizerContextKey{}).(security.Authorizer)
	return a
}

// RequirePermission returns an Evaluator checking if the principal has the given permission.
// Note: DEVELOPER is automatically granted access, and GUEST or unauthenticated principals are denied.
func RequirePermission(permission string) Evaluator {
	return func(ctx context.Context, principal security.Principal) bool {
		if !principal.IsAuthenticated() || strings.EqualFold(principal.Role, "GUEST") {
			return false
		}
		if principal.HasRole("DEVELOPER") {
			return true
		}
		if auth := authorizerFromContext(ctx); auth != nil {
			ok, err := auth.HasPermission(ctx, principal, permission)
			return err == nil && ok
		}
		return principal.HasPermission(permission)
	}
}

// Always returns a static boolean evaluator.
func Always(value bool) Evaluator {
	return func(_ context.Context, _ security.Principal) bool {
		return value
	}
}

// RequireRoleOrSelf returns an Evaluator checking if the principal matches any of the allowed roles,
// OR if the Gin route parameter 'id' matches the principal's UserID.
func RequireRoleOrSelf(allowedRoles ...string) Evaluator {
	return func(ctx context.Context, principal security.Principal) bool {
		if !principal.IsAuthenticated() {
			return false
		}
		if principal.HasRole("DEVELOPER") || principal.HasAnyRole(allowedRoles...) {
			return true
		}
		if c, ok := ctx.(*gin.Context); ok {
			idStr := c.Param("id")
			if idStr != "" && principal.UserID == idStr {
				return true
			}
		}
		return false
	}
}
