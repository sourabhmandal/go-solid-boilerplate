package config

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"golang.org/x/net/publicsuffix"
)

// DBPoolConfig holds validated PostgreSQL connection pool limits.
type DBPoolConfig struct {
	MaxConns        int32
	MinConns        int32
	MaxConnIdleTime time.Duration
	MaxConnLifetime time.Duration
}

// AWSOnboardingConfig holds validated AWS onboarding environment settings.
type AWSOnboardingConfig struct {
	ScannerPrincipalARN string
	TemplateURL         string
}

var awsPrincipalARNPattern = regexp.MustCompile(`^arn:aws:iam::[0-9]{12}:(role|user)/.+$`)

// Config holds all runtime configuration loaded from environment variables and .env files.
type Config struct {
	Environment              string
	ServerPort               int
	DatabaseURL              string
	DBPoolMaxConns           string
	DBPoolMinConns           string
	DBPoolMaxConnIdleTime    string
	DBPoolMaxConnLifetime    string
	FrontendBaseURL          string
	BackendBaseURL           string
	CORSAllowedOrigins       []string
	CookieSecure             bool
	AppVersion               string
	KeycloakBaseURL          string
	KeycloakAuthnClientID    string
	KeycloakAuthzClientID    string
	KeycloakAdminUsername    string
	KeycloakAdminPassword    string
	ServiceAccounts          map[string]ServiceAccountCredential
	SessionSecretKey         string
	OtelServiceName          string
	OtelSDKDisabled          bool
	OtelExporterOTLPEndpoint string
	AWSScannerPrincipalARN   string
	AWSOnboardingTemplateURL string
}

// Version can be injected at build time via -ldflags="-X 'go-backend-template/internal/config.Version=x.y.z'".
var Version = ""

func getAppVersion() string {
	if Version != "" {
		return Version
	}
	return strings.TrimSpace(os.Getenv("APP_VERSION"))
}

func getEnv(key, defaultVal string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return defaultVal
}

func getEnvBool(key string, defaultVal bool) bool {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		lower := strings.ToLower(strings.TrimSpace(val))
		return lower == "true" || lower == "1" || lower == "yes"
	}
	return defaultVal
}

func parseCSVEnv(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimRight(strings.TrimSpace(p), "/"); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// LoadConfig loads configuration from .env, optional AWS Secrets Manager (when AWS_SECRET_NAME is set),
// optional .env.<env> override, and process environment variables.
func LoadConfig(envOverride ...string) *Config {
	targetEnv := "prod"

	if len(envOverride) > 0 && strings.TrimSpace(envOverride[0]) != "" {
		targetEnv = strings.ToLower(strings.TrimSpace(envOverride[0]))
	} else if val, ok := os.LookupEnv("ENVIRONMENT"); ok && strings.TrimSpace(val) != "" {
		targetEnv = strings.ToLower(strings.TrimSpace(val))
	}

	if targetEnv == "development" {
		targetEnv = "dev"
	} else if targetEnv == "production" {
		targetEnv = "prod"
	}

	if err := godotenv.Load(".env"); err == nil {
		log.Println("Loaded base .env file")
	}

	if strings.TrimSpace(os.Getenv("AWS_SECRET_NAME")) != "" {
		if err := FetchAndSaveSecrets(targetEnv); err != nil {
			log.Printf("AWS Secrets Manager notice: %v", err)
		}
	}

	envFile := fmt.Sprintf(".env.%s", targetEnv)
	if _, err := os.Stat(envFile); err == nil {
		if err := godotenv.Overload(envFile); err == nil {
			log.Printf("Loaded environment config from %s", envFile)
		} else {
			log.Printf("Warning: failed to load %s: %v", envFile, err)
		}
	} else {
		log.Printf("No specific %s found; using .env/system environment", envFile)
	}

	_ = os.Setenv("ENVIRONMENT", targetEnv)
	env := targetEnv

	serverPort := getEnvInt("SERVER_PORT", 8000)

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbHost := os.Getenv("DB_HOST")
		dbPort := getEnvInt("DB_PORT", 5432)
		dbUser := os.Getenv("DB_USER")
		dbPassword := os.Getenv("DB_PASSWORD")
		dbDatabase := os.Getenv("DB_DATABASE")
		dbSchema := os.Getenv("DB_SCHEMA")

		defaultSSLMode := "require"
		if env == "local" || env == "test" {
			defaultSSLMode = "disable"
		}
		dbSSLMode := getEnv("DB_SSLMODE", defaultSSLMode)

		dbQuery := url.Values{}
		dbQuery.Set("sslmode", dbSSLMode)
		if dbSchema != "" {
			dbQuery.Set("search_path", dbSchema)
		}
		dbURL = (&url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword(dbUser, dbPassword),
			Host:     fmt.Sprintf("%s:%d", dbHost, dbPort),
			Path:     "/" + dbDatabase,
			RawQuery: dbQuery.Encode(),
		}).String()
	}

	cookieSecureDefault := !(env == "dev" || env == "test" || env == "local")
	cookieSecure := getEnvBool("COOKIE_SECURE", cookieSecureDefault)

	otelServiceName := getEnv("OTEL_SERVICE_NAME", "go-backend-template")
	otelSDKDisabled := getEnvBool("OTEL_SDK_DISABLED", true)
	otelExporterOTLPEndpoint := strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))

	awsScannerPrincipalARN := getEnv("AWS_SCANNER_PRINCIPAL_ARN", "")
	awsOnboardingTemplateURL := getEnv("AWS_ONBOARDING_TEMPLATE_URL", "")

	frontendBaseURL := NormalizeURL(os.Getenv("FRONTEND_BASE_URL"))
	backendBaseURL := NormalizeURL(os.Getenv("BACKEND_BASE_URL"))
	corsAllowedOrigins := parseCSVEnv("CORS_ALLOWED_ORIGINS")

	keycloakBaseURL := NormalizeKeycloakBaseURL(os.Getenv("KEYCLOAK_BASE_URL"))
	keycloakAuthnClientID := strings.TrimSpace(os.Getenv("KEYCLOAK_AUTHN_CLIENT_ID"))
	keycloakAuthzClientID := strings.TrimSpace(os.Getenv("KEYCLOAK_AUTHZ_CLIENT_ID"))
	keycloakAdminUsername := strings.TrimSpace(os.Getenv("KEYCLOAK_ADMIN_USERNAME"))
	keycloakAdminPassword := strings.TrimSpace(os.Getenv("KEYCLOAK_ADMIN_PASSWORD"))
	sessionSecretKey := os.Getenv("SESSION_SECRET_KEY")

	serviceAccounts, _ := LoadServiceAccounts()
	if serviceAccounts == nil {
		serviceAccounts = make(map[string]ServiceAccountCredential)
	}

	return &Config{
		Environment:              env,
		ServerPort:               serverPort,
		DatabaseURL:              dbURL,
		DBPoolMaxConns:           strings.TrimSpace(os.Getenv("DB_POOL_MAX_CONNS")),
		DBPoolMinConns:           strings.TrimSpace(os.Getenv("DB_POOL_MIN_CONNS")),
		DBPoolMaxConnIdleTime:    strings.TrimSpace(os.Getenv("DB_POOL_MAX_CONN_IDLE_TIME")),
		DBPoolMaxConnLifetime:    strings.TrimSpace(os.Getenv("DB_POOL_MAX_CONN_LIFETIME")),
		FrontendBaseURL:          frontendBaseURL,
		BackendBaseURL:           backendBaseURL,
		CORSAllowedOrigins:       corsAllowedOrigins,
		CookieSecure:             cookieSecure,
		AppVersion:               getAppVersion(),
		KeycloakBaseURL:          keycloakBaseURL,
		KeycloakAuthnClientID:    keycloakAuthnClientID,
		KeycloakAuthzClientID:    keycloakAuthzClientID,
		KeycloakAdminUsername:    keycloakAdminUsername,
		KeycloakAdminPassword:    keycloakAdminPassword,
		ServiceAccounts:          serviceAccounts,
		SessionSecretKey:         sessionSecretKey,
		OtelServiceName:          otelServiceName,
		OtelSDKDisabled:          otelSDKDisabled,
		OtelExporterOTLPEndpoint: otelExporterOTLPEndpoint,
		AWSScannerPrincipalARN:   awsScannerPrincipalARN,
		AWSOnboardingTemplateURL: awsOnboardingTemplateURL,
	}
}

// CookieDomain computes the shared parent domain between FrontendBaseURL and BackendBaseURL
// (returning empty string for localhost/127.0.0.1 so host-only cookies work locally).
func (c *Config) CookieDomain() string {
	if c == nil {
		return ""
	}
	return c.CookieDomainForFrontend(c.FrontendBaseURL)
}

// CookieDomainForFrontend computes the shared parent domain between frontendURL and BackendBaseURL
// (returning empty string when domains do not share a registrable eTLD+1 parent domain or either host is localhost/IP).
func (c *Config) CookieDomainForFrontend(frontendURL string) string {
	if c == nil {
		return ""
	}
	frontURL, err1 := url.Parse(strings.TrimSpace(frontendURL))
	backURL, err2 := url.Parse(strings.TrimSpace(c.BackendBaseURL))
	if err1 != nil || err2 != nil {
		return ""
	}
	frontHost := strings.TrimSuffix(strings.ToLower(frontURL.Hostname()), ".")
	backHost := strings.TrimSuffix(strings.ToLower(backURL.Hostname()), ".")
	if frontHost == "" || backHost == "" {
		return ""
	}

	if isLocalhostHost(frontHost) || isLocalhostHost(backHost) ||
		net.ParseIP(frontHost) != nil || net.ParseIP(backHost) != nil {
		return ""
	}

	frontETLD1, errFront := publicsuffix.EffectiveTLDPlusOne(frontHost)
	backETLD1, errBack := publicsuffix.EffectiveTLDPlusOne(backHost)
	if errFront != nil || errBack != nil || frontETLD1 == "" || !strings.EqualFold(frontETLD1, backETLD1) {
		return ""
	}

	frontParts := strings.Split(frontHost, ".")
	backParts := strings.Split(backHost, ".")
	etldParts := strings.Split(frontETLD1, ".")

	i := len(frontParts) - 1
	j := len(backParts) - 1
	commonParts := []string{}
	for i >= 0 && j >= 0 {
		if frontParts[i] == backParts[j] {
			commonParts = append([]string{frontParts[i]}, commonParts...)
		} else {
			break
		}
		i--
		j--
	}

	if len(commonParts) >= len(etldParts) {
		return "." + strings.Join(commonParts, ".")
	}

	return ""
}

// CookiePolicyForOrigin determines the cookie Domain and SameSite attributes for a caller's frontendOrigin.
// When frontendOrigin and BackendBaseURL are separate root domains and CookieSecure is enabled,
// host-only Domain="" and SameSite=None are returned so cross-origin credentialed API requests succeed.
func (c *Config) CookiePolicyForOrigin(frontendOrigin string) (string, http.SameSite) {
	if c == nil {
		return "", http.SameSiteLaxMode
	}
	targetFrontend := strings.TrimSpace(frontendOrigin)
	if targetFrontend == "" {
		targetFrontend = strings.TrimSpace(c.FrontendBaseURL)
	}
	sharedDomain := c.CookieDomainForFrontend(targetFrontend)
	if sharedDomain != "" {
		return sharedDomain, http.SameSiteLaxMode
	}

	frontURL, err1 := url.Parse(targetFrontend)
	backURL, err2 := url.Parse(strings.TrimSpace(c.BackendBaseURL))
	if err1 == nil && err2 == nil {
		frontHost := strings.ToLower(frontURL.Hostname())
		backHost := strings.ToLower(backURL.Hostname())
		if frontHost != "" && backHost != "" &&
			frontHost != backHost &&
			!(isLocalhostHost(frontHost) && isLocalhostHost(backHost)) &&
			c.CookieSecure {
			return "", http.SameSiteNoneMode
		}
	}

	return "", http.SameSiteLaxMode
}

func isLocalhostHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// ParseDBPoolConfig parses and validates required DB_POOL_* environment settings without defaults.
func (c *Config) ParseDBPoolConfig() (DBPoolConfig, error) {
	if c.DBPoolMaxConns == "" {
		return DBPoolConfig{}, fmt.Errorf("DB_POOL_MAX_CONNS is required")
	}
	maxConns, err := strconv.ParseInt(c.DBPoolMaxConns, 10, 32)
	if err != nil || maxConns <= 0 {
		return DBPoolConfig{}, fmt.Errorf("DB_POOL_MAX_CONNS must be a positive integer, got %q", c.DBPoolMaxConns)
	}

	if c.DBPoolMinConns == "" {
		return DBPoolConfig{}, fmt.Errorf("DB_POOL_MIN_CONNS is required")
	}
	minConns, err := strconv.ParseInt(c.DBPoolMinConns, 10, 32)
	if err != nil || minConns < 0 {
		return DBPoolConfig{}, fmt.Errorf("DB_POOL_MIN_CONNS must be a non-negative integer, got %q", c.DBPoolMinConns)
	}
	if minConns > maxConns {
		return DBPoolConfig{}, fmt.Errorf("DB_POOL_MIN_CONNS (%d) cannot exceed DB_POOL_MAX_CONNS (%d)", minConns, maxConns)
	}

	if c.DBPoolMaxConnIdleTime == "" {
		return DBPoolConfig{}, fmt.Errorf("DB_POOL_MAX_CONN_IDLE_TIME is required")
	}
	maxConnIdleTime, err := time.ParseDuration(c.DBPoolMaxConnIdleTime)
	if err != nil || maxConnIdleTime <= 0 {
		return DBPoolConfig{}, fmt.Errorf("DB_POOL_MAX_CONN_IDLE_TIME must be a positive duration (e.g. 5m), got %q", c.DBPoolMaxConnIdleTime)
	}

	if c.DBPoolMaxConnLifetime == "" {
		return DBPoolConfig{}, fmt.Errorf("DB_POOL_MAX_CONN_LIFETIME is required")
	}
	maxConnLifetime, err := time.ParseDuration(c.DBPoolMaxConnLifetime)
	if err != nil || maxConnLifetime <= 0 {
		return DBPoolConfig{}, fmt.Errorf("DB_POOL_MAX_CONN_LIFETIME must be a positive duration (e.g. 30m), got %q", c.DBPoolMaxConnLifetime)
	}

	return DBPoolConfig{
		MaxConns:        int32(maxConns),
		MinConns:        int32(minConns),
		MaxConnIdleTime: maxConnIdleTime,
		MaxConnLifetime: maxConnLifetime,
	}, nil
}

// ParseAWSOnboardingConfig parses and validates required AWS onboarding environment settings without defaults.
func (c *Config) ParseAWSOnboardingConfig() (AWSOnboardingConfig, error) {
	if c == nil {
		return AWSOnboardingConfig{}, fmt.Errorf("AWS_SCANNER_PRINCIPAL_ARN is required")
	}

	scannerPrincipalARN := strings.TrimSpace(c.AWSScannerPrincipalARN)
	if scannerPrincipalARN == "" {
		return AWSOnboardingConfig{}, fmt.Errorf("AWS_SCANNER_PRINCIPAL_ARN is required")
	}
	if !awsPrincipalARNPattern.MatchString(scannerPrincipalARN) {
		return AWSOnboardingConfig{}, fmt.Errorf("AWS_SCANNER_PRINCIPAL_ARN must match arn:aws:iam::<12-digit-account>:(role|user)/<name>, got %q", scannerPrincipalARN)
	}

	templateURL := strings.TrimSpace(c.AWSOnboardingTemplateURL)
	if templateURL == "" {
		return AWSOnboardingConfig{}, fmt.Errorf("AWS_ONBOARDING_TEMPLATE_URL is required")
	}
	parsedURL, err := url.Parse(templateURL)
	if err != nil || parsedURL.Scheme != "https" || parsedURL.Hostname() == "" {
		return AWSOnboardingConfig{}, fmt.Errorf("AWS_ONBOARDING_TEMPLATE_URL must be an https URL with a host, got %q", templateURL)
	}

	return AWSOnboardingConfig{
		ScannerPrincipalARN: scannerPrincipalARN,
		TemplateURL:         templateURL,
	}, nil
}
