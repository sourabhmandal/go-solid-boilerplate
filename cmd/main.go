package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go-backend-template/internal/awsaccounts"
	"go-backend-template/internal/config"
	"go-backend-template/internal/core"
	"go-backend-template/internal/repository"
	"go-backend-template/internal/router"
	"go-backend-template/internal/security"
	"go-backend-template/internal/security/keycloak"
	"go-backend-template/internal/uiconfig"
	"go-backend-template/pkg/database"
	"go-backend-template/pkg/telemetry"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/gin-gonic/gin"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func parseArgs() (env string, isMigrate bool, syncServiceAccounts bool) {
	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	migrateFlag := fs.Bool("migrate", false, "run database migrations and exit")
	serviceAccountFlag := fs.Bool("service-account", false, "fetch and save realm service account credentials to service-accounts.json")
	serviceAccountsFlag := fs.Bool("service-accounts", false, "fetch and save realm service account credentials to service-accounts.json")
	envFlag := fs.String("env", "", "environment (local, dev, or prod, default: prod)")

	// Reorder flags before positional args so both `./app prod -migrate` and `./app -migrate prod` work.
	var flagArgs, posArgs []string
	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]
		if strings.HasPrefix(arg, "-") {
			flagArgs = append(flagArgs, arg)
			if (arg == "-env" || arg == "--env") && i+1 < len(os.Args) {
				i++
				flagArgs = append(flagArgs, os.Args[i])
			}
		} else {
			posArgs = append(posArgs, arg)
		}
	}
	_ = fs.Parse(flagArgs)

	env = *envFlag
	if env == "" && len(posArgs) > 0 {
		env = posArgs[0]
	}
	if env == "" {
		env = "prod"
	}
	env = strings.ToLower(strings.TrimSpace(env))
	if env == "development" {
		env = "dev"
	} else if env == "production" {
		env = "prod"
	}
	return env, *migrateFlag, *serviceAccountFlag || *serviceAccountsFlag
}

func main() {
	env, isMigrate, syncServiceAccounts := parseArgs()
	cfg := config.LoadConfig(env)

	if isMigrate {
		migrateDatabase(cfg)
		return
	}

	poolCfg, err := cfg.ParseDBPoolConfig()
	if err != nil {
		log.Fatalf("Invalid database pool configuration: %v", err)
	}

	if syncServiceAccounts || (len(cfg.ServiceAccounts) == 0 && cfg.KeycloakAdminUsername != "" && cfg.KeycloakAdminPassword != "") {
		if err := config.FetchAndSaveServiceAccounts(context.Background(), cfg); err != nil {
			log.Fatalf("Failed to fetch and save Keycloak service accounts: %v", err)
		}
	}

	if cfg.Environment == "prod" {
		gin.SetMode(gin.ReleaseMode)
	}

	shutdownTracer, err := telemetry.InitTracer(context.Background(), cfg)
	if err != nil {
		log.Fatalf("Failed to initialize OpenTelemetry tracer: %v", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownTracer(shutdownCtx); err != nil {
			log.Printf("Error shutting down OpenTelemetry tracer: %v", err)
		}
	}()

	dbInst, pool := database.NewDatabasePg(cfg.DatabaseURL, database.PoolConfig{
		MaxConns:        poolCfg.MaxConns,
		MinConns:        poolCfg.MinConns,
		MaxConnIdleTime: poolCfg.MaxConnIdleTime,
		MaxConnLifetime: poolCfg.MaxConnLifetime,
	})
	defer dbInst.Close()

	// sqlc type-safe query repository (inject into your domain services)
	queries := repository.New(pool)

	awsOnboardingCfg, err := cfg.ParseAWSOnboardingConfig()
	if err != nil {
		log.Fatalf("Invalid AWS onboarding configuration: %v", err)
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(context.Background())
	if err != nil || awsCfg.Region == "" {
		log.Fatalf("Failed to load AWS SDK config (region required): %v", err)
	}
	awsStore := awsaccounts.NewPgStore(pool)
	awsService := awsaccounts.NewService(awsStore, awsaccounts.NewChecker(awsStore, awsaccounts.NewSDKAssumer(awsCfg)), awsOnboardingCfg)
	awsHandler := awsaccounts.NewHandler(awsService)

	realmResolver := security.NewRealmResolver(queries, cfg, 60*time.Second)
	keycloakProvider := keycloak.NewProvider(cfg, keycloak.WithRealmResolver(realmResolver))
	authHandler := keycloak.NewHandler(cfg, keycloakProvider)
	authMiddleware := security.NewMiddleware(keycloakProvider, keycloakProvider)

	configRegistry := uiconfig.NewRegistry(uiconfig.WithAuthorizer(keycloakProvider))
	configHandler := uiconfig.NewHandler(configRegistry)
	healthHandler := core.NewHealthHandler(cfg.AppVersion, dbInst)

	engine := router.New(router.Dependencies{
		Config:         cfg,
		RealmResolver:  realmResolver,
		AuthMiddleware: authMiddleware,
		AuthHandler:    authHandler,
		ConfigHandler:  configHandler,
		HealthHandler:  healthHandler,
		AWSHandler:     awsHandler,
	})

	server := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.ServerPort),
		Handler:      engine,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	done := make(chan struct{}, 1)
	go gracefulShutdown(done, server, dbInst, shutdownTracer)

	log.Printf("Server listening on :%d in %s mode", cfg.ServerPort, cfg.Environment)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("HTTP server error: %v", err)
	}

	<-done
	log.Println("Server gracefully stopped")
}

func gracefulShutdown(done chan struct{}, server *http.Server, db database.Database, shutdownTracer func(context.Context) error) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-ctx.Done()
	log.Println("Shutting down server gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("Server shutdown error: %v", err)
	}

	if shutdownTracer != nil {
		if err := shutdownTracer(shutdownCtx); err != nil {
			log.Printf("Tracer shutdown error: %v", err)
		}
	}

	if err := db.Close(); err != nil {
		log.Printf("Database close error: %v", err)
	}

	close(done)
}

func migrateDatabase(cfg *config.Config) {
	connStr := cfg.DatabaseURL
	if strings.HasPrefix(connStr, "postgres://") {
		connStr = strings.Replace(connStr, "postgres://", "pgx5://", 1)
	} else if strings.HasPrefix(connStr, "postgresql://") {
		connStr = strings.Replace(connStr, "postgresql://", "pgx5://", 1)
	}

	// Disable prepared statements for PgBouncer transaction pooling compatibility
	if strings.Contains(connStr, "?") {
		connStr += "&statement_cache_capacity=0&default_query_exec_mode=exec"
	} else {
		connStr += "?statement_cache_capacity=0&default_query_exec_mode=exec"
	}

	m, err := migrate.New("file://pkg/schema/migrations", connStr)
	if err != nil {
		log.Fatalf("Failed to create migrate instance: %v", err)
	}
	defer func() {
		_, _ = m.Close()
	}()

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		log.Fatalf("Failed to apply migrations: %v", err)
	}

	log.Println("Database migrations applied successfully")
}
