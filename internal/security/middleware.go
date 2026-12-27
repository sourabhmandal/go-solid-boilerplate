package security

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go-backend-template/internal/config"
	"go-backend-template/internal/core"

	"github.com/gin-gonic/gin"
)

type principalContextKey struct{}

// PrincipalGinKey is the key used to store the Principal in gin.Context.
const PrincipalGinKey = "principal"

// ContextWithPrincipal returns a new context.Context carrying the authenticated Principal.
func ContextWithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, p)
}

// PrincipalFromContext retrieves the authenticated Principal from a standard Go context.Context.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	if p, ok := ctx.Value(principalContextKey{}).(Principal); ok && p.IsAuthenticated() {
		return p, true
	}
	if gc, ok := ctx.(*gin.Context); ok {
		if gc.Request != nil {
			if p, ok := gc.Request.Context().Value(principalContextKey{}).(Principal); ok && p.IsAuthenticated() {
				return p, true
			}
		}
		if val, exists := gc.Get(PrincipalGinKey); exists {
			if p, ok := val.(Principal); ok && p.IsAuthenticated() {
				return p, true
			}
		}
	}
	return Principal{}, false
}

// PrincipalFromGin retrieves the authenticated Principal from a *gin.Context.
func PrincipalFromGin(c *gin.Context) (Principal, bool) {
	if c == nil {
		return Principal{}, false
	}
	if c.Request != nil {
		if p, ok := PrincipalFromContext(c.Request.Context()); ok {
			return p, true
		}
	}
	if val, exists := c.Get(PrincipalGinKey); exists {
		if p, ok := val.(Principal); ok && p.IsAuthenticated() {
			return p, true
		}
	}
	return Principal{}, false
}

// SetPrincipalInGin injects the Principal into both the standard Go request context and Gin context.
func SetPrincipalInGin(c *gin.Context, p Principal) {
	if c == nil {
		return
	}
	c.Set(PrincipalGinKey, p)
	if c.Request != nil {
		ctx := ContextWithPrincipal(c.Request.Context(), p)
		c.Request = c.Request.WithContext(ctx)
	}
}

// Middleware integrates Authentication (AuthN) and Authorization (AuthZ) into Gin routes.
type Middleware struct {
	Authenticator Authenticator
	Authorizer    Authorizer
}

// NewMiddleware constructs a security Middleware with the given Authenticator and Authorizer.
func NewMiddleware(authenticator Authenticator, authorizer Authorizer) *Middleware {
	if authorizer == nil {
		authorizer = DefaultAuthorizer{}
	}
	return &Middleware{
		Authenticator: authenticator,
		Authorizer:    authorizer,
	}
}

// RequireAuth enforces authentication, populating the Principal into the request context.
func (m *Middleware) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if m == nil || m.Authenticator == nil {
			unauthorized(c)
			return
		}

		principal, err := m.authenticateGin(c)
		if err != nil {
			if errors.Is(err, ErrAuthUnavailable) {
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
					"error":   "service_unavailable",
					"message": "authentication service temporarily unavailable",
				})
				return
			}
			if errors.Is(err, ErrRealmMismatch) {
				core.RespondWithAppError(c, core.NewAppError(
					"REALM_MISMATCH",
					http.StatusForbidden,
					"Authenticated token realm does not match origin realm",
				))
				return
			}
			unauthorized(c)
			return
		}

		if !principal.IsAuthenticated() {
			unauthorized(c)
			return
		}

		if !enforceOriginRealmMatch(c, principal) {
			return
		}

		SetPrincipalInGin(c, principal)
		c.Next()
	}
}

// CheckAuth attempts to authenticate the caller if credentials are present,
// injecting the Principal into the request context without aborting unauthenticated requests.
// If an authenticated token belongs to a different realm than the origin-resolved realm, it rejects with 403 REALM_MISMATCH.
func (m *Middleware) CheckAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if m != nil && m.Authenticator != nil {
			principal, err := m.authenticateGin(c)
			if err != nil {
				if errors.Is(err, ErrRealmMismatch) {
					core.RespondWithAppError(c, core.NewAppError(
						"REALM_MISMATCH",
						http.StatusForbidden,
						"Authenticated token realm does not match origin realm",
					))
					return
				}
			} else if principal.IsAuthenticated() {
				if !enforceOriginRealmMatch(c, principal) {
					return
				}
				SetPrincipalInGin(c, principal)
			}
		}
		c.Next()
	}
}

func enforceOriginRealmMatch(c *gin.Context, principal Principal) bool {
	if c == nil || c.Request == nil {
		return true
	}
	resolvedRealm, hasResolvedRealm := RealmFromContext(c.Request.Context())
	principalRealm := strings.TrimSpace(principal.Realm)
	if hasResolvedRealm && principalRealm != "" && !strings.EqualFold(resolvedRealm, principalRealm) {
		core.RespondWithAppError(c, core.NewAppError(
			"REALM_MISMATCH",
			http.StatusForbidden,
			"Authenticated token realm does not match origin realm",
		))
		return false
	}
	return true
}

// RequireRole enforces that the authenticated Principal holds at least one of the specified roles.
// Principals with the DEVELOPER role are automatically granted access.
func (m *Middleware) RequireRole(roles ...string) gin.HandlerFunc {
	authorizer := m.authorizerOrDefault()

	return func(c *gin.Context) {
		principal, ok := PrincipalFromGin(c)
		if !ok {
			unauthorized(c)
			return
		}

		if isDev, err := authorizer.HasRole(c.Request.Context(), principal, "DEVELOPER"); err == nil && isDev {
			c.Next()
			return
		}

		for _, role := range roles {
			trimmed := strings.TrimSpace(role)
			if trimmed == "" {
				continue
			}
			allowed, err := authorizer.HasRole(c.Request.Context(), principal, trimmed)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
					"error": "authorization_error",
				})
				return
			}
			if allowed {
				c.Next()
				return
			}
		}

		core.RespondWithAppError(c, core.NewAppError(
			"INSUFFICIENT_ROLE",
			http.StatusForbidden,
			"Insufficient role privileges",
			fmt.Sprintf("Requires one of roles: %s", strings.Join(roles, ", ")),
		))
	}
}

// RequirePermission enforces that the authenticated Principal holds all of the specified permissions/scopes.
func (m *Middleware) RequirePermission(permissions ...string) gin.HandlerFunc {
	authorizer := m.authorizerOrDefault()

	return func(c *gin.Context) {
		principal, ok := PrincipalFromGin(c)
		if !ok {
			unauthorized(c)
			return
		}

		for _, perm := range permissions {
			trimmed := strings.TrimSpace(perm)
			if trimmed == "" {
				continue
			}
			allowed, err := authorizer.HasPermission(c, principal, trimmed)
			if err != nil {
				if errors.Is(err, ErrRealmMismatch) {
					core.RespondWithAppError(c, core.NewAppError(
						"REALM_MISMATCH",
						http.StatusForbidden,
						"Authenticated token realm does not match origin realm",
					))
					return
				}
				if errors.Is(err, ErrUnauthenticated) {
					if m != nil && m.Authenticator != nil {
						if refAuth, ok := m.Authenticator.(RefreshableAuthenticator); ok {
							refreshedPrincipal, refErr := refAuth.RefreshFromCookie(c)
							if errors.Is(refErr, ErrRealmMismatch) {
								core.RespondWithAppError(c, core.NewAppError(
									"REALM_MISMATCH",
									http.StatusForbidden,
									"Authenticated token realm does not match origin realm",
								))
								return
							}
							if refErr == nil && refreshedPrincipal.IsAuthenticated() {
								if !enforceOriginRealmMatch(c, refreshedPrincipal) {
									return
								}
								principal = refreshedPrincipal
								SetPrincipalInGin(c, principal)
								allowed, err = authorizer.HasPermission(c, principal, trimmed)
							}
						}
					}
					if err != nil {
						if errors.Is(err, ErrRealmMismatch) {
							core.RespondWithAppError(c, core.NewAppError(
								"REALM_MISMATCH",
								http.StatusForbidden,
								"Authenticated token realm does not match origin realm",
							))
							return
						}
						if errors.Is(err, ErrUnauthenticated) {
							unauthorized(c)
							return
						}
						c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
							"error": "authorization_error",
						})
						return
					}
				} else {
					c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
						"error": "authorization_error",
					})
					return
				}
			}
			if !allowed {
				msg := fmt.Sprintf("Missing required permission '%s'", trimmed)
				core.RespondWithAppError(c, core.NewAppError("INSUFFICIENT_PERMISSIONS", http.StatusForbidden, "Insufficient permissions", msg))
				return
			}
		}

		c.Next()
	}
}

func (m *Middleware) authenticateGin(c *gin.Context) (Principal, error) {
	if reqAuth, ok := m.Authenticator.(RequestAuthenticator); ok {
		return reqAuth.AuthenticateRequest(c)
	}

	credential := extractCredential(c)
	if credential == "" {
		return Principal{}, ErrUnauthenticated
	}
	return m.Authenticator.Authenticate(c.Request.Context(), credential)
}

func (m *Middleware) authorizerOrDefault() Authorizer {
	if m != nil && m.Authorizer != nil {
		return m.Authorizer
	}
	return DefaultAuthorizer{}
}

func extractCredential(c *gin.Context) string {
	if authHeader := strings.TrimSpace(c.GetHeader("Authorization")); strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		if token := strings.TrimSpace(authHeader[7:]); token != "" {
			return token
		}
	}
	if accessToken, err := c.Cookie(config.CookieAccessToken); err == nil && strings.TrimSpace(accessToken) != "" {
		return strings.TrimSpace(accessToken)
	}
	return ""
}

func unauthorized(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
		"error":   "unauthorized",
		"message": "authentication required",
	})
}
