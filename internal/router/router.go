package router

import (
	"context"

	"go-backend-template/internal/awsaccounts"
	"go-backend-template/internal/config"
	"go-backend-template/internal/core"
	"go-backend-template/internal/middleware"
	"go-backend-template/internal/security"
	"go-backend-template/internal/security/keycloak"
	"go-backend-template/internal/uiconfig"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

// Dependencies groups all handlers and middleware required to wire the HTTP router.
type Dependencies struct {
	Config         *config.Config
	RealmResolver  *security.RealmResolver
	AuthMiddleware *security.Middleware
	AuthHandler    keycloak.Handler
	ConfigHandler  uiconfig.Handler
	HealthHandler  core.HealthHandler
	AWSHandler     awsaccounts.Handler
}

// New builds and configures the Gin engine with global middleware and application routes.
func New(deps Dependencies) *gin.Engine {
	r := gin.New()

	if deps.Config != nil && !deps.Config.OtelSDKDisabled {
		r.Use(otelgin.Middleware(deps.Config.OtelServiceName))
	}
	r.Use(middleware.LoggingMiddleware())
	r.Use(middleware.RecoveryMiddleware())

	var dynamicCORS func(origin string) bool
	if deps.RealmResolver != nil {
		dynamicCORS = func(origin string) bool {
			return deps.RealmResolver.IsAllowedOrigin(context.Background(), origin)
		}
	}
	r.Use(middleware.CORSMiddleware(deps.Config, dynamicCORS))

	registerRoutes(r, deps)
	return r
}

func registerRoutes(r *gin.Engine, deps Dependencies) {
	var realmMiddleware gin.HandlerFunc
	if deps.RealmResolver != nil {
		realmMiddleware = deps.RealmResolver.Middleware()
	}
	withRealm := func(handlers ...gin.HandlerFunc) []gin.HandlerFunc {
		if realmMiddleware == nil {
			return handlers
		}
		chain := make([]gin.HandlerFunc, 0, len(handlers)+1)
		chain = append(chain, realmMiddleware)
		chain = append(chain, handlers...)
		return chain
	}

	// ── Public Routes (Unauthenticated) ──────────────────────────────────
	r.GET("/health", deps.HealthHandler.HealthCheck)
	r.GET("/api/config", withRealm(deps.AuthMiddleware.CheckAuth(), deps.ConfigHandler.GetConfig)...)

	// Keycloak OIDC / OAuth2 + PKCE S256 Authentication Flow
	// Callback endpoints bypass origin middleware because Keycloak redirects the browser directly;
	// Callback verifies the encrypted AuthState's FrontendOrigin & Realm instead.
	r.GET("/api/auth/callback", deps.AuthHandler.Callback)
	r.POST("/api/auth/callback", deps.AuthHandler.Callback)
	r.GET("/redirect", deps.AuthHandler.Callback)

	authGroup := r.Group("/api/auth")
	if realmMiddleware != nil {
		authGroup.Use(realmMiddleware)
	}
	{
		authGroup.GET("", deps.AuthHandler.Login)
		authGroup.GET("/", deps.AuthHandler.Login)
		authGroup.GET("/login", deps.AuthHandler.Login)
		authGroup.GET("/logout", deps.AuthHandler.Logout)
		authGroup.POST("/logout", deps.AuthHandler.Logout)
		authGroup.POST("/refresh", deps.AuthHandler.RefreshToken)
	}

	// ── Protected Routes (Authenticated + Authorized) ────────────────────
	protected := r.Group("/api")
	if realmMiddleware != nil {
		protected.Use(realmMiddleware)
	}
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
		if deps.AWSHandler != nil {
			aws := protected.Group("/aws")
			{
				aws.GET("/onboarding", deps.AuthMiddleware.RequirePermission("aws_account#manage"), deps.AWSHandler.GetOnboarding)
				aws.GET("/accounts", deps.AuthMiddleware.RequirePermission("aws_account#read"), deps.AWSHandler.ListAccounts)
				aws.POST("/connections", deps.AuthMiddleware.RequirePermission("aws_account#manage"), deps.AWSHandler.CreateConnection)
				aws.POST("/checks", deps.AuthMiddleware.RequirePermission("aws_account#manage"), deps.AWSHandler.Recheck)
				aws.DELETE("/connections/:id", deps.AuthMiddleware.RequirePermission("aws_account#manage"), deps.AWSHandler.DeleteConnection)
			}
		}
	}
}
