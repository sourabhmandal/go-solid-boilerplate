package keycloak

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go-backend-template/internal/config"
	"go-backend-template/internal/security"

	"github.com/Nerzal/gocloak/v13"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
)

const (
	cookieRefreshGraceTTL  = 5 * time.Second
	cookieRefreshTimeout   = 10 * time.Second
	cookieRefreshMaxCached = 1000
)

type cachedPermDecision struct {
	allowed   bool
	expiresAt time.Time
}

type cachedCookieRefresh struct {
	jwt       *gocloak.JWT
	principal security.Principal
	expiresAt time.Time
}

type cookieRefreshFlight struct {
	done           chan struct{}
	jwt            *gocloak.JWT
	principal      security.Principal
	err            error
	clearOnFailure bool
}

type cachedUserMeta struct {
	roles     []string
	expiresAt time.Time
}

// Option configures optional dependencies on Provider (such as custom KeySet in tests).
type Option func(*Provider)

// WithKeySet overrides the remote JWKS KeySet with a custom oidc.KeySet.
func WithKeySet(ks oidc.KeySet) Option {
	return func(p *Provider) {
		p.keySet = ks
	}
}

// WithRealmResolver attaches a database-backed origin-to-realm resolver to Provider
// so OAuth2 callback validation can verify the sealed FrontendOrigin mapping.
func WithRealmResolver(resolver *security.RealmResolver) Option {
	return func(p *Provider) {
		p.realmResolver = resolver
	}
}

// Provider encapsulates Keycloak OIDC/OAuth2 operations, JWKS token verification,
// UMA authorization decisions, and GoCloak Admin API interactions.
type Provider struct {
	cfg             *config.Config
	gocloakClient   *gocloak.GoCloak
	keySet          oidc.KeySet
	verifier        *Verifier
	serviceAccount  ServiceAccountProvider
	realmResolver   *security.RealmResolver
	permCache       sync.Map
	permCacheWrites atomic.Int64
	userMetaCache   sync.Map
	refreshMu       sync.Mutex
	refreshInflight map[string]*cookieRefreshFlight
	refreshCache    map[string]cachedCookieRefresh
}

// NewProvider initializes a new Keycloak Provider using GoCloak, go-oidc, and golang.org/x/oauth2.
func NewProvider(cfg *config.Config, opts ...Option) *Provider {
	if cfg == nil {
		panic("Config is required to initialize Keycloak Provider")
	}

	baseURL := config.NormalizeKeycloakBaseURL(cfg.KeycloakBaseURL)
	if baseURL == "" {
		panic("KEYCLOAK_BASE_URL is required in configuration")
	}

	p := &Provider{
		cfg: cfg,
	}

	for _, opt := range opts {
		opt(p)
	}

	if p.gocloakClient == nil {
		p.gocloakClient = gocloak.NewClient(baseURL)
	}

	allowedRealms := make(map[string]struct{}, len(cfg.ServiceAccounts))
	for realm := range cfg.ServiceAccounts {
		if trimmed := strings.TrimSpace(realm); trimmed != "" {
			allowedRealms[trimmed] = struct{}{}
		}
	}

	p.verifier = NewVerifier(context.Background(), VerifierConfig{
		BaseURL:       baseURL,
		KeySet:        p.keySet,
		AllowedRealms: allowedRealms,
	})

	p.serviceAccount = NewServiceAccountManager(cfg, p.gocloakClient)

	return p
}

func (p *Provider) resolveRealmAndCredentials(ctx context.Context, tokens ...string) (string, config.ServiceAccountCredential, error) {
	ctxRealm, err := resolveContextRealm(ctx)
	if err != nil {
		return "", config.ServiceAccountCredential{}, err
	}

	var tokenRealm string
	for _, tok := range tokens {
		if r := ExtractRealmFromRawJWT(tok); r != "" {
			tokenRealm = r
			break
		}
	}
	if ctxRealm != "" && tokenRealm != "" && !strings.EqualFold(ctxRealm, tokenRealm) {
		return "", config.ServiceAccountCredential{}, fmt.Errorf("%w: origin realm %q != token realm %q", ErrRealmMismatch, ctxRealm, tokenRealm)
	}

	targetRealm := ctxRealm
	if targetRealm == "" {
		targetRealm = tokenRealm
	}
	if targetRealm == "" {
		return "", config.ServiceAccountCredential{}, fmt.Errorf("keycloak realm could not be resolved from token or request context")
	}
	cred, ok := p.cfg.GetServiceAccount(targetRealm)
	if !ok {
		return targetRealm, config.ServiceAccountCredential{}, fmt.Errorf("service account credentials for realm %q not found", targetRealm)
	}
	return targetRealm, cred, nil
}

// OAuth2Config constructs a standard golang.org/x/oauth2 Config for the given redirectURI and realm.
func (p *Provider) OAuth2Config(redirectURI, realm string) (*oauth2.Config, error) {
	if redirectURI == "" {
		redirectURI = p.cfg.KeycloakRedirectURI()
	}
	targetRealm := strings.TrimSpace(realm)
	if targetRealm == "" {
		return nil, fmt.Errorf("keycloak realm is required")
	}
	cred, ok := p.cfg.GetServiceAccount(targetRealm)
	if !ok {
		return nil, fmt.Errorf("service account credentials for realm %q not found", targetRealm)
	}
	authURL := p.cfg.KeycloakAuthURL(targetRealm)
	tokenURL := p.cfg.KeycloakTokenURL(targetRealm)
	if authURL == "" || tokenURL == "" {
		return nil, fmt.Errorf("keycloak OIDC endpoints could not be resolved for realm %q", targetRealm)
	}
	return &oauth2.Config{
		ClientID:     strings.TrimSpace(cred.ClientID),
		ClientSecret: strings.TrimSpace(cred.ClientSecret),
		RedirectURL:  redirectURI,
		Endpoint: oauth2.Endpoint{
			AuthURL:   authURL,
			TokenURL:  tokenURL,
			AuthStyle: oauth2.AuthStyleInHeader,
		},
		Scopes: []string{oidc.ScopeOpenID, "profile", "email"},
	}, nil
}

// AuthCodeURL builds the Keycloak OIDC authorization URL with PKCE S256 challenge.
func (p *Provider) AuthCodeURL(state, redirectURI, codeVerifier, idpHint, prompt, loginHint, realm string) (string, error) {
	oauthCfg, err := p.OAuth2Config(redirectURI, realm)
	if err != nil {
		return "", err
	}

	authOpts := []oauth2.AuthCodeOption{
		oauth2.S256ChallengeOption(codeVerifier),
	}
	if idpHint != "" {
		authOpts = append(authOpts, oauth2.SetAuthURLParam("kc_idp_hint", idpHint))
	}
	if prompt != "" {
		authOpts = append(authOpts, oauth2.SetAuthURLParam("prompt", prompt))
	}
	if loginHint != "" {
		authOpts = append(authOpts, oauth2.SetAuthURLParam("login_hint", loginHint))
	}

	return oauthCfg.AuthCodeURL(state, authOpts...), nil
}

// ExchangeAuthorizationCode exchanges an authorization code (and optional PKCE S256 verifier)
// for Keycloak tokens using standard OAuth2 / GoCloak APIs.
func (p *Provider) ExchangeAuthorizationCode(ctx context.Context, code, redirectURI, codeVerifier, realm string) (*gocloak.JWT, error) {
	targetRealm := strings.TrimSpace(realm)
	if targetRealm == "" {
		return nil, fmt.Errorf("keycloak realm is required")
	}
	cred, ok := p.cfg.GetServiceAccount(targetRealm)
	if !ok {
		return nil, fmt.Errorf("service account credentials for realm %q not found", targetRealm)
	}

	if strings.TrimSpace(codeVerifier) == "" {
		grantType := "authorization_code"
		jwt, err := p.gocloakClient.GetToken(ctx, targetRealm, gocloak.TokenOptions{
			ClientID:     &cred.ClientID,
			ClientSecret: &cred.ClientSecret,
			GrantType:    &grantType,
			Code:         &code,
			RedirectURI:  &redirectURI,
		})
		if err != nil {
			return nil, err
		}
		if jwt == nil || jwt.AccessToken == "" {
			return nil, fmt.Errorf("keycloak token endpoint returned empty access_token")
		}
		return jwt, nil
	}

	oauthCfg, err := p.OAuth2Config(redirectURI, targetRealm)
	if err != nil {
		return nil, err
	}
	token, err := oauthCfg.Exchange(ctx, code, oauth2.VerifierOption(codeVerifier))
	if err != nil {
		return nil, err
	}
	if token == nil || token.AccessToken == "" {
		return nil, fmt.Errorf("keycloak token endpoint returned empty access_token")
	}

	jwt := &gocloak.JWT{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		TokenType:    token.TokenType,
	}
	if !token.Expiry.IsZero() {
		if secs := int(time.Until(token.Expiry).Seconds()); secs > 0 {
			jwt.ExpiresIn = secs
		}
	}
	if idToken, ok := token.Extra("id_token").(string); ok {
		jwt.IDToken = idToken
	}
	if sessionState, ok := token.Extra("session_state").(string); ok {
		jwt.SessionState = sessionState
	}
	if scope, ok := token.Extra("scope").(string); ok {
		jwt.Scope = scope
	}
	if refExp, ok := extractIntExtra(token, "refresh_expires_in"); ok {
		jwt.RefreshExpiresIn = refExp
	}
	if expIn, ok := extractIntExtra(token, "expires_in"); ok && expIn > 0 {
		jwt.ExpiresIn = expIn
	}

	return jwt, nil
}

// VerifyAccessToken validates a raw Keycloak access token against JWKS and returns the Principal.
func (p *Provider) VerifyAccessToken(ctx context.Context, rawToken string) (security.Principal, *Claims, error) {
	return p.verifier.VerifyAccessToken(ctx, rawToken)
}

// Authenticate satisfies security.Authenticator by verifying a raw access token statelessly against Keycloak JWKS.
func (p *Provider) Authenticate(ctx context.Context, credential string) (security.Principal, error) {
	trimmed := strings.TrimSpace(credential)
	if trimmed == "" {
		return security.Principal{}, security.ErrUnauthenticated
	}
	principal, _, err := p.VerifyAccessToken(ctx, trimmed)
	if err != nil || !principal.IsAuthenticated() {
		return security.Principal{}, security.ErrUnauthenticated
	}
	return principal, nil
}

// AuthenticateRequest satisfies security.RequestAuthenticator:
// 1. Verifies Authorization: Bearer <access_token> header against JWKS.
// 2. Verifies access_token cookie against JWKS.
// 3. Falls back to refresh_token cookie, exchanging it with Keycloak and rotating the HttpOnly cookies.
func (p *Provider) AuthenticateRequest(c *gin.Context) (security.Principal, error) {
	if c == nil || c.Request == nil {
		return security.Principal{}, security.ErrUnauthenticated
	}
	ctx := c.Request.Context()
	ctxRealm, hasCtxRealm := security.RealmFromContext(ctx)

	if authHeader := strings.TrimSpace(c.GetHeader("Authorization")); strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		rawToken := strings.TrimSpace(authHeader[7:])
		if hasCtxRealm {
			if tokRealm := ExtractRealmFromRawJWT(rawToken); tokRealm != "" && !strings.EqualFold(ctxRealm, tokRealm) {
				return security.Principal{}, ErrRealmMismatch
			}
		}
		if principal, _, err := p.VerifyAccessToken(ctx, rawToken); err == nil && principal.IsAuthenticated() {
			return principal, nil
		}
	}

	if accessCookie, err := c.Request.Cookie(config.CookieAccessToken); err == nil && strings.TrimSpace(accessCookie.Value) != "" {
		rawToken := strings.TrimSpace(accessCookie.Value)
		if hasCtxRealm {
			if tokRealm := ExtractRealmFromRawJWT(rawToken); tokRealm != "" && !strings.EqualFold(ctxRealm, tokRealm) {
				return security.Principal{}, ErrRealmMismatch
			}
		}
		if principal, _, err := p.VerifyAccessToken(ctx, rawToken); err == nil && principal.IsAuthenticated() {
			return principal, nil
		}
	}

	return p.RefreshFromCookie(c)
}

func hashRefreshToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func refreshCacheKey(realmScope, token string) string {
	trimmedRealm := strings.ToLower(strings.TrimSpace(realmScope))
	if trimmedRealm == "" {
		trimmedRealm = "_"
	}
	return trimmedRealm + ":" + hashRefreshToken(token)
}

// InvalidateRefreshCache removes any recently cached cookie-refresh result for the given refresh token across realms.
func (p *Provider) InvalidateRefreshCache(refreshToken string) {
	trimmed := strings.TrimSpace(refreshToken)
	if trimmed == "" {
		return
	}
	suffix := ":" + hashRefreshToken(trimmed)
	p.refreshMu.Lock()
	for k := range p.refreshCache {
		if strings.HasSuffix(k, suffix) {
			delete(p.refreshCache, k)
		}
	}
	p.refreshMu.Unlock()
}

// RefreshFromCookie exchanges the refresh_token cookie with Keycloak and rotates the HttpOnly auth cookies.
// Concurrent requests presenting the same refresh_token share a single Keycloak token exchange and brief
// grace cache so single-use refresh-token rotation cannot race and log the user out.
func (p *Provider) RefreshFromCookie(c *gin.Context) (security.Principal, error) {
	if c == nil || c.Request == nil {
		return security.Principal{}, security.ErrUnauthenticated
	}
	ctx := c.Request.Context()
	refreshCookie, err := c.Request.Cookie(config.CookieRefreshToken)
	if err != nil || strings.TrimSpace(refreshCookie.Value) == "" {
		if accessCookie, acErr := c.Request.Cookie(config.CookieAccessToken); acErr == nil && strings.TrimSpace(accessCookie.Value) != "" {
			if _, hasOriginRealm := security.RealmFromContext(ctx); !hasOriginRealm {
				ClearAuthCookies(c, p.cfg)
			} else if tokRealm := ExtractRealmFromRawJWT(accessCookie.Value); tokRealm == "" {
				ClearAuthCookies(c, p.cfg)
			} else if ctxRealm, _ := security.RealmFromContext(ctx); strings.EqualFold(ctxRealm, tokRealm) {
				ClearAuthCookies(c, p.cfg)
			} else {
				return security.Principal{}, ErrRealmMismatch
			}
		}
		return security.Principal{}, security.ErrUnauthenticated
	}

	refreshToken := strings.TrimSpace(refreshCookie.Value)
	ctxRealm, hasCtxRealm := security.RealmFromContext(ctx)
	tokenRealm := ExtractRealmFromRawJWT(refreshToken)
	if hasCtxRealm && tokenRealm != "" && !strings.EqualFold(ctxRealm, tokenRealm) {
		return security.Principal{}, ErrRealmMismatch
	}
	realmScope := ctxRealm
	if realmScope == "" {
		realmScope = tokenRealm
	}
	tokenKey := refreshCacheKey(realmScope, refreshToken)

	p.refreshMu.Lock()
	if p.refreshInflight == nil {
		p.refreshInflight = make(map[string]*cookieRefreshFlight)
	}
	if p.refreshCache == nil {
		p.refreshCache = make(map[string]cachedCookieRefresh)
	}

	if cached, ok := p.refreshCache[tokenKey]; ok {
		if time.Now().Before(cached.expiresAt) {
			p.refreshMu.Unlock()
			if hasCtxRealm && cached.principal.Realm != "" && !strings.EqualFold(ctxRealm, cached.principal.Realm) {
				return security.Principal{}, ErrRealmMismatch
			}
			SetAuthCookies(c, p.cfg, cached.jwt)
			return cached.principal, nil
		}
		delete(p.refreshCache, tokenKey)
	}

	if flight, ok := p.refreshInflight[tokenKey]; ok {
		p.refreshMu.Unlock()
		select {
		case <-flight.done:
		case <-ctx.Done():
			return security.Principal{}, security.ErrUnauthenticated
		}
		if flight.err != nil {
			if flight.clearOnFailure {
				ClearAuthCookies(c, p.cfg)
			}
			return security.Principal{}, flight.err
		}
		if hasCtxRealm && flight.principal.Realm != "" && !strings.EqualFold(ctxRealm, flight.principal.Realm) {
			return security.Principal{}, ErrRealmMismatch
		}
		SetAuthCookies(c, p.cfg, flight.jwt)
		return flight.principal, nil
	}

	flight := &cookieRefreshFlight{done: make(chan struct{})}
	p.refreshInflight[tokenKey] = flight
	p.refreshMu.Unlock()

	var (
		newJWT         *gocloak.JWT
		principal      security.Principal
		flightErr      error
		clearOnFailure bool
	)
	defer func() {
		flight.jwt = newJWT
		flight.principal = principal
		flight.err = flightErr
		flight.clearOnFailure = clearOnFailure

		p.refreshMu.Lock()
		if flightErr == nil && newJWT != nil {
			now := time.Now()
			if len(p.refreshCache) >= cookieRefreshMaxCached {
				for k, v := range p.refreshCache {
					if !now.Before(v.expiresAt) {
						delete(p.refreshCache, k)
					}
				}
			}
			p.refreshCache[tokenKey] = cachedCookieRefresh{
				jwt:       newJWT,
				principal: principal,
				expiresAt: now.Add(cookieRefreshGraceTTL),
			}
		}
		delete(p.refreshInflight, tokenKey)
		p.refreshMu.Unlock()
		close(flight.done)
	}()

	// Detach from the first caller's cancellation so an aborted request does not fail waiting siblings.
	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cookieRefreshTimeout)
	defer cancel()

	newJWT, err = p.RefreshToken(refreshCtx, refreshToken)
	if err != nil || newJWT == nil || strings.TrimSpace(newJWT.AccessToken) == "" {
		if errors.Is(err, ErrRealmMismatch) {
			flightErr = ErrRealmMismatch
			return security.Principal{}, ErrRealmMismatch
		}
		flightErr = security.ErrUnauthenticated
		clearOnFailure = isPermanentRefreshRejection(err)
		if clearOnFailure {
			ClearAuthCookies(c, p.cfg)
		}
		return security.Principal{}, security.ErrUnauthenticated
	}
	if newJWT.RefreshToken == "" {
		newJWT.RefreshToken = refreshToken
	}

	principal, _, vErr := p.VerifyTokenBundle(refreshCtx, newJWT)
	if vErr != nil || !principal.IsAuthenticated() {
		flightErr = security.ErrUnauthenticated
		clearOnFailure = true
		ClearAuthCookies(c, p.cfg)
		return security.Principal{}, security.ErrUnauthenticated
	}
	if hasCtxRealm && principal.Realm != "" && !strings.EqualFold(ctxRealm, principal.Realm) {
		flightErr = ErrRealmMismatch
		return security.Principal{}, ErrRealmMismatch
	}

	principal.AccessToken = newJWT.AccessToken
	SetAuthCookies(c, p.cfg, newJWT)
	return principal, nil
}

func isPermanentRefreshRejection(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *gocloak.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code == http.StatusBadRequest || apiErr.Code == http.StatusUnauthorized
	}
	return false
}

// VerifyIDToken validates a raw Keycloak OIDC ID token and returns the Principal.
func (p *Provider) VerifyIDToken(ctx context.Context, rawToken string) (security.Principal, *Claims, error) {
	return p.verifier.VerifyIDToken(ctx, rawToken)
}

// VerifyTokenBundle validates the token response from Keycloak (AccessToken and optional IDToken)
// and merges identity and role claims into a single security.Principal.
func (p *Provider) VerifyTokenBundle(ctx context.Context, jwt *gocloak.JWT) (security.Principal, *Claims, error) {
	if jwt == nil || strings.TrimSpace(jwt.AccessToken) == "" {
		return security.Principal{}, nil, ErrInvalidToken
	}

	principal, claims, err := p.VerifyAccessToken(ctx, jwt.AccessToken)
	if err != nil {
		if jwt.IDToken != "" {
			if idPrincipal, idClaims, idErr := p.VerifyIDToken(ctx, jwt.IDToken); idErr == nil {
				idPrincipal.AccessToken = strings.TrimSpace(jwt.AccessToken)
				return idPrincipal, idClaims, nil
			}
		}
		return security.Principal{}, nil, err
	}

	if jwt.IDToken != "" {
		if idPrincipal, idClaims, idErr := p.VerifyIDToken(ctx, jwt.IDToken); idErr == nil {
			if principal.Email == "" {
				principal.Email = idPrincipal.Email
				principal.EmailVerified = idPrincipal.EmailVerified
			}
			if principal.Name == "" {
				principal.Name = idPrincipal.Name
			}
			if principal.Username == "" {
				principal.Username = idPrincipal.Username
			}
			if principal.Picture == "" {
				principal.Picture = idPrincipal.Picture
			}
			if principal.Role == "" && idPrincipal.Role != "" {
				principal.Role = idPrincipal.Role
			}
			if len(principal.Roles) == 0 && len(idPrincipal.Roles) > 0 {
				principal.Roles = idPrincipal.Roles
			}
			if principal.Phone == "" && idPrincipal.Phone != "" {
				principal.Phone = idPrincipal.Phone
			}
			if principal.Realm == "" && idPrincipal.Realm != "" {
				principal.Realm = idPrincipal.Realm
			}
			if claims.SessionState == "" && idClaims != nil && idClaims.SessionState != "" {
				claims.SessionState = idClaims.SessionState
			}
		}
	}

	return principal, claims, nil
}

// RefreshToken exchanges a refresh token for a new token bundle via GoCloak's RefreshToken API.
func (p *Provider) RefreshToken(ctx context.Context, refreshToken string, realm ...string) (*gocloak.JWT, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return nil, ErrInvalidToken
	}
	var explicitRealm string
	if len(realm) > 0 {
		explicitRealm = strings.TrimSpace(realm[0])
	}
	var targetRealm string
	var cred config.ServiceAccountCredential
	var err error
	if explicitRealm != "" {
		targetRealm = explicitRealm
		var ok bool
		cred, ok = p.cfg.GetServiceAccount(targetRealm)
		if !ok {
			return nil, fmt.Errorf("service account credentials for realm %q not found", targetRealm)
		}
	} else {
		targetRealm, cred, err = p.resolveRealmAndCredentials(ctx, refreshToken)
		if err != nil {
			return nil, err
		}
	}
	return p.gocloakClient.RefreshToken(
		ctx,
		refreshToken,
		cred.ClientID,
		cred.ClientSecret,
		targetRealm,
	)
}

// Logout terminates the Keycloak session associated with the given refresh token via GoCloak's Logout API.
func (p *Provider) Logout(ctx context.Context, refreshToken string, realm ...string) error {
	if strings.TrimSpace(refreshToken) == "" || p.gocloakClient == nil {
		return nil
	}
	var explicitRealm string
	if len(realm) > 0 {
		explicitRealm = strings.TrimSpace(realm[0])
	}
	var targetRealm string
	var cred config.ServiceAccountCredential
	var err error
	if explicitRealm != "" {
		targetRealm = explicitRealm
		var ok bool
		cred, ok = p.cfg.GetServiceAccount(targetRealm)
		if !ok {
			return fmt.Errorf("service account credentials for realm %q not found", targetRealm)
		}
	} else {
		targetRealm, cred, err = p.resolveRealmAndCredentials(ctx, refreshToken)
		if err != nil {
			return err
		}
	}
	p.InvalidateRefreshCache(refreshToken)
	return p.gocloakClient.Logout(
		ctx,
		cred.ClientID,
		cred.ClientSecret,
		targetRealm,
		refreshToken,
	)
}

// GetUserInfo proxies to the Keycloak OIDC UserInfo endpoint using the caller's access token.
func (p *Provider) GetUserInfo(ctx context.Context, accessToken string) (*gocloak.UserInfo, error) {
	if strings.TrimSpace(accessToken) == "" {
		return nil, ErrInvalidToken
	}
	targetRealm := ExtractRealmFromRawJWT(accessToken)
	if targetRealm == "" {
		targetRealm = p.serviceAccount.Realm(ctx)
	}
	if targetRealm == "" {
		return nil, fmt.Errorf("realm could not be resolved from access token")
	}
	return p.gocloakClient.GetUserInfo(ctx, accessToken, targetRealm)
}

// GetUserByID fetches the full Keycloak user representation by ID via the realm's service account.
func (p *Provider) GetUserByID(ctx context.Context, userID string) (*gocloak.User, error) {
	trimmedID := strings.TrimSpace(userID)
	if trimmedID == "" {
		return nil, fmt.Errorf("user ID is required")
	}

	targetRealm := p.serviceAccount.Realm(ctx)
	if targetRealm == "" {
		return nil, fmt.Errorf("realm is not configured")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	token, err := p.serviceAccount.GetServiceAccountToken(reqCtx, targetRealm)
	if err != nil {
		return nil, err
	}

	return p.gocloakClient.GetUserByID(reqCtx, token, targetRealm, trimmedID)
}

func (p *Provider) storePermCache(key string, allowed bool) {
	if p.permCacheWrites.Add(1)%100 == 0 {
		now := time.Now()
		p.permCache.Range(func(k, value any) bool {
			if entry, ok := value.(cachedPermDecision); ok && now.After(entry.expiresAt) {
				p.permCache.Delete(k)
			}
			return true
		})
	}
	p.permCache.Store(key, cachedPermDecision{allowed: allowed, expiresAt: time.Now().Add(2 * time.Minute)})
}

// HasRole satisfies security.Authorizer.
func (p *Provider) HasRole(_ context.Context, principal security.Principal, role string) (bool, error) {
	if !principal.IsAuthenticated() {
		return false, nil
	}
	return principal.HasRole(role), nil
}

// HasPermission satisfies security.Authorizer by evaluating the UMA permission decision against Keycloak
// strictly using the authenticated user's access token.
func (p *Provider) HasPermission(ctx context.Context, principal security.Principal, permission string) (bool, error) {
	if !principal.IsAuthenticated() {
		return false, nil
	}
	userAccessToken := strings.TrimSpace(principal.AccessToken)
	if userAccessToken == "" {
		return false, nil
	}
	return p.CheckPermission(ctx, userAccessToken, permission, principal.Realm)
}

// CheckPermission evaluates a UMA permission decision (e.g. "resource#scope") against Keycloak
// using the user's access token via GoCloak's GetRequestingPartyPermissionDecision API.
func (p *Provider) CheckPermission(ctx context.Context, userAccessToken, permission string, realm ...string) (bool, error) {
	token := strings.TrimSpace(userAccessToken)
	perm := formatUMAPermission(permission)
	if token == "" || perm == "" {
		return false, nil
	}

	var targetRealm string
	if len(realm) > 0 {
		targetRealm = strings.TrimSpace(realm[0])
	}
	if targetRealm == "" {
		targetRealm = ExtractRealmFromRawJWT(token)
	}
	if targetRealm == "" {
		targetRealm = p.serviceAccount.Realm(ctx)
	}
	if targetRealm == "" {
		return false, fmt.Errorf("keycloak realm could not be resolved for permission check")
	}

	grantType := "urn:ietf:params:oauth:grant-type:uma-ticket"
	audience := strings.TrimSpace(p.cfg.KeycloakAuthzClientID)
	permissions := []string{perm}

	tokenHash := sha256.Sum256([]byte(token))
	cacheKey := hex.EncodeToString(tokenHash[:16]) + ":" + targetRealm + ":" + perm
	if val, ok := p.permCache.Load(cacheKey); ok {
		if entry, ok := val.(cachedPermDecision); ok && time.Now().Before(entry.expiresAt) {
			return entry.allowed, nil
		}
	}

	decision, err := p.gocloakClient.GetRequestingPartyPermissionDecision(
		ctx,
		token,
		targetRealm,
		gocloak.RequestingPartyTokenOptions{
			GrantType:   &grantType,
			Audience:    &audience,
			Permissions: &permissions,
		},
	)
	if err != nil {
		var apiErr *gocloak.APIError
		if errors.As(err, &apiErr) {
			if isUMAAuthError(apiErr) {
				slog.Warn("keycloak UMA permission check rejected token/session",
					"realm", targetRealm,
					"permission", perm,
					"status", apiErr.Code,
					"error", apiErr.Message,
				)
				return false, security.ErrUnauthenticated
			}
			if apiErr.Code == http.StatusForbidden {
				slog.Warn("keycloak UMA permission denied",
					"realm", targetRealm,
					"permission", perm,
					"status", apiErr.Code,
					"error", apiErr.Message,
				)
				p.storePermCache(cacheKey, false)
				return false, nil
			}
			if apiErr.Code == http.StatusBadRequest {
				slog.Warn("keycloak UMA permission check bad request",
					"realm", targetRealm,
					"permission", perm,
					"status", apiErr.Code,
					"error", apiErr.Message,
				)
				return false, nil
			}
		}
		return false, err
	}

	allowed := decision != nil && decision.Result != nil && *decision.Result
	p.storePermCache(cacheKey, allowed)
	return allowed, nil
}

func isUMAAuthError(apiErr *gocloak.APIError) bool {
	if apiErr == nil {
		return false
	}
	if apiErr.Code == http.StatusUnauthorized {
		return true
	}
	if apiErr.Code != http.StatusBadRequest && apiErr.Code != http.StatusForbidden {
		return false
	}
	msg := strings.ToLower(apiErr.Message)
	return strings.Contains(msg, "invalid_grant") ||
		strings.Contains(msg, "invalid_token") ||
		strings.Contains(msg, "bearer token") ||
		strings.Contains(msg, "not active") ||
		strings.Contains(msg, "expired") ||
		strings.Contains(msg, "session")
}

func formatUMAPermission(permission string) string {
	perm := strings.TrimSpace(permission)
	if perm == "" {
		return ""
	}
	if !strings.Contains(perm, "#") && strings.Contains(perm, ":") {
		return strings.Replace(perm, ":", "#", 1)
	}
	return perm
}

func extractIntExtra(token *oauth2.Token, key string) (int, bool) {
	if token == nil {
		return 0, false
	}
	val := token.Extra(key)
	switch v := val.(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	}
	return 0, false
}
