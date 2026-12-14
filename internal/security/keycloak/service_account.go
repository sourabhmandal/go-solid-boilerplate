package keycloak

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"sambhav-support-chat/internal/config"
	"sambhav-support-chat/internal/security"

	"github.com/Nerzal/gocloak/v13"
)

// ServiceAccountProvider manages Keycloak Service Account authentication (OAuth2 Client Credentials Grant)
// per realm using credentials from KEYCLOAK_SERVICE_ACCOUNTS or service-accounts.json.
type ServiceAccountProvider interface {
	Client() *gocloak.GoCloak
	Realm(ctx context.Context) string
	GetServiceAccountToken(ctx context.Context, realm ...string) (string, error)
}

type cachedRealmToken struct {
	token     string
	expiresAt time.Time
}

type serviceAccountManager struct {
	cfg    *config.Config
	client *gocloak.GoCloak

	mu     sync.Mutex
	tokens map[string]cachedRealmToken
}

// NewServiceAccountManager initializes a Keycloak ServiceAccountProvider backed by GoCloak.
func NewServiceAccountManager(cfg *config.Config, client *gocloak.GoCloak) ServiceAccountProvider {
	if client == nil && cfg != nil && cfg.KeycloakBaseURL != "" {
		client = gocloak.NewClient(config.NormalizeKeycloakBaseURL(cfg.KeycloakBaseURL))
	}
	return &serviceAccountManager{
		cfg:    cfg,
		client: client,
		tokens: make(map[string]cachedRealmToken),
	}
}

func (m *serviceAccountManager) Client() *gocloak.GoCloak {
	return m.client
}

// Realm resolves the target realm from the authenticated Principal in context (extracted from JWT iss).
func (m *serviceAccountManager) Realm(ctx context.Context) string {
	if p, ok := security.PrincipalFromContext(ctx); ok && strings.TrimSpace(p.Realm) != "" {
		return strings.TrimSpace(p.Realm)
	}
	return ""
}

// GetServiceAccountToken returns a valid Keycloak service account access token for the resolved realm,
// acquiring a new one via GoCloak's LoginClient (OAuth2 client_credentials grant).
func (m *serviceAccountManager) GetServiceAccountToken(ctx context.Context, realmOverride ...string) (string, error) {
	if m.cfg == nil || m.client == nil {
		return "", fmt.Errorf("keycloak configuration is not initialized")
	}

	var targetRealm string
	if len(realmOverride) > 0 {
		targetRealm = strings.TrimSpace(realmOverride[0])
	}
	if targetRealm == "" {
		targetRealm = m.Realm(ctx)
	}
	if targetRealm == "" {
		return "", fmt.Errorf("keycloak realm could not be resolved from request context")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if cached, ok := m.tokens[targetRealm]; ok && cached.token != "" && time.Now().Add(30*time.Second).Before(cached.expiresAt) {
		return cached.token, nil
	}

	cred, ok := m.cfg.GetServiceAccount(targetRealm)
	if !ok {
		return "", fmt.Errorf("keycloak service account credentials for realm %q not found", targetRealm)
	}

	clientID := strings.TrimSpace(cred.ClientID)
	clientSecret := strings.TrimSpace(cred.ClientSecret)

	jwt, err := m.client.LoginClient(ctx, clientID, clientSecret, targetRealm)
	if err != nil {
		return "", fmt.Errorf("failed to authenticate keycloak service account for realm %q: %w", targetRealm, err)
	}
	if jwt == nil || jwt.AccessToken == "" {
		return "", fmt.Errorf("keycloak returned empty service account access_token for realm %q", targetRealm)
	}

	m.tokens[targetRealm] = cachedRealmToken{
		token:     jwt.AccessToken,
		expiresAt: time.Now().Add(time.Duration(jwt.ExpiresIn) * time.Second),
	}
	return jwt.AccessToken, nil
}
