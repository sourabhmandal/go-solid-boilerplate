package middleware

import (
	"strings"

	"sambhav-support-chat/internal/config"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// CORSMiddleware configures Cross-Origin Resource Sharing with strict per-environment origin allowlists.
func CORSMiddleware(cfg *config.Config) gin.HandlerFunc {
	corsConfig := cors.DefaultConfig()

	seen := make(map[string]struct{})
	var allowedOrigins []string
	addOrigin := func(origin string) {
		trimmed := strings.TrimRight(strings.TrimSpace(origin), "/")
		if trimmed == "" {
			return
		}
		if _, exists := seen[trimmed]; !exists {
			seen[trimmed] = struct{}{}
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

	corsConfig.AllowOrigins = allowedOrigins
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
