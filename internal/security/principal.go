package security

import "strings"

// Principal represents the application's authenticated user identity,
// decoupled from any specific identity provider (such as Keycloak JWT claims).
type Principal struct {
	UserID        string   `json:"id"`
	Username      string   `json:"preferred_username,omitempty"`
	Email         string   `json:"email"`
	EmailVerified bool     `json:"email_verified,omitempty"`
	Name          string   `json:"name,omitempty"`
	Picture       string   `json:"picture,omitempty"`
	Role          string   `json:"role"`
	Roles         []string `json:"roles,omitempty"`
	Permissions   []string `json:"permissions,omitempty"`
	ClientID      string   `json:"client_id,omitempty"`
	Phone         string   `json:"phone,omitempty"`
	Realm         string   `json:"realm,omitempty"`
	AccessToken   string   `json:"-"`
}

// IsAuthenticated reports whether the principal has a valid subject identifier.
func (p Principal) IsAuthenticated() bool {
	return strings.TrimSpace(p.UserID) != ""
}

// HasRole checks whether the principal holds the specified role (case-insensitive).
func (p Principal) HasRole(role string) bool {
	target := strings.TrimSpace(role)
	if target == "" {
		return false
	}
	if strings.EqualFold(p.Role, target) {
		return true
	}
	for _, r := range p.Roles {
		if strings.EqualFold(r, target) {
			return true
		}
	}
	return false
}

// HasAnyRole checks whether the principal holds at least one of the specified roles.
func (p Principal) HasAnyRole(roles ...string) bool {
	for _, role := range roles {
		if p.HasRole(role) {
			return true
		}
	}
	return false
}

// HasPermission checks whether the principal holds the specified permission (case-insensitive).
func (p Principal) HasPermission(permission string) bool {
	target := strings.TrimSpace(permission)
	if target == "" {
		return false
	}
	for _, perm := range p.Permissions {
		if strings.EqualFold(perm, target) {
			return true
		}
	}
	return false
}

// IsAdminOrDeveloper reports whether the principal has an administrative or developer role.
func (p Principal) IsAdminOrDeveloper() bool {
	return p.HasAnyRole("ADMIN", "DEVELOPER")
}
