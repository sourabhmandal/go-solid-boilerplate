package security

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go-backend-template/internal/config"
	"go-backend-template/internal/core"
	"go-backend-template/internal/repository"

	"github.com/gin-gonic/gin"
)

type realmContextKey struct{}
type originContextKey struct{}

const (
	// RealmGinKey is the key used to store the resolved Keycloak realm in gin.Context.
	RealmGinKey = "resolved_realm"
	// OriginGinKey is the key used to store the normalized frontend origin in gin.Context.
	OriginGinKey = "resolved_origin"

	defaultRealmCacheTTL       = 60 * time.Second
	defaultStaleRetryCooldown  = 5 * time.Second
)

// RealmOriginStore provides read-only access to active origin-to-realm mappings in PostgreSQL.
type RealmOriginStore interface {
	ListActiveRealmOrigins(ctx context.Context) ([]*repository.ListActiveRealmOriginsRow, error)
}

// ContextWithRealm returns a derived context carrying the origin-resolved Keycloak realm.
func ContextWithRealm(ctx context.Context, realm string) context.Context {
	return context.WithValue(ctx, realmContextKey{}, strings.TrimSpace(realm))
}

// RealmFromContext extracts the origin-resolved Keycloak realm from a standard Go context or Gin context.
func RealmFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	if r, ok := ctx.Value(realmContextKey{}).(string); ok && strings.TrimSpace(r) != "" {
		return strings.TrimSpace(r), true
	}
	if gc, ok := ctx.(*gin.Context); ok {
		if gc.Request != nil {
			if r, ok := gc.Request.Context().Value(realmContextKey{}).(string); ok && strings.TrimSpace(r) != "" {
				return strings.TrimSpace(r), true
			}
		}
		if val, exists := gc.Get(RealmGinKey); exists {
			if r, ok := val.(string); ok && strings.TrimSpace(r) != "" {
				return strings.TrimSpace(r), true
			}
		}
	}
	return "", false
}

// ContextWithOrigin returns a derived context carrying the normalized caller frontend origin.
func ContextWithOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, originContextKey{}, strings.TrimSpace(origin))
}

// OriginFromContext extracts the normalized caller frontend origin from a standard Go context or Gin context.
func OriginFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	if o, ok := ctx.Value(originContextKey{}).(string); ok && strings.TrimSpace(o) != "" {
		return strings.TrimSpace(o), true
	}
	if gc, ok := ctx.(*gin.Context); ok {
		if gc.Request != nil {
			if o, ok := gc.Request.Context().Value(originContextKey{}).(string); ok && strings.TrimSpace(o) != "" {
				return strings.TrimSpace(o), true
			}
		}
		if val, exists := gc.Get(OriginGinKey); exists {
			if o, ok := val.(string); ok && strings.TrimSpace(o) != "" {
				return strings.TrimSpace(o), true
			}
		}
	}
	return "", false
}

// SetResolvedRealmInGin stores the normalized frontend origin and resolved Keycloak realm in both Gin and http.Request contexts.
func SetResolvedRealmInGin(c *gin.Context, origin, realm string) {
	if c == nil {
		return
	}
	trimmedOrigin := strings.TrimSpace(origin)
	trimmedRealm := strings.TrimSpace(realm)
	if trimmedOrigin != "" {
		c.Set(OriginGinKey, trimmedOrigin)
	}
	if trimmedRealm != "" {
		c.Set(RealmGinKey, trimmedRealm)
	}
	if c.Request != nil {
		ctx := c.Request.Context()
		if trimmedOrigin != "" {
			ctx = ContextWithOrigin(ctx, trimmedOrigin)
		}
		if trimmedRealm != "" {
			ctx = ContextWithRealm(ctx, trimmedRealm)
		}
		c.Request = c.Request.WithContext(ctx)
	}
}

// NormalizeOrigin extracts and normalizes an HTTP(S) origin ("scheme://host[:port]") from an Origin, Referer, or absolute URL.
// Default ports (:80 for http, :443 for https) and path/query/fragment components are stripped, and scheme/host are lowercased.
func NormalizeOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "null") {
		return "", false
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed == nil {
		return "", false
	}

	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if parsed.User != nil {
		return "", false
	}

	hostname := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if hostname == "" {
		return "", false
	}
	if strings.Contains(hostname, ":") {
		hostname = "[" + hostname + "]"
	}

	port := strings.TrimSpace(parsed.Port())
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return fmt.Sprintf("%s://%s:%s", scheme, hostname, port), true
	}
	return fmt.Sprintf("%s://%s", scheme, hostname), true
}

// RealmResolver caches active origin-to-realm mappings from PostgreSQL and resolves incoming HTTP requests to Keycloak realms.
type RealmResolver struct {
	store RealmOriginStore
	cfg   *config.Config
	ttl   time.Duration

	mu          sync.RWMutex
	refreshMu   sync.Mutex
	snapshot    map[string]string
	hasSnapshot bool
	expiresAt   time.Time
}

// NewRealmResolver creates a RealmResolver backed by the read-only realm_origins table with a TTL snapshot cache.
func NewRealmResolver(store RealmOriginStore, cfg *config.Config, ttl time.Duration) *RealmResolver {
	if ttl <= 0 {
		ttl = defaultRealmCacheTTL
	}
	return &RealmResolver{
		store: store,
		cfg:   cfg,
		ttl:   ttl,
	}
}

func (r *RealmResolver) loadSnapshot(ctx context.Context) (map[string]string, error) {
	if r == nil || r.store == nil {
		return nil, fmt.Errorf("realm origin store is not configured")
	}

	now := time.Now()
	r.mu.RLock()
	if r.hasSnapshot && now.Before(r.expiresAt) {
		snap := r.snapshot
		r.mu.RUnlock()
		return snap, nil
	}
	r.mu.RUnlock()

	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()

	now = time.Now()
	r.mu.RLock()
	if r.hasSnapshot && now.Before(r.expiresAt) {
		snap := r.snapshot
		r.mu.RUnlock()
		return snap, nil
	}
	staleSnap := r.snapshot
	hadSnapshot := r.hasSnapshot
	r.mu.RUnlock()

	queryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	rows, err := r.store.ListActiveRealmOrigins(queryCtx)
	if err != nil {
		if hadSnapshot {
			retryCooldown := defaultStaleRetryCooldown
			if r.ttl > 0 && r.ttl < retryCooldown {
				retryCooldown = r.ttl
			}
			r.mu.Lock()
			r.expiresAt = time.Now().Add(retryCooldown)
			r.mu.Unlock()
			slog.Warn("failed to refresh realm_origins cache; serving last known snapshot", "error", err)
			return staleSnap, nil
		}
		return nil, err
	}

	next := make(map[string]string, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		normOrigin, ok := NormalizeOrigin(row.Origin)
		realm := strings.TrimSpace(row.Realm)
		if !ok || realm == "" {
			continue
		}
		if existingRealm, exists := next[normOrigin]; exists && existingRealm != realm {
			slog.Warn("conflicting normalized origin in realm_origins; keeping first entry",
				"origin", normOrigin,
				"kept_realm", existingRealm,
				"ignored_realm", realm,
			)
			continue
		}
		next[normOrigin] = realm
	}

	r.mu.Lock()
	r.snapshot = next
	r.hasSnapshot = true
	r.expiresAt = time.Now().Add(r.ttl)
	r.mu.Unlock()

	return next, nil
}

// ResolveOrigin normalizes rawOrigin and looks up its mapped Keycloak realm in the cached realm_origins snapshot.
func (r *RealmResolver) ResolveOrigin(ctx context.Context, rawOrigin string) (string, string, bool, error) {
	normOrigin, ok := NormalizeOrigin(rawOrigin)
	if !ok {
		return "", "", false, nil
	}
	snap, err := r.loadSnapshot(ctx)
	if err != nil {
		return normOrigin, "", false, err
	}
	realm, exists := snap[normOrigin]
	if !exists || strings.TrimSpace(realm) == "" {
		return normOrigin, "", false, nil
	}
	return normOrigin, realm, true, nil
}

// IsAllowedOrigin reports whether rawOrigin is an active origin in realm_origins whose realm has configured service account credentials.
func (r *RealmResolver) IsAllowedOrigin(ctx context.Context, rawOrigin string) bool {
	if r == nil {
		return false
	}
	_, realm, ok, err := r.ResolveOrigin(ctx, rawOrigin)
	if err != nil || !ok {
		return false
	}
	if r.cfg != nil {
		if _, hasSA := r.cfg.GetServiceAccount(realm); !hasSA {
			return false
		}
	}
	return true
}

// Middleware enforces origin-strict realm resolution for browser calls while allowing non-browser clients
// (no Origin/Referer header) to fall back to verified Bearer JWT realm resolution.
func (r *RealmResolver) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if r == nil || c == nil || c.Request == nil {
			c.Next()
			return
		}

		rawHeaderOrigin := strings.TrimSpace(c.GetHeader("Origin"))
		rawReferer := strings.TrimSpace(c.GetHeader("Referer"))

		var candidateRaw string
		hasBrowserOriginSignal := false
		if rawHeaderOrigin != "" {
			candidateRaw = rawHeaderOrigin
			hasBrowserOriginSignal = true
		} else if rawReferer != "" {
			candidateRaw = rawReferer
			hasBrowserOriginSignal = true
		}

		isLoginPath := isAuthLoginPath(c.Request.URL.Path)
		var redirectOrigin string
		var hasAbsoluteRedirectOrigin bool
		if isLoginPath {
			if rawRedirectURI := strings.TrimSpace(c.Query("redirect_uri")); rawRedirectURI != "" {
				if strings.Contains(rawRedirectURI, "://") {
					if normRedir, ok := NormalizeOrigin(rawRedirectURI); ok {
						redirectOrigin = normRedir
						hasAbsoluteRedirectOrigin = true
					} else {
						core.RespondWithAppError(c, core.NewAppError(
							"ORIGIN_NOT_ALLOWED",
							http.StatusForbidden,
							"Origin is not authorized",
							"Invalid redirect_uri origin",
						))
						return
					}
				}
			}
		}

		if hasBrowserOriginSignal {
			normHeaderOrigin, validHeaderOrigin := NormalizeOrigin(candidateRaw)
			if !validHeaderOrigin {
				core.RespondWithAppError(c, core.NewAppError(
					"ORIGIN_NOT_ALLOWED",
					http.StatusForbidden,
					"Origin is not authorized",
				))
				return
			}
			if hasAbsoluteRedirectOrigin && !strings.EqualFold(normHeaderOrigin, redirectOrigin) {
				core.RespondWithAppError(c, core.NewAppError(
					"ORIGIN_MISMATCH",
					http.StatusForbidden,
					"Request origin does not match redirect_uri origin",
				))
				return
			}
			r.resolveAndInjectOrAbort(c, normHeaderOrigin)
			return
		}

		if hasAbsoluteRedirectOrigin {
			r.resolveAndInjectOrAbort(c, redirectOrigin)
			return
		}

		// Non-browser client (no Origin, Referer, or absolute login redirect_uri):
		// allow request to proceed so verified Bearer JWT iss realm fallback can authenticate.
		c.Next()
	}
}

func (r *RealmResolver) resolveAndInjectOrAbort(c *gin.Context, normalizedOrigin string) {
	_, realm, ok, err := r.ResolveOrigin(c.Request.Context(), normalizedOrigin)
	if err != nil {
		core.RespondWithAppError(c, core.NewServiceUnavailableError(
			"Realm resolution temporarily unavailable",
			err.Error(),
		))
		return
	}
	if !ok {
		core.RespondWithAppError(c, core.NewAppError(
			"ORIGIN_NOT_ALLOWED",
			http.StatusForbidden,
			"Origin is not mapped to an active realm",
		))
		return
	}
	if r.cfg != nil {
		if _, hasSA := r.cfg.GetServiceAccount(realm); !hasSA {
			core.RespondWithAppError(c, core.NewAppError(
				"REALM_SERVICE_ACCOUNT_NOT_CONFIGURED",
				http.StatusForbidden,
				"Service account credentials are not configured for the resolved realm",
			))
			return
		}
	}

	SetResolvedRealmInGin(c, normalizedOrigin, realm)
	c.Next()
}

func isAuthLoginPath(path string) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(path), "/")
	return trimmed == "/api/auth" || trimmed == "/api/auth/login"
}
