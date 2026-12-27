package middleware

import (
	"strings"

	"go-backend-template/internal/config"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// CORSMiddleware configures Cross-Origin Resource Sharing with strict per-environment origin allowlists
// and optional dynamic origin validation (such as active origins in realm_origins).
func CORSMiddleware(cfg *config.Config, dynamicOriginAllowed ...func(origin string) bool) gin.HandlerFunc {
	corsConfig := cors.DefaultConfig()

	seen := make(map[string]struct{})
	var allowedOrigins []string
	addOrigin := func(origin string) {
		trimmed := strings.TrimRight(strings.TrimSpace(origin), "/")
		if trimmed == "" {
			return
		}
		lower := strings.ToLower(trimmed)
		if _, exists := seen[lower]; !exists {
			seen[lower] = struct{}{}
			allowedOrigins = append(allowedOrigins, trimmed)
		}
	}

	if cfg != nil {
		addOrigin(cfg.FrontendBaseURL)
		for _, extra := range cfg.CORSAllowedOrigins {
			addOrigin(extra)
		}
		if strings.EqualFold(cfg.Environment, "dev") || strings.EqualFold(cfg.Environment, "local") {
			addOrigin("http://localhost:3000")
		}
	}

	var dynamicFn func(origin string) bool
	if len(dynamicOriginAllowed) > 0 {
		dynamicFn = dynamicOriginAllowed[0]
	}

	if dynamicFn != nil {
		corsConfig.AllowOriginFunc = func(origin string) bool {
			normalized := strings.ToLower(strings.TrimRight(strings.TrimSpace(origin), "/"))
			if normalized == "" {
				return false
			}
			if _, ok := seen[normalized]; ok {
				return true
			}
			return dynamicFn(origin)
		}
	} else {
		corsConfig.AllowOrigins = allowedOrigins
	}
	corsConfig.AllowCredentials = true
	corsConfig.AllowHeaders = []string{
		"Content-Type",
		"Authorization",
		"X-Requested-With",
		"X-Request-ID",
		"Accept",
		"Origin",
	}
	corsConfig.ExposeHeaders = []string{
		"X-Request-ID",
	}
	corsConfig.AllowMethods = []string{
		"GET",
		"POST",
		"PUT",
		"PATCH",
		"DELETE",
		"OPTIONS",
	}

	return cors.New(corsConfig)
}
