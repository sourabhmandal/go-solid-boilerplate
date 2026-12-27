package keycloak

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go-backend-template/internal/config"
	"go-backend-template/internal/security"

	"github.com/Nerzal/gocloak/v13"
)

// ErrRealmMismatch indicates that a request's origin-resolved realm conflicts with the token or principal realm.
var ErrRealmMismatch = errors.New("keycloak realm mismatch between origin and token")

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

// Realm resolves the target realm from the origin-resolved request context first,
// falling back to the authenticated Principal's realm (extracted from JWT iss) for non-browser clients.
// If both are present and disagree, empty string is returned to prevent cross-realm privilege escalation.
func (m *serviceAccountManager) Realm(ctx context.Context) string {
	realm, err := resolveContextRealm(ctx)
	if err != nil {
		return ""
	}
	return realm
}

func resolveContextRealm(ctx context.Context) (string, error) {
	ctxRealm, hasCtxRealm := security.RealmFromContext(ctx)
	var principalRealm string
	if p, ok := security.PrincipalFromContext(ctx); ok && strings.TrimSpace(p.Realm) != "" {
		principalRealm = strings.TrimSpace(p.Realm)
	}
	if hasCtxRealm && principalRealm != "" && !strings.EqualFold(ctxRealm, principalRealm) {
		return "", fmt.Errorf("%w: origin realm %q != token realm %q", ErrRealmMismatch, ctxRealm, principalRealm)
	}
	if hasCtxRealm {
		return ctxRealm, nil
	}
	return principalRealm, nil
}

// GetServiceAccountToken returns a valid Keycloak service account access token for the resolved realm,
// acquiring a new one via GoCloak's LoginClient (OAuth2 client_credentials grant).
func (m *serviceAccountManager) GetServiceAccountToken(ctx context.Context, realmOverride ...string) (string, error) {
	if m.cfg == nil || m.client == nil {
		return "", fmt.Errorf("keycloak configuration is not initialized")
	}

	ctxRealm, realmErr := resolveContextRealm(ctx)
	if realmErr != nil {
		return "", realmErr
	}

	var targetRealm string
	if len(realmOverride) > 0 {
		targetRealm = strings.TrimSpace(realmOverride[0])
	}
	if targetRealm != "" && ctxRealm != "" && !strings.EqualFold(targetRealm, ctxRealm) {
		return "", fmt.Errorf("%w: requested realm %q != context realm %q", ErrRealmMismatch, targetRealm, ctxRealm)
	}
	if targetRealm == "" {
		targetRealm = ctxRealm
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
