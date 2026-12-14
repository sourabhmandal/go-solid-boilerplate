package keycloak

import (
	"strings"

	"sambhav-support-chat/internal/config"
	"sambhav-support-chat/internal/security"

	"github.com/golang-jwt/jwt/v5"
)

// AccessRoles represents a list of roles inside realm_access or resource_access.<client>.
type AccessRoles struct {
	Roles []string `json:"roles,omitempty"`
}

// Claims represents standard OIDC and Keycloak-specific JWT claims.
type Claims struct {
	TokenType         string                 `json:"typ,omitempty"`
	PreferredUsername string                 `json:"preferred_username,omitempty"`
	Email             string                 `json:"email,omitempty"`
	EmailVerified     bool                   `json:"email_verified,omitempty"`
	Name              string                 `json:"name,omitempty"`
	GivenName         string                 `json:"given_name,omitempty"`
	FamilyName        string                 `json:"family_name,omitempty"`
	Picture           string                 `json:"picture,omitempty"`
	AuthorizedParty   string                 `json:"azp,omitempty"`
	SessionState      string                 `json:"session_state,omitempty"`
	SID               string                 `json:"sid,omitempty"`
	RealmAccess       AccessRoles            `json:"realm_access,omitempty"`
	ResourceAccess    map[string]AccessRoles `json:"resource_access,omitempty"`
	Role              string                 `json:"role,omitempty"`
	Roles             []string               `json:"roles,omitempty"`
	Scope             string                 `json:"scope,omitempty"`
	PhoneNumber       string                 `json:"phone_number,omitempty"`
	Phone             string                 `json:"phone,omitempty"`

	jwt.RegisteredClaims
}

// ParseUnverifiedClaims parses JWT claims without verifying the signature.
// This should ONLY be used for non-security routing hints (such as extracting the "iss" realm
// before looking up the realm's JWKS verifier); never trust unverified claims for authentication.
func ParseUnverifiedClaims(rawToken string) (*Claims, error) {
	claims := &Claims{}
	parser := jwt.NewParser()
	if _, _, err := parser.ParseUnverified(strings.TrimSpace(rawToken), claims); err != nil {
		return nil, err
	}
	return claims, nil
}

// ToPrincipal maps Keycloak JWT claims into an application-level security.Principal.
// Realm roles are extracted from realm_access.roles.
func (c *Claims) ToPrincipal() security.Principal {
	if c == nil {
		return security.Principal{}
	}

	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = strings.TrimSpace(c.GivenName + " " + c.FamilyName)
	}
	if name == "" {
		name = strings.TrimSpace(c.PreferredUsername)
	}

	primaryRole, allRoles := c.extractRoles()

	phone := strings.TrimSpace(c.PhoneNumber)
	if phone == "" {
		phone = strings.TrimSpace(c.Phone)
	}

	return security.Principal{
		UserID:        strings.TrimSpace(c.Subject),
		Username:      strings.TrimSpace(c.PreferredUsername),
		Email:         strings.TrimSpace(c.Email),
		EmailVerified: c.EmailVerified,
		Name:          name,
		Picture:       strings.TrimSpace(c.Picture),
		Role:          primaryRole,
		Roles:         allRoles,
		ClientID:      strings.TrimSpace(c.AuthorizedParty),
		Phone:         phone,
		Realm:         config.ExtractRealmFromIssuer(c.Issuer),
	}
}

func (c *Claims) extractRoles() (primaryRole string, roles []string) {
	seenRoles := make(map[string]struct{})
	addRole := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" {
			return
		}
		if _, exists := seenRoles[r]; !exists {
			seenRoles[r] = struct{}{}
			roles = append(roles, r)
		}
	}

	// 1. Realm roles under realm_access.roles
	for _, r := range c.RealmAccess.Roles {
		addRole(r)
	}

	// 2. Top-level roles or role claim
	for _, r := range c.Roles {
		addRole(r)
	}
	if c.Role != "" {
		addRole(c.Role)
	}

	var appRoles []string
	for _, r := range roles {
		if !isKeycloakSystemRole(r) {
			appRoles = append(appRoles, r)
		}
	}

	priorityRoles := []string{"DEVELOPER", "ADMIN", "USER", "GUEST"}
	for _, target := range priorityRoles {
		for _, candidate := range appRoles {
			if strings.EqualFold(candidate, target) {
				return target, roles
			}
		}
	}

	if len(appRoles) > 0 {
		return strings.ToUpper(appRoles[0]), roles
	}

	return "", roles
}

func isKeycloakSystemRole(r string) bool {
	lower := strings.ToLower(strings.TrimSpace(r))
	return lower == "offline_access" ||
		lower == "uma_authorization" ||
		lower == "uma_protection" ||
		strings.HasPrefix(lower, "default-roles-")
}
