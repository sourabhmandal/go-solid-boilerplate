package security

import "context"

// Authorizer evaluates whether an authenticated Principal holds a role or permission.
type Authorizer interface {
	HasRole(ctx context.Context, p Principal, role string) (bool, error)
	HasPermission(ctx context.Context, p Principal, permission string) (bool, error)
}

// DefaultAuthorizer evaluates roles and permissions directly from Principal claims.
type DefaultAuthorizer struct{}

// HasRole checks if the principal has the given role.
func (DefaultAuthorizer) HasRole(_ context.Context, p Principal, role string) (bool, error) {
	if !p.IsAuthenticated() {
		return false, nil
	}
	return p.HasRole(role), nil
}

// HasPermission checks if the principal has the given permission.
func (DefaultAuthorizer) HasPermission(_ context.Context, p Principal, permission string) (bool, error) {
	if !p.IsAuthenticated() {
		return false, nil
	}
	return p.HasPermission(permission), nil
}
