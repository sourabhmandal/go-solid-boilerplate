package router

import (
	"sambhav-support-chat/internal/config"
	"sambhav-support-chat/internal/core"
	"sambhav-support-chat/internal/middleware"
	"sambhav-support-chat/internal/security"
	"sambhav-support-chat/internal/security/keycloak"
	"sambhav-support-chat/internal/uiconfig"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

// Dependencies groups all handlers and middleware required to wire the HTTP router.
type Dependencies struct {
	Config         *config.Config
	AuthMiddleware *security.Middleware
	AuthHandler    keycloak.Handler
	ConfigHandler  uiconfig.Handler
	HealthHandler  core.HealthHandler
}

// New builds and configures the Gin engine with global middleware and application routes.
func New(deps Dependencies) *gin.Engine {
	r := gin.New()

	if deps.Config != nil && !deps.Config.OtelSDKDisabled {
		r.Use(otelgin.Middleware(deps.Config.OtelServiceName))
	}
	r.Use(middleware.LoggingMiddleware())
	r.Use(middleware.RecoveryMiddleware())
	r.Use(middleware.CORSMiddleware(deps.Config))

	registerRoutes(r, deps)
	return r
}

func registerRoutes(r *gin.Engine, deps Dependencies) {
	// ── Public Routes (Unauthenticated) ──────────────────────────────────
	r.GET("/health", deps.HealthHandler.HealthCheck)
	r.GET("/api/config", deps.AuthMiddleware.CheckAuth(), deps.ConfigHandler.GetConfig)

	// Keycloak OIDC / OAuth2 + PKCE S256 Authentication Flow
	authGroup := r.Group("/api/auth")
	{
		authGroup.GET("", deps.AuthHandler.Login)
		authGroup.GET("/", deps.AuthHandler.Login)
		authGroup.GET("/login", deps.AuthHandler.Login)
		authGroup.GET("/callback", deps.AuthHandler.Callback)
		authGroup.POST("/callback", deps.AuthHandler.Callback)
		authGroup.GET("/logout", deps.AuthHandler.Logout)
		authGroup.POST("/logout", deps.AuthHandler.Logout)
		authGroup.POST("/refresh", deps.AuthHandler.RefreshToken)
	}
	r.GET("/redirect", deps.AuthHandler.Callback)

	// ── Protected Routes (Authenticated + Authorized) ────────────────────
	protected := r.Group("/api")
	protected.Use(deps.AuthMiddleware.RequireAuth())
	{
		// Authenticated User Profile
		protected.GET("/auth/me", deps.AuthHandler.GetMe)
		protected.PUT("/auth/me", deps.AuthHandler.UpdateMe)

		// Keycloak User Management (guarded by Keycloak UMA permissions)
		users := protected.Group("/users")
		{
			users.GET("", deps.AuthMiddleware.RequirePermission("user#list"), deps.AuthHandler.ListUsers)
			users.GET("/:id", deps.AuthMiddleware.RequirePermission("user#read"), deps.AuthHandler.GetUserDetail)
			users.PUT("/:id", deps.AuthMiddleware.RequirePermission("user#update"), deps.AuthHandler.UpdateUser)
			users.PUT("/:id/role", deps.AuthMiddleware.RequirePermission("user#role:update"), deps.AuthHandler.UpdateUserRole)
			users.DELETE("/:id", deps.AuthMiddleware.RequirePermission("user#delete"), deps.AuthHandler.DeleteUser)
		}

		// Register your application domain routes below, using either:
		//   deps.AuthMiddleware.RequirePermission("resource#action")  // Keycloak UMA decision
		//   deps.AuthMiddleware.RequireRole("ADMIN")                  // Realm role check
	}
}
