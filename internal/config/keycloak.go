package config

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

const (
	CookieAccessToken  = "access_token"
	CookieRefreshToken = "refresh_token"
	CookieIDToken      = "id_token"
	CookieAuthState    = "kc_auth_state"
)

// NormalizeKeycloakBaseURL ensures a valid scheme and strips trailing slashes.
func NormalizeKeycloakBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		trimmed = "https://" + trimmed
	}
	return strings.TrimRight(trimmed, "/")
}

// NormalizeURL trims whitespace from a URL string.
func NormalizeURL(raw string) string {
	return strings.TrimSpace(raw)
}

// ExtractRealmFromIssuer extracts the realm name after "/realms/" in an OIDC issuer URL.
func ExtractRealmFromIssuer(issuer string) string {
	trimmed := strings.TrimSpace(issuer)
	const marker = "/realms/"
	idx := strings.Index(trimmed, marker)
	if idx == -1 {
		return ""
	}
	rest := trimmed[idx+len(marker):]
	if slashIdx := strings.Index(rest, "/"); slashIdx != -1 {
		rest = rest[:slashIdx]
	}
	return strings.TrimSpace(rest)
}

// GetServiceAccount retrieves the ServiceAccountCredential for the specified realm.
func (c *Config) GetServiceAccount(realm string) (ServiceAccountCredential, bool) {
	if c == nil || len(c.ServiceAccounts) == 0 {
		return ServiceAccountCredential{}, false
	}
	target := strings.TrimSpace(realm)
	if target == "" {
		return ServiceAccountCredential{}, false
	}
	cred, ok := c.ServiceAccounts[target]
	if !ok {
		return ServiceAccountCredential{}, false
	}
	return cred, strings.TrimSpace(cred.ClientID) != "" && strings.TrimSpace(cred.ClientSecret) != ""
}

// KeycloakRedirectURI returns the OAuth2 callback URL built from BackendBaseURL.
func (c *Config) KeycloakRedirectURI() string {
	base := strings.TrimRight(NormalizeURL(c.BackendBaseURL), "/")
	if base == "" {
		return ""
	}
	return base + "/api/auth/callback"
}

// KeycloakIssuerURL returns the full OIDC issuer URL for the specified Keycloak realm.
func (c *Config) KeycloakIssuerURL(realm string) string {
	base := NormalizeKeycloakBaseURL(c.KeycloakBaseURL)
	targetRealm := strings.TrimSpace(realm)
	if base == "" || targetRealm == "" {
		return ""
	}
	return fmt.Sprintf("%s/realms/%s", base, targetRealm)
}

// KeycloakAuthURL returns the OIDC authorization endpoint URL for the specified realm.
func (c *Config) KeycloakAuthURL(realm string) string {
	iss := c.KeycloakIssuerURL(realm)
	if iss == "" {
		return ""
	}
	return iss + "/protocol/openid-connect/auth"
}

// KeycloakTokenURL returns the OIDC token endpoint URL for the specified realm.
func (c *Config) KeycloakTokenURL(realm string) string {
	iss := c.KeycloakIssuerURL(realm)
	if iss == "" {
		return ""
	}
	return iss + "/protocol/openid-connect/token"
}

// DerivedSessionKey returns a 32-byte key suitable for AES-256-GCM encryption.
func (c *Config) DerivedSessionKey() [32]byte {
	var key [32]byte
	raw := c.SessionSecretKey
	if len(raw) == 32 {
		copy(key[:], []byte(raw))
		return key
	}
	return sha256.Sum256([]byte(raw))
}
