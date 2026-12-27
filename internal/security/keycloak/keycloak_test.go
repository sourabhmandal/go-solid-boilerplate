package keycloak

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-backend-template/internal/config"
	"go-backend-template/internal/security"

	"github.com/Nerzal/gocloak/v13"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
)

func signTestRS256JWT(t *testing.T, priv *rsa.PrivateKey, payload map[string]interface{}) string {
	t.Helper()
	headerBytes, _ := json.Marshal(map[string]string{
		"alg": "RS256",
		"typ": "JWT",
	})
	payloadBytes, _ := json.Marshal(payload)

	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("failed to sign test JWT: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestVerifierAccessTokenAndRejectIDOrRefreshToken(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate RSA key: %v", err)
	}

	issuer := "https://auth.example.com/realms/tenant-a"
	keySet := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{privKey.Public()}}
	verifier := NewVerifier(context.Background(), VerifierConfig{
		Issuer: issuer,
		KeySet: keySet,
	})

	t.Run("valid Bearer access token maps to Principal with realm roles", func(t *testing.T) {
		rawToken := signTestRS256JWT(t, privKey, map[string]interface{}{
			"iss":                issuer,
			"sub":                "kc-user-42",
			"aud":                "account",
			"azp":                "app-authn",
			"typ":                "Bearer",
			"exp":                time.Now().Add(time.Hour).Unix(),
			"iat":                time.Now().Unix(),
			"email":              "user@example.com",
			"name":               "Jane Doe",
			"preferred_username": "janedoe",
			"email_verified":     true,
			"realm_access": map[string]interface{}{
				"roles": []string{"USER", "default-roles-tenant-a", "offline_access", "uma_authorization"},
			},
		})

		principal, claims, err := verifier.VerifyAccessToken(context.Background(), rawToken)
		if err != nil {
			t.Fatalf("unexpected VerifyAccessToken error: %v", err)
		}
		if principal.UserID != "kc-user-42" || principal.Role != "USER" || principal.Realm != "tenant-a" {
			t.Errorf("unexpected principal: %+v", principal)
		}
		if principal.AccessToken != rawToken || claims.PreferredUsername != "janedoe" {
			t.Errorf("expected AccessToken and claims populated")
		}
	})

	t.Run("ID token rejected by VerifyAccessToken", func(t *testing.T) {
		idToken := signTestRS256JWT(t, privKey, map[string]interface{}{
			"iss": issuer,
			"sub": "kc-user-42",
			"typ": "ID",
			"exp": time.Now().Add(time.Hour).Unix(),
			"iat": time.Now().Unix(),
		})
		if _, _, err := verifier.VerifyAccessToken(context.Background(), idToken); !errors.Is(err, ErrWrongTokenType) {
			t.Errorf("expected ErrWrongTokenType, got %v", err)
		}
	})

	t.Run("Refresh token rejected by VerifyAccessToken", func(t *testing.T) {
		refreshToken := signTestRS256JWT(t, privKey, map[string]interface{}{
			"iss": issuer,
			"sub": "kc-user-42",
			"typ": "Refresh",
			"exp": time.Now().Add(time.Hour).Unix(),
			"iat": time.Now().Unix(),
		})
		if _, _, err := verifier.VerifyAccessToken(context.Background(), refreshToken); !errors.Is(err, ErrWrongTokenType) {
			t.Errorf("expected ErrWrongTokenType, got %v", err)
		}
	})

	t.Run("Unknown realm rejected without caching verifier", func(t *testing.T) {
		unknownToken := signTestRS256JWT(t, privKey, map[string]interface{}{
			"iss": "https://auth.example.com/realms/untrusted-realm",
			"sub": "kc-user-42",
			"typ": "Bearer",
			"exp": time.Now().Add(time.Hour).Unix(),
			"iat": time.Now().Unix(),
		})
		if _, _, err := verifier.VerifyAccessToken(context.Background(), unknownToken); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("expected ErrInvalidToken, got %v", err)
		}
		verifier.mu.RLock()
		_, cached := verifier.realmVerifier["untrusted-realm"]
		verifier.mu.RUnlock()
		if cached {
			t.Errorf("expected untrusted realm not to be cached")
		}
	})
}

func TestProviderHasPermissionUMADecision(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate RSA key: %v", err)
	}
	keySet := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{privKey.Public()}}

	kcServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/realms/tenant-a/protocol/openid-connect/token" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-access-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_token"}`))
			return
		}
		_ = r.ParseForm()
		perm := r.FormValue("permission")
		w.Header().Set("Content-Type", "application/json")
		if perm == "user#read" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"result":true}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"access_denied","error_description":"not_authorized"}`))
	}))
	defer kcServer.Close()

	provider := NewProvider(&config.Config{
		KeycloakBaseURL:       kcServer.URL,
		KeycloakAuthzClientID: "authz",
		ServiceAccounts: map[string]config.ServiceAccountCredential{
			"tenant-a": {ClientID: "app-authn", ClientSecret: "secret"},
		},
	}, WithKeySet(keySet))

	principal := security.Principal{
		UserID:      "u-1",
		Role:        "USER",
		Realm:       "tenant-a",
		AccessToken: "test-access-token",
	}

	if allowed, err := provider.HasPermission(context.Background(), principal, "user#read"); err != nil || !allowed {
		t.Fatalf("expected user#read allowed, got allowed=%v err=%v", allowed, err)
	}
	if allowed, err := provider.HasPermission(context.Background(), principal, "user#delete"); err != nil || allowed {
		t.Fatalf("expected user#delete denied without error, got allowed=%v err=%v", allowed, err)
	}
}

func TestMiddlewareRefreshOnUMAInvalidGrant(t *testing.T) {
	gin.SetMode(gin.TestMode)

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate RSA key: %v", err)
	}
	keySet := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{privKey.Public()}}

	var serverURL, staleToken, freshToken, refreshToken string
	kcServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch r.FormValue("grant_type") {
		case "urn:ietf:params:oauth:grant-type:uma-ticket":
			if r.Header.Get("Authorization") == "Bearer "+staleToken {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Invalid bearer token"}`))
				return
			}
			if r.Header.Get("Authorization") == "Bearer "+freshToken {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"result":true}`))
				return
			}
			w.WriteHeader(http.StatusForbidden)
		case "refresh_token":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token":       freshToken,
				"refresh_token":      "rotated-refresh",
				"token_type":         "Bearer",
				"expires_in":         3600,
				"refresh_expires_in": 3600,
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer kcServer.Close()
	serverURL = kcServer.URL

	issuer := serverURL + "/realms/tenant-a"
	now := time.Now()
	staleToken = signTestRS256JWT(t, privKey, map[string]interface{}{
		"iss": issuer, "sub": "u-1", "typ": "Bearer", "exp": now.Add(time.Hour).Unix(), "iat": now.Unix(),
	})
	freshToken = signTestRS256JWT(t, privKey, map[string]interface{}{
		"iss": issuer, "sub": "u-1", "typ": "Bearer", "exp": now.Add(2 * time.Hour).Unix(), "iat": now.Unix(),
	})
	refreshToken = signTestRS256JWT(t, privKey, map[string]interface{}{
		"iss": issuer, "sub": "u-1", "typ": "Refresh", "exp": now.Add(2 * time.Hour).Unix(), "iat": now.Unix(),
	})

	provider := NewProvider(&config.Config{
		KeycloakBaseURL:       serverURL,
		KeycloakAuthzClientID: "authz",
		FrontendBaseURL:       "http://localhost:3000",
		BackendBaseURL:        "http://localhost:8000",
		ServiceAccounts: map[string]config.ServiceAccountCredential{
			"tenant-a": {ClientID: "app-authn", ClientSecret: "secret"},
		},
	}, WithKeySet(keySet))

	mw := security.NewMiddleware(provider, provider)
	r := gin.New()
	r.GET("/api/users", mw.RequireAuth(), mw.RequirePermission("user#list"), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	req.AddCookie(&http.Cookie{Name: config.CookieAccessToken, Value: staleToken})
	req.AddCookie(&http.Cookie{Name: config.CookieRefreshToken, Value: refreshToken})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 after transparent cookie refresh, got %d: %s", w.Code, w.Body.String())
	}
}

func TestMapKeycloakUserToDetailDefaultsToGuest(t *testing.T) {
	systemRoles := []string{"default-roles-template", "offline_access", "uma_authorization"}
	mapped := MapKeycloakUserToDetail(&gocloak.User{
		ID:         gocloak.StringP("u-guest"),
		Username:   gocloak.StringP("guestuser"),
		Email:      gocloak.StringP("guest@example.com"),
		RealmRoles: &systemRoles,
	})
	if mapped.Role != "GUEST" {
		t.Fatalf("expected default fallback role GUEST, got %q", mapped.Role)
	}
	if len(mapped.Roles) != 1 || mapped.Roles[0] != "GUEST" {
		t.Fatalf("expected Roles [GUEST], got %v", mapped.Roles)
	}
}

func TestServiceAccountManagerResolvesRealmFromOriginContext(t *testing.T) {
	kcServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok {
			_ = r.ParseForm()
			user = r.FormValue("client_id")
			pass = r.FormValue("client_secret")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/realms/tenant-a/protocol/openid-connect/token":
			if user != "sa-client-a" || pass != "sa-secret-a" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token": "sa-token-a",
				"token_type":   "Bearer",
				"expires_in":   300,
			})
		case "/realms/tenant-b/protocol/openid-connect/token":
			if user != "sa-client-b" || pass != "sa-secret-b" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token": "sa-token-b",
				"token_type":   "Bearer",
				"expires_in":   300,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer kcServer.Close()

	cfg := &config.Config{
		KeycloakBaseURL: kcServer.URL,
		ServiceAccounts: map[string]config.ServiceAccountCredential{
			"tenant-a": {ClientID: "sa-client-a", ClientSecret: "sa-secret-a"},
			"tenant-b": {ClientID: "sa-client-b", ClientSecret: "sa-secret-b"},
		},
	}

	mgr := NewServiceAccountManager(cfg, nil)

	// Origin-resolved realm selects tenant-b credentials even before Principal exists
	ctxB := security.ContextWithRealm(context.Background(), "tenant-b")
	if gotRealm := mgr.Realm(ctxB); gotRealm != "tenant-b" {
		t.Fatalf("expected Realm(ctxB)=tenant-b, got %q", gotRealm)
	}
	tokB, err := mgr.GetServiceAccountToken(ctxB)
	if err != nil || tokB != "sa-token-b" {
		t.Fatalf("expected sa-token-b, got %q err=%v", tokB, err)
	}

	// Non-browser Principal fallback selects tenant-a credentials
	ctxPrincipalA := security.ContextWithPrincipal(context.Background(), security.Principal{
		UserID: "u-1",
		Realm:  "tenant-a",
	})
	tokA, err := mgr.GetServiceAccountToken(ctxPrincipalA)
	if err != nil || tokA != "sa-token-a" {
		t.Fatalf("expected sa-token-a, got %q err=%v", tokA, err)
	}

	// Mismatched origin realm vs Principal realm fails fast
	ctxConflict := security.ContextWithPrincipal(
		security.ContextWithRealm(context.Background(), "tenant-a"),
		security.Principal{UserID: "u-1", Realm: "tenant-b"},
	)
	if got := mgr.Realm(ctxConflict); got != "" {
		t.Fatalf("expected empty Realm on origin/principal conflict, got %q", got)
	}
	// Cross-realm Logout attempt must return ErrRealmMismatch WITHOUT evicting a warm refreshCache entry
	p := NewProvider(cfg)
	fakeRefresh := signTestRS256JWT(t, func() *rsa.PrivateKey {
		k, _ := rsa.GenerateKey(rand.Reader, 2048)
		return k
	}(), map[string]interface{}{
		"iss": kcServer.URL + "/realms/tenant-b",
		"sub": "u-b",
		"typ": "Refresh",
		"exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Unix(),
	})
	cacheKey := "tenant-b:" + hashRefreshToken(fakeRefresh)
	p.refreshMu.Lock()
	p.refreshCache = map[string]cachedCookieRefresh{
		cacheKey: {
			jwt:       &gocloak.JWT{AccessToken: "cached-access"},
			principal: security.Principal{UserID: "u-b", Realm: "tenant-b"},
			expiresAt: time.Now().Add(time.Minute),
		},
	}
	p.refreshMu.Unlock()

	ctxOriginA := security.ContextWithRealm(context.Background(), "tenant-a")
	if err := p.Logout(ctxOriginA, fakeRefresh); !errors.Is(err, ErrRealmMismatch) {
		t.Fatalf("expected ErrRealmMismatch on cross-realm Logout, got %v", err)
	}
	p.refreshMu.Lock()
	_, stillCached := p.refreshCache[cacheKey]
	p.refreshMu.Unlock()
	if !stillCached {
		t.Fatal("expected cross-realm Logout not to evict victim realm's refreshCache entry")
	}
}
