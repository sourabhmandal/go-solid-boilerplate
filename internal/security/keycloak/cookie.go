package keycloak

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"go-backend-template/internal/config"
	"go-backend-template/internal/security"

	"github.com/Nerzal/gocloak/v13"
	"github.com/gin-gonic/gin"
)

const (
	authStateSeparator = "."
	maxPendingStates   = 3
)

// ErrInvalidState indicates the OAuth2 state payload or cookie is malformed or expired.
var ErrInvalidState = errors.New("invalid authentication state")

// AuthState holds OAuth2 + PKCE S256 parameters across the authorization redirect.
type AuthState struct {
	Nonce          string    `json:"n"`
	CodeVerifier   string    `json:"cv"`
	ReturnTo       string    `json:"rt"`
	RedirectURI    string    `json:"ru"`
	IdpHint        string    `json:"idp,omitempty"`
	Realm          string    `json:"rlm,omitempty"`
	FrontendOrigin string    `json:"fo,omitempty"`
	IssuedAt       time.Time `json:"iat"`
}

// EncryptAESGCM encrypts plaintext using AES-256-GCM and encodes the result as URL-safe base64.
func EncryptAESGCM(plaintext string, key [32]byte) (string, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.RawURLEncoding.EncodeToString(ciphertext), nil
}

// DecryptAESGCM decrypts a URL-safe base64 AES-256-GCM ciphertext.
func DecryptAESGCM(encoded string, key [32]byte) (string, error) {
	if encoded == "" {
		return "", ErrInvalidState
	}

	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		raw, err = base64.URLEncoding.DecodeString(encoded)
		if err != nil {
			return "", err
		}
	}

	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", ErrInvalidState
	}

	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

func resolveCookiePolicy(c *gin.Context, cfg *config.Config, frontendOriginOverride ...string) (string, http.SameSite) {
	if cfg == nil {
		return "", http.SameSiteLaxMode
	}
	var origin string
	if len(frontendOriginOverride) > 0 {
		origin = strings.TrimSpace(frontendOriginOverride[0])
	}
	if origin == "" && c != nil {
		if ctxOrigin, ok := security.OriginFromContext(c); ok {
			origin = ctxOrigin
		}
	}
	return cfg.CookiePolicyForOrigin(origin)
}

func writeStateCookie(c *gin.Context, cfg *config.Config, value string, frontendOriginOverride ...string) {
	domain, sameSite := resolveCookiePolicy(c, cfg, frontendOriginOverride...)
	c.SetSameSite(sameSite)
	c.SetCookie(
		config.CookieAuthState,
		value,
		600,
		"/",
		domain,
		cfg.CookieSecure,
		true,
	)
}

func readAllStateCookieParts(c *gin.Context) []string {
	if c == nil || c.Request == nil {
		return nil
	}
	var parts []string
	for _, ck := range c.Request.Cookies() {
		if ck == nil || ck.Name != config.CookieAuthState || strings.TrimSpace(ck.Value) == "" {
			continue
		}
		for _, part := range strings.Split(ck.Value, authStateSeparator) {
			if part != "" {
				parts = append(parts, part)
			}
		}
	}
	return parts
}

// SetStateCookie sets or appends encryptedState to the temporary OAuth2/PKCE state cookie,
// retaining up to maxPendingStates entries so concurrent logins across tabs do not clobber one another.
func SetStateCookie(c *gin.Context, cfg *config.Config, encryptedState string, frontendOriginOverride ...string) {
	states := make([]string, 0, maxPendingStates)
	for _, part := range readAllStateCookieParts(c) {
		if part != encryptedState {
			states = append(states, part)
		}
	}
	if len(states) >= maxPendingStates {
		states = states[len(states)-(maxPendingStates-1):]
	}
	states = append(states, encryptedState)

	writeStateCookie(c, cfg, strings.Join(states, authStateSeparator), frontendOriginOverride...)
}

// ConsumeStateCookie verifies stateParam against all kc_auth_state cookies using constant-time comparison.
// When matched, only the matched entry is consumed (clearing the cookie if no other pending logins remain).
// When unmatched, the cookie is left untouched so stale or forged callbacks cannot break an active login.
func ConsumeStateCookie(c *gin.Context, cfg *config.Config, stateParam string, frontendOriginOverride ...string) bool {
	if stateParam == "" {
		return false
	}
	parts := readAllStateCookieParts(c)
	if len(parts) == 0 {
		return false
	}

	remaining := make([]string, 0, len(parts))
	matched := false
	for _, part := range parts {
		if !matched && subtle.ConstantTimeCompare([]byte(stateParam), []byte(part)) == 1 {
			matched = true
			continue
		}
		remaining = append(remaining, part)
	}
	if !matched {
		return false
	}

	if len(remaining) == 0 {
		ClearStateCookie(c, cfg, frontendOriginOverride...)
	} else {
		writeStateCookie(c, cfg, strings.Join(remaining, authStateSeparator), frontendOriginOverride...)
	}
	return true
}

// ClearStateCookie clears the temporary OAuth2/PKCE state cookie.
func ClearStateCookie(c *gin.Context, cfg *config.Config, frontendOriginOverride ...string) {
	if c == nil || cfg == nil {
		return
	}
	domain, sameSite := resolveCookiePolicy(c, cfg, frontendOriginOverride...)
	c.SetSameSite(sameSite)
	c.SetCookie(
		config.CookieAuthState,
		"",
		-1,
		"/",
		domain,
		cfg.CookieSecure,
		true,
	)
}

// SetAuthCookies sets the 3 stateless HttpOnly authentication cookies (access_token, refresh_token, id_token)
// using the cookie Domain and SameSite policy appropriate for the caller's frontend origin.
func SetAuthCookies(c *gin.Context, cfg *config.Config, jwt *gocloak.JWT, frontendOriginOverride ...string) {
	if c == nil || cfg == nil || jwt == nil {
		return
	}

	cookieDomain, sameSite := resolveCookiePolicy(c, cfg, frontendOriginOverride...)
	secure := cfg.CookieSecure

	accessMaxAge := 300
	refreshMaxAge := 1800

	if jwt.ExpiresIn > 0 {
		accessMaxAge = jwt.ExpiresIn
	}
	if jwt.RefreshExpiresIn > 0 {
		refreshMaxAge = jwt.RefreshExpiresIn
	} else if jwt.ExpiresIn > refreshMaxAge {
		refreshMaxAge = jwt.ExpiresIn
	}

	c.SetSameSite(sameSite)

	if jwt.AccessToken != "" {
		c.SetCookie(config.CookieAccessToken, jwt.AccessToken, accessMaxAge, "/", cookieDomain, secure, true)
	}
	if jwt.RefreshToken != "" {
		c.SetCookie(config.CookieRefreshToken, jwt.RefreshToken, refreshMaxAge, "/", cookieDomain, secure, true)
	}
	if jwt.IDToken != "" {
		c.SetCookie(config.CookieIDToken, jwt.IDToken, accessMaxAge, "/", cookieDomain, secure, true)
	}
}

// ClearAuthCookies expires the session authentication cookies (access_token, refresh_token, id_token) on the client.
// It intentionally leaves kc_auth_state untouched so in-flight 401 responses cannot wipe an active OAuth2 login handshake.
func ClearAuthCookies(c *gin.Context, cfg *config.Config, frontendOriginOverride ...string) {
	if c == nil || cfg == nil {
		return
	}
	cookieDomain, sameSite := resolveCookiePolicy(c, cfg, frontendOriginOverride...)
	secure := cfg.CookieSecure

	c.SetSameSite(sameSite)
	for _, name := range []string{
		config.CookieAccessToken,
		config.CookieRefreshToken,
		config.CookieIDToken,
	} {
		c.SetCookie(name, "", -1, "/", cookieDomain, secure, true)
	}
}
