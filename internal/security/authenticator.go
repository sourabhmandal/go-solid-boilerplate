package security

import (
	"context"
	"errors"

	"github.com/gin-gonic/gin"
)

var (
	// ErrUnauthenticated indicates missing, invalid, or expired authentication credentials.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrForbidden indicates the authenticated principal lacks required access rights.
	ErrForbidden = errors.New("forbidden")
	// ErrAuthUnavailable indicates an upstream or infrastructure failure during authentication.
	ErrAuthUnavailable = errors.New("authentication service unavailable")
	// ErrRealmMismatch indicates a request's origin-resolved realm conflicts with its token or principal realm.
	ErrRealmMismatch = errors.New("realm mismatch between origin and token")
)

// Authenticator establishes the caller's identity from a raw credential (e.g. Bearer JWT).
type Authenticator interface {
	Authenticate(ctx context.Context, credential string) (Principal, error)
}

// RequestAuthenticator extends Authenticator with HTTP/Gin request awareness to extract
// credentials from headers/cookies and perform transparent token refresh when applicable.
type RequestAuthenticator interface {
	Authenticator
	AuthenticateRequest(c *gin.Context) (Principal, error)
}

// RefreshableAuthenticator extends RequestAuthenticator with explicit refresh-from-cookie fallback
// when an upstream identity provider rejects a previously issued access token.
type RefreshableAuthenticator interface {
	RequestAuthenticator
	RefreshFromCookie(c *gin.Context) (Principal, error)
}
