package keycloak

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"sambhav-support-chat/internal/config"
	"sambhav-support-chat/internal/security"

	"github.com/coreos/go-oidc/v3/oidc"
)

var (
	// ErrInvalidToken indicates the JWT failed signature, issuer, expiration, or claim validation.
	ErrInvalidToken = errors.New("invalid token")
	// ErrWrongTokenType indicates an ID token or refresh token was presented where an access token is required.
	ErrWrongTokenType = errors.New("invalid token type: expected access token")
)

// VerifierConfig holds the OIDC/JWKS configuration for verifying Keycloak tokens across realms.
type VerifierConfig struct {
	BaseURL       string
	Issuer        string
	JWKSURL       string
	KeySet        oidc.KeySet
	AllowedRealms map[string]struct{}
}

// Verifier validates Keycloak JWT tokens against cached JWKS keys using go-oidc,
// dynamically resolving the realm from the token's "iss" claim.
type Verifier struct {
	cfg           VerifierConfig
	baseURL       string
	keySet        oidc.KeySet
	allowedRealms map[string]struct{}
	mu            sync.RWMutex
	realmVerifier map[string]*oidc.IDTokenVerifier
}

// NewVerifier creates a shared Keycloak token verifier backed by OIDC remote JWKS (or a custom KeySet).
func NewVerifier(ctx context.Context, cfg VerifierConfig) *Verifier {
	baseURL := config.NormalizeKeycloakBaseURL(cfg.BaseURL)
	if baseURL == "" && cfg.Issuer != "" {
		if idx := strings.Index(cfg.Issuer, "/realms/"); idx != -1 {
			baseURL = config.NormalizeKeycloakBaseURL(cfg.Issuer[:idx])
		}
	}

	allowed := make(map[string]struct{}, len(cfg.AllowedRealms)+1)
	for r := range cfg.AllowedRealms {
		if trimmed := strings.TrimSpace(r); trimmed != "" {
			allowed[trimmed] = struct{}{}
		}
	}
	if cfg.Issuer != "" {
		if realm := config.ExtractRealmFromIssuer(cfg.Issuer); realm != "" {
			allowed[realm] = struct{}{}
		}
	}

	v := &Verifier{
		cfg:           cfg,
		baseURL:       baseURL,
		keySet:        cfg.KeySet,
		allowedRealms: allowed,
		realmVerifier: make(map[string]*oidc.IDTokenVerifier),
	}

	if cfg.Issuer != "" {
		if realm := config.ExtractRealmFromIssuer(cfg.Issuer); realm != "" {
			_ = v.verifierForRealm(ctx, realm)
		}
	}

	return v
}

func (v *Verifier) verifierForRealm(_ context.Context, realm string) *oidc.IDTokenVerifier {
	targetRealm := strings.TrimSpace(realm)
	if targetRealm == "" {
		return nil
	}
	// Reject realms not in the configured allowlist to prevent unbounded JWKS fetches and cross-realm token acceptance.
	if _, ok := v.allowedRealms[targetRealm]; !ok {
		return nil
	}

	v.mu.RLock()
	if ov, ok := v.realmVerifier[targetRealm]; ok {
		v.mu.RUnlock()
		return ov
	}
	v.mu.RUnlock()

	v.mu.Lock()
	defer v.mu.Unlock()

	if ov, ok := v.realmVerifier[targetRealm]; ok {
		return ov
	}

	issuer := v.cfg.Issuer
	if v.baseURL != "" {
		issuer = fmt.Sprintf("%s/realms/%s", v.baseURL, targetRealm)
	}
	if issuer == "" {
		return nil
	}

	ks := v.keySet
	if ks == nil {
		jwksURL := v.cfg.JWKSURL
		if v.baseURL != "" || jwksURL == "" {
			jwksURL = issuer + "/protocol/openid-connect/certs"
		}
		ks = oidc.NewRemoteKeySet(context.Background(), jwksURL)
	}

	ov := oidc.NewVerifier(issuer, ks, &oidc.Config{
		SkipClientIDCheck: true,
	})
	v.realmVerifier[targetRealm] = ov
	return ov
}

// ExtractRealmFromRawJWT peeks at the unverified JWT payload's "iss" claim and extracts the realm name after "/realms/".
func ExtractRealmFromRawJWT(rawToken string) string {
	claims, err := ParseUnverifiedClaims(rawToken)
	if err != nil || claims == nil {
		return ""
	}
	return config.ExtractRealmFromIssuer(claims.Issuer)
}

// VerifyAccessToken validates a Keycloak access token against JWKS and maps it to a security.Principal.
// It explicitly rejects ID tokens and refresh tokens.
func (v *Verifier) VerifyAccessToken(ctx context.Context, rawToken string) (security.Principal, *Claims, error) {
	claims, err := v.verifyRawToken(ctx, rawToken)
	if err != nil {
		return security.Principal{}, nil, err
	}

	// Never accept an ID token or refresh token as an API access credential.
	typ := strings.ToLower(strings.TrimSpace(claims.TokenType))
	if typ == "id" || typ == "refresh" || typ == "offline" {
		return security.Principal{}, nil, ErrWrongTokenType
	}

	principal := claims.ToPrincipal()
	if !principal.IsAuthenticated() {
		return security.Principal{}, nil, ErrInvalidToken
	}
	principal.AccessToken = strings.TrimSpace(rawToken)

	return principal, claims, nil
}

// VerifyIDToken validates a Keycloak OIDC ID token and maps it to a security.Principal.
func (v *Verifier) VerifyIDToken(ctx context.Context, rawToken string) (security.Principal, *Claims, error) {
	claims, err := v.verifyRawToken(ctx, rawToken)
	if err != nil {
		return security.Principal{}, nil, err
	}

	principal := claims.ToPrincipal()
	if !principal.IsAuthenticated() {
		return security.Principal{}, nil, ErrInvalidToken
	}

	return principal, claims, nil
}

func (v *Verifier) verifyRawToken(ctx context.Context, rawToken string) (*Claims, error) {
	trimmed := strings.TrimSpace(rawToken)
	if v == nil || trimmed == "" {
		return nil, ErrInvalidToken
	}

	realm := ExtractRealmFromRawJWT(trimmed)
	if realm == "" && v.cfg.Issuer != "" {
		realm = config.ExtractRealmFromIssuer(v.cfg.Issuer)
	}
	if realm == "" {
		return nil, ErrInvalidToken
	}

	ov := v.verifierForRealm(ctx, realm)
	if ov == nil {
		return nil, ErrInvalidToken
	}

	verifiedToken, err := ov.Verify(ctx, trimmed)
	if err != nil {
		return nil, ErrInvalidToken
	}

	claims := &Claims{}
	if err := verifiedToken.Claims(claims); err != nil {
		return nil, ErrInvalidToken
	}

	if claims.Subject == "" {
		claims.Subject = verifiedToken.Subject
	}
	if strings.TrimSpace(claims.Subject) == "" {
		return nil, ErrInvalidToken
	}
	if claims.Issuer == "" {
		claims.Issuer = verifiedToken.Issuer
	}

	return claims, nil
}
