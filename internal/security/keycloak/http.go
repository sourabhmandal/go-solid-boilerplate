package keycloak

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go-backend-template/internal/config"
	"go-backend-template/internal/security"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

// Handler defines the HTTP endpoints for stateless Keycloak OIDC authentication and user management proxy.
type Handler interface {
	Login(c *gin.Context)
	Callback(c *gin.Context)
	Logout(c *gin.Context)
	GetMe(c *gin.Context)
	UpdateMe(c *gin.Context)
	RefreshToken(c *gin.Context)
	ListUsers(c *gin.Context)
	GetUserDetail(c *gin.Context)
	UpdateUser(c *gin.Context)
	UpdateUserRole(c *gin.Context)
	DeleteUser(c *gin.Context)
}

type handler struct {
	cfg      *config.Config
	provider *Provider
	stateKey [32]byte
}

// NewHandler creates a new stateless authentication and Keycloak user proxy HTTP Handler.
func NewHandler(cfg *config.Config, provider *Provider) Handler {
	var key [32]byte
	if cfg != nil {
		if cfg.Environment == "prod" && strings.TrimSpace(cfg.SessionSecretKey) == "" {
			panic("SESSION_SECRET_KEY is required in prod environment")
		}
		key = cfg.DerivedSessionKey()
	}
	return &handler{
		cfg:      cfg,
		provider: provider,
		stateKey: key,
	}
}

// Login initiates the OAuth2 Authorization Code + PKCE S256 flow with Keycloak.
func (h *handler) Login(c *gin.Context) {
	idpHint := strings.TrimSpace(c.Query("kc_idp_hint"))
	if idpHint == "" {
		idpHint = strings.TrimSpace(c.Query("alias"))
	}

	realm := strings.TrimSpace(c.Query("realm"))
	if realm == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "realm query parameter is required"})
		return
	}

	returnTo := sanitizeReturnTo(c.Query("redirect_uri"), h.cfg.FrontendBaseURL)
	redirectURI := h.cfg.KeycloakRedirectURI()
	codeVerifier := oauth2.GenerateVerifier()

	authState := AuthState{
		Nonce:        uuid.NewString(),
		CodeVerifier: codeVerifier,
		ReturnTo:     returnTo,
		RedirectURI:  redirectURI,
		IdpHint:      idpHint,
		Realm:        realm,
		IssuedAt:     time.Now().UTC(),
	}

	stateBytes, err := json.Marshal(authState)
	if err != nil {
		slog.Error("failed to marshal auth state", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate authentication state"})
		return
	}

	encryptedState, err := EncryptAESGCM(string(stateBytes), h.stateKey)
	if err != nil {
		slog.Error("failed to encrypt auth state", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to encrypt authentication state"})
		return
	}

	prompt := strings.TrimSpace(c.Query("prompt"))
	loginHint := strings.TrimSpace(c.Query("login_hint"))
	authURL, err := h.provider.AuthCodeURL(encryptedState, redirectURI, codeVerifier, idpHint, prompt, loginHint, realm)
	if err != nil {
		slog.Error("failed to build keycloak authorization URL", "realm", realm, "error", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	SetStateCookie(c, h.cfg, encryptedState)

	if strings.EqualFold(c.Query("format"), "json") {
		c.JSON(http.StatusOK, gin.H{
			"auth_url": authURL,
			"state":    encryptedState,
		})
		return
	}

	c.Redirect(http.StatusFound, authURL)
}

// Callback handles the OAuth2 authorization code callback from Keycloak, performs PKCE S256 token exchange,
// verifies tokens against JWKS, and sets the 3 stateless HttpOnly cookies (access_token, refresh_token, id_token).
func (h *handler) Callback(c *gin.Context) {
	if errParam := c.Query("error"); errParam != "" {
		errDesc := c.Query("error_description")
		slog.Warn("keycloak auth callback error", "error", errParam, "description", errDesc)

		target := fmt.Sprintf("%s/?error=%s&error_description=%s",
			strings.TrimRight(h.cfg.FrontendBaseURL, "/"),
			url.QueryEscape(errParam),
			url.QueryEscape(errDesc),
		)
		c.Redirect(http.StatusFound, target)
		return
	}

	code := strings.TrimSpace(c.Query("code"))
	stateParam := strings.TrimSpace(c.Query("state"))

	if code == "" && c.Request.Method == http.MethodPost {
		var body struct {
			Code        string `json:"code"`
			State       string `json:"state"`
			RedirectURI string `json:"redirect_uri"`
		}
		if err := c.ShouldBindJSON(&body); err == nil {
			code = strings.TrimSpace(body.Code)
			if stateParam == "" {
				stateParam = strings.TrimSpace(body.State)
			}
		}
	}

	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "authorization code is required"})
		return
	}

	if !ConsumeStateCookie(c, h.cfg, stateParam) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid authentication state"})
		return
	}

	authState := AuthState{
		ReturnTo:    defaultPostLoginURL(h.cfg.FrontendBaseURL),
		RedirectURI: h.cfg.KeycloakRedirectURI(),
	}
	decrypted, err := DecryptAESGCM(stateParam, h.stateKey)
	if err != nil {
		slog.Warn("failed to decrypt callback state parameter", "error", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid authentication state"})
		return
	}
	if err := json.Unmarshal([]byte(decrypted), &authState); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "malformed authentication state"})
		return
	}
	if !authState.IssuedAt.IsZero() && time.Since(authState.IssuedAt) > 15*time.Minute {
		c.JSON(http.StatusBadRequest, gin.H{"error": "authentication state expired"})
		return
	}

	redirectURI := authState.RedirectURI
	if redirectURI == "" {
		redirectURI = h.cfg.KeycloakRedirectURI()
	}

	realm := strings.TrimSpace(authState.Realm)
	if realm == "" {
		realm = strings.TrimSpace(c.Query("realm"))
	}
	if realm == "" && c.Query("iss") != "" {
		realm = config.ExtractRealmFromIssuer(c.Query("iss"))
	}
	if realm == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "keycloak realm is required"})
		return
	}

	jwt, err := h.provider.ExchangeAuthorizationCode(c.Request.Context(), code, redirectURI, authState.CodeVerifier, realm)
	if err != nil {
		slog.Error("keycloak code exchange failed", "error", err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "failed to exchange authorization code", "detail": err.Error()})
		return
	}

	principal, claims, err := h.provider.VerifyTokenBundle(c.Request.Context(), jwt)
	if err != nil || !principal.IsAuthenticated() {
		slog.Error("failed to verify keycloak token", "error", err)
		detail := "invalid token"
		if err != nil {
			detail = err.Error()
		}
		c.JSON(http.StatusUnauthorized, gin.H{"error": "failed to verify token", "detail": detail})
		return
	}

	SetAuthCookies(c, h.cfg, jwt)

	returnTo := sanitizeReturnTo(authState.ReturnTo, h.cfg.FrontendBaseURL)

	var expiresAt time.Time
	if jwt.ExpiresIn > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(jwt.ExpiresIn) * time.Second)
	} else if claims != nil && claims.ExpiresAt != nil {
		expiresAt = claims.ExpiresAt.Time.UTC()
	}

	if c.Request.Method == http.MethodPost || strings.EqualFold(c.Query("format"), "json") {
		c.JSON(http.StatusOK, gin.H{
			"success":       true,
			"redirect_to":   returnTo,
			"user":          principal,
			"access_token":  jwt.AccessToken,
			"refresh_token": jwt.RefreshToken,
			"id_token":      jwt.IDToken,
			"expires_at":    expiresAt.Format(time.RFC3339),
		})
		return
	}

	c.Redirect(http.StatusFound, returnTo)
}

// Logout revokes the Keycloak session using the refresh_token cookie and clears all authentication cookies.
func (h *handler) Logout(c *gin.Context) {
	var refreshToken string
	if rc, err := c.Request.Cookie(config.CookieRefreshToken); err == nil {
		refreshToken = strings.TrimSpace(rc.Value)
	}

	if refreshToken != "" {
		if err := h.provider.Logout(c.Request.Context(), refreshToken); err != nil {
			slog.Warn("keycloak backend logout notice", "error", err)
		}
	}

	ClearAuthCookies(c, h.cfg)
	ClearStateCookie(c, h.cfg)

	isJSONRequest := strings.Contains(c.GetHeader("Accept"), "application/json") || c.Request.Method == http.MethodPost
	if isJSONRequest {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "logged out successfully"})
		return
	}

	c.Redirect(http.StatusFound, h.cfg.FrontendBaseURL)
}

// GetMe proxies to Keycloak to return the authenticated user's live profile and session claims.
func (h *handler) GetMe(c *gin.Context) {
	principal, ok := security.PrincipalFromGin(c)
	if !ok || !principal.IsAuthenticated() {
		if p, err := h.provider.AuthenticateRequest(c); err == nil && p.IsAuthenticated() {
			principal = p
			ok = true
			security.SetPrincipalInGin(c, principal)
		}
	}

	if !ok || !principal.IsAuthenticated() {
		c.JSON(http.StatusUnauthorized, gin.H{
			"authenticated": false,
			"error":         "unauthenticated",
		})
		return
	}

	userID := principal.UserID
	email := principal.Email
	name := principal.Name
	username := principal.Username
	picture := principal.Picture
	emailVerified := principal.EmailVerified
	role := principal.Role
	phone := principal.Phone
	status := "ACTIVE"
	isActive := 1
	var createdAt string

	// Proxy to Keycloak Admin API to fetch the logged-in user's live profile and attributes
	if kcUser, err := h.provider.GetUserByID(c.Request.Context(), userID); err == nil && kcUser != nil {
		mapped := MapKeycloakUserToDetail(kcUser)
		if mapped.Email != "" {
			email = mapped.Email
		}
		if kcUser.Username != nil && strings.TrimSpace(*kcUser.Username) != "" {
			username = strings.TrimSpace(*kcUser.Username)
		}
		if kcUser.EmailVerified != nil {
			emailVerified = mapped.EmailVerified
		}
		if mapped.Name != "" {
			name = mapped.Name
		}
		if mapped.Phone != nil && *mapped.Phone != "" {
			phone = *mapped.Phone
		}
		if mapped.Picture != "" {
			picture = mapped.Picture
		}
		if role == "" && mapped.Role != "" {
			role = mapped.Role
		}
		status = mapped.Status
		if status == "INACTIVE" {
			isActive = 0
		}
		createdAt = mapped.CreatedAt
	} else {
		// Fallback proxy to Keycloak OIDC UserInfo endpoint if an access token is available
		accessToken := principal.AccessToken
		if accessToken == "" {
			if ac, cookieErr := c.Request.Cookie(config.CookieAccessToken); cookieErr == nil {
				accessToken = strings.TrimSpace(ac.Value)
			}
		}
		if accessToken != "" {
			if userInfo, uiErr := h.provider.GetUserInfo(c.Request.Context(), accessToken); uiErr == nil && userInfo != nil {
				if userInfo.Email != nil && strings.TrimSpace(*userInfo.Email) != "" {
					email = strings.TrimSpace(*userInfo.Email)
				}
				if userInfo.Name != nil && strings.TrimSpace(*userInfo.Name) != "" {
					name = strings.TrimSpace(*userInfo.Name)
				}
				if userInfo.PreferredUsername != nil && strings.TrimSpace(*userInfo.PreferredUsername) != "" {
					username = strings.TrimSpace(*userInfo.PreferredUsername)
				}
				if userInfo.EmailVerified != nil {
					emailVerified = *userInfo.EmailVerified
				}
			}
		}
	}

	if name == "" {
		name = username
	}

	claimsInfo := gin.H{
		"sub":                userID,
		"email":              email,
		"name":               name,
		"picture":            picture,
		"preferred_username": username,
		"email_verified":     emailVerified,
		"role":               role,
		"roles":              principal.Roles,
		"phone":              phone,
		"realm":              principal.Realm,
	}

	userMap := gin.H{
		"id":             userID,
		"email":          email,
		"name":           name,
		"role":           role,
		"picture":        picture,
		"phone":          phone,
		"email_verified": emailVerified,
		"status":         status,
		"is_active":      isActive,
		"created_at":     createdAt,
		"updated_at":     createdAt,
	}

	c.JSON(http.StatusOK, gin.H{
		"authenticated": true,
		"user":          userMap,
		"keycloak":      claimsInfo,
	})
}

// RefreshToken exchanges a refresh_token for a new token bundle via Keycloak
// and updates the stateless HttpOnly cookies.
func (h *handler) RefreshToken(c *gin.Context) {
	var refreshToken string

	if rc, err := c.Request.Cookie(config.CookieRefreshToken); err == nil && strings.TrimSpace(rc.Value) != "" {
		refreshToken = strings.TrimSpace(rc.Value)
	}

	if refreshToken == "" {
		var req struct {
			RefreshToken string `json:"refresh_token"`
		}
		if err := c.ShouldBindJSON(&req); err == nil && strings.TrimSpace(req.RefreshToken) != "" {
			refreshToken = strings.TrimSpace(req.RefreshToken)
		}
	}

	if refreshToken == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no refresh token available"})
		return
	}

	newJWT, err := h.provider.RefreshToken(c.Request.Context(), refreshToken)
	if err != nil || newJWT == nil || strings.TrimSpace(newJWT.AccessToken) == "" {
		slog.Error("failed to refresh tokens with keycloak", "error", err)
		if isPermanentRefreshRejection(err) {
			h.provider.InvalidateRefreshCache(refreshToken)
			ClearAuthCookies(c, h.cfg)
		}
		c.JSON(http.StatusUnauthorized, gin.H{"error": "failed to refresh token"})
		return
	}

	if newJWT.RefreshToken == "" {
		newJWT.RefreshToken = refreshToken
	}

	if _, _, err := h.provider.VerifyTokenBundle(c.Request.Context(), newJWT); err != nil {
		h.provider.InvalidateRefreshCache(refreshToken)
		ClearAuthCookies(c, h.cfg)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "failed to verify refreshed token"})
		return
	}

	SetAuthCookies(c, h.cfg, newJWT)

	response := gin.H{
		"success": true,
	}
	if newJWT.ExpiresIn > 0 {
		response["expires_at"] = time.Now().UTC().Add(time.Duration(newJWT.ExpiresIn) * time.Second).Format(time.RFC3339)
	}

	c.JSON(http.StatusOK, response)
}

func defaultPostLoginURL(frontendBaseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(frontendBaseURL), "/")
	if base == "" {
		return "/home"
	}
	return base + "/home"
}

func sanitizeReturnTo(raw, frontendBaseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(frontendBaseURL), "/")
	fallback := defaultPostLoginURL(frontendBaseURL)
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") && !strings.HasPrefix(trimmed, "/\\") {
		if base != "" {
			return base + trimmed
		}
		return trimmed
	}
	parsedTarget, err1 := url.Parse(trimmed)
	parsedBase, err2 := url.Parse(base)
	if err1 == nil && err2 == nil &&
		parsedTarget.Scheme != "" &&
		strings.EqualFold(parsedTarget.Scheme, parsedBase.Scheme) &&
		strings.EqualFold(parsedTarget.Host, parsedBase.Host) {
		return trimmed
	}
	return fallback
}
