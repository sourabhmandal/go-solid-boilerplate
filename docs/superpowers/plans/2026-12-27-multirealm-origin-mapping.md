# Multi-Realm Origin Mapping & Middleware Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a read-only PostgreSQL `realm_origins` mapping table and middleware that resolves browser frontend origins to Keycloak realms (with Bearer JWT fallback for non-browser clients) and selects the matching multi-realm service account from `internal/config/service-accounts.json`.

**Architecture:** `pkg/schema/` defines the read-only `realm_origins` table and `sqlc` `SELECT` query (`ListActiveRealmOrigins`). `internal/security/realm_resolver.go` caches active `origin -> realm` mappings in memory (60s TTL) and exposes Gin middleware (`ResolveRealm`) that enforces origin-strict browser mapping, rejects cross-realm JWT/refresh tokens (`403 REALM_MISMATCH`), and feeds the resolved realm/origin into `CORSMiddleware`, OIDC login/callback/logout/cookies, and `serviceAccountManager`.

**Tech Stack:** Go 1.26, Gin, PostgreSQL (`pgx/v5`, `sqlc` v1.30, `golang-migrate`), GoCloak v13, `coreos/go-oidc/v3`.

**Spec:** `docs/superpowers/specs/2026-12-27-multirealm-origin-mapping-design.md`

## Global Constraints

- No `INSERT`/`UPDATE`/`DELETE` `sqlc` queries or HTTP mutation endpoints for `realm_origins` (read-only at runtime; guarded by DB trigger unless `app.allow_realm_origins_write = 'on'`).
- All new HTTP/middleware error responses must use `*core.AppError` via `internal/core/errors.go` and `core.RespondWithAppError` / `core.RespondWithError` (`snake_case` `ErrorDetailsResponseDTO`).
- Uppercase SQL keywords, explicit column lists (never `SELECT *`), and `make sqlc` regeneration for `internal/repository/`.
- No hard-coded fallback realms: browser requests with an unmapped `Origin`/`Referer` fail with `403 ORIGIN_NOT_ALLOWED`, and mapped realms missing from `cfg.ServiceAccounts` fail with `403 REALM_SERVICE_ACCOUNT_NOT_CONFIGURED`.
- Existing unit tests constructing `security.NewMiddleware(...)` or `router.New(...)` without a `RealmResolver` must continue passing without external Postgres dependencies.

## Review Focus

1. **Cross-realm token replay from a valid mapped browser origin:** Browser sends `Origin: https://app-a.example.com` (mapped to `tenant-a`) with a valid JWT or refresh cookie minted by `tenant-b` → must reject with `403 REALM_MISMATCH` on `RequireAuth`, `CheckAuth`, `POST /api/auth/refresh`, and `POST /api/auth/logout`.
2. **Origin normalization edge cases (`Origin: null`, trailing slashes, uppercase host, default ports `:443`/`:80`, path/query in `Referer`):** `https://App1.Example.com:443/dashboard?x=1` in `Referer` normalizes to `https://app1.example.com`; `Origin: null` (sandboxed iframe/file) is treated as an invalid browser origin and rejected with `403 ORIGIN_NOT_ALLOWED`.
3. **Top-level `GET /api/auth/login` navigation without `Origin` header:** Uses `Referer` or `redirect_uri` origin; if both `Origin`/`Referer` and an absolute `redirect_uri` are present with different origins (`Origin: https://app-a.com` + `redirect_uri=https://app-b.com/home`), rejects with `403 ORIGIN_MISMATCH`.
4. **Separate root domains for frontend (`https://app1.com`) and backend (`https://api.platform.com`):** `SetAuthCookies` / `SetStateCookie` must set `Domain=""` (host-only) and `SameSite=None` when `CookieSecure=true` so browsers do not drop cookies or block cross-site credentialed `fetch`.
5. **Transient DB error after initial cache load vs cold-start DB error:** If `ListActiveRealmOrigins` fails on cold start (no snapshot yet), return `503 SERVICE_UNAVAILABLE`; if a prior snapshot exists and refresh fails, serve the last known snapshot and log via `slog.Warn`.

---

### Task 1: Read-Only `realm_origins` Schema, Migration & `sqlc` Query

**Files:**
- Create: `pkg/schema/migrations/000002_realm_origins.up.sql`
- Create: `pkg/schema/migrations/000002_realm_origins.down.sql`
- Modify: `pkg/schema/schema.sql`
- Create: `pkg/schema/queries/realm_origins.sql`
- Generated (`make sqlc`): `internal/repository/models.go`, `internal/repository/querier.go`, `internal/repository/realm_origins.sql.go`
- Test: `internal/repository/realm_origins_test.go`

**Interfaces:**
- Produces:
  - `repository.ListActiveRealmOriginsRow{ Origin string, Realm string }`
  - `(*repository.Queries).ListActiveRealmOrigins(ctx context.Context) ([]*repository.ListActiveRealmOriginsRow, error)`

- [ ] **Step 1: Add migration `000002_realm_origins.up.sql`, `000002_realm_origins.down.sql`, update `pkg/schema/schema.sql`, and add `pkg/schema/queries/realm_origins.sql`**

Create `realm_origins` with columns `origin VARCHAR(255) PRIMARY KEY`, `realm VARCHAR(255) NOT NULL`, `is_active BOOLEAN NOT NULL DEFAULT TRUE`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, constraints `ck_realm_origins_origin_format CHECK (origin = lower(btrim(origin)) AND origin ~ '^https?://[^/]+$')` and `ck_realm_origins_realm_nonempty CHECK (btrim(realm) <> '')`, partial index `ix_realm_origins_active_realm ON realm_origins (realm) WHERE is_active = TRUE`, and read-only guard function/trigger ` prevent_realm_origins_mutation()` / `trg_realm_origins_readonly` raising `ERRCODE = '25006'` (`read_only_sql_transaction`) unless `current_setting('app.allow_realm_origins_write', true) = 'on'`.

Define `ListActiveRealmOrigins :many` in `pkg/schema/queries/realm_origins.sql`:
```sql
-- name: ListActiveRealmOrigins :many
SELECT
    ro.origin,
    ro.realm
FROM realm_origins AS ro
WHERE ro.is_active = TRUE
ORDER BY ro.origin ASC;
```

- [ ] **Step 2: Run `make sqlc` and write `internal/repository/realm_origins_test.go` verifying generated read-only query interface and SQL schema parity**

Verify `Querier` exposes `ListActiveRealmOrigins` and no `Create`/`Update`/`Delete` methods exist on `realm_origins`, and verify `000002_realm_origins.up.sql` table/trigger DDL is mirrored in `pkg/schema/schema.sql`.

- [ ] **Step 3: Run tests to verify Task 1 passes**

Run: `make sqlc && go vet ./internal/repository/... && go test -race -v ./internal/repository/...`
Expected: PASS

---

### Task 2: Origin Normalizer, 60s Snapshot `RealmResolver`, and Middleware Context/Guards

**Files:**
- Create: `internal/security/realm_resolver.go`
- Modify: `internal/core/errors.go`
- Modify: `internal/security/middleware.go`
- Modify: `internal/security/security_test.go`

**Interfaces:**
- Consumes: `repository.ListActiveRealmOriginsRow` from Task 1, `(*config.Config).GetServiceAccount(realm string)`
- Produces:
  - `core.NewServiceUnavailableError(message string, details ...string) *core.AppError` in `internal/core/errors.go`
  - `security.RealmOriginStore` interface: `ListActiveRealmOrigins(ctx context.Context) ([]*repository.ListActiveRealmOriginsRow, error)`
  - `security.NormalizeOrigin(raw string) (string, bool)`
  - `security.RealmResolver` with `NewRealmResolver(store RealmOriginStore, cfg *config.Config, ttl time.Duration) *RealmResolver`
  - `(*RealmResolver).ResolveOrigin(ctx context.Context, rawOrigin string) (normalizedOrigin string, realm string, ok bool, err error)`
  - `(*RealmResolver).IsAllowedOrigin(ctx context.Context, rawOrigin string) bool`
  - `(*RealmResolver).Middleware() gin.HandlerFunc`
  - `security.ContextWithRealm(ctx context.Context, realm string) context.Context`
  - `security.RealmFromContext(ctx context.Context) (string, bool)`
  - `security.ContextWithOrigin(ctx context.Context, origin string) context.Context`
  - `security.OriginFromContext(ctx context.Context) (string, bool)`
  - `security.SetResolvedRealmInGin(c *gin.Context, origin, realm string)`

- [ ] **Step 1: Write failing unit tests in `internal/security/security_test.go`**

Cover:
1. `TestNormalizeOrigin`: `https://App1.Example.com:443/home?x=1` → `https://app1.example.com`; `http://localhost:3000/` → `http://localhost:3000`; `http://example.com:80` → `http://example.com`; rejects `null`, `javascript:alert(1)`, `https://user:pass@app.com`, relative `/home`, empty string.
2. `TestRealmResolverSnapshotTTLAndStaleFallback`: verifies 60s cache hit (only 1 store call across multiple requests), cache expiry refresh, cold-start DB error → `503 SERVICE_UNAVAILABLE`, and post-warmup DB error → serves stale snapshot.
3. `TestRealmResolverMiddleware`:
   - Mapped `Origin: https://app-a.com` → injects `origin="https://app-a.com"` and `realm="tenant-a"` into context, `200 OK`.
   - `Origin: null` or unmapped `Origin: https://evil.com` → `403 ORIGIN_NOT_ALLOWED`.
   - Mapped `Origin` whose realm is absent from `cfg.ServiceAccounts` → `403 REALM_SERVICE_ACCOUNT_NOT_CONFIGURED`.
   - `GET /api/auth/login` with no `Origin` but `Referer: https://app-a.com/login` or `redirect_uri=https://app-a.com/home` → resolves `tenant-a`; mismatched `Origin: https://app-a.com` + `redirect_uri=https://app-b.com/home` → `403 ORIGIN_MISMATCH`.
   - Non-browser request (no `Origin`, no `Referer`, no `redirect_uri`) → passes through with no origin-bound realm so Bearer JWT `iss` fallback works; cross-realm browser request (`Origin` = `tenant-a`, `Principal.Realm` = `tenant-b`) rejected by `RequireAuth` and `CheckAuth` with `403 REALM_MISMATCH`.

- [ ] **Step 2: Run `go test ./internal/security/...` to confirm compilation/test failure**

Run: `go test -race -v ./internal/security/...`
Expected: FAIL (undefined symbols)

- [ ] **Step 3: Implement `NewServiceUnavailableError` in `internal/core/errors.go`, `internal/security/realm_resolver.go`, and cross-realm check in `internal/security/middleware.go`**

In `RequireAuth` and `CheckAuth`, after `authenticateGin(c)` succeeds, check `RealmFromContext(c.Request.Context())`: if non-empty and `principal.Realm != ""` and `!strings.EqualFold(principal.Realm, resolvedRealm)`, respond with `core.NewAppError("REALM_MISMATCH", http.StatusForbidden, "Token realm does not match origin realm")` via `core.RespondWithAppError(c, ...)` and abort. Also update `unauthorized(c)` and 503/500 responses in `internal/security/middleware.go` only where safe for existing status-code tests (keeping status codes identical while using `core.RespondWithAppError` for new structured errors).

- [ ] **Step 4: Run tests to verify Task 2 passes**

Run: `go vet ./internal/core/... ./internal/security/... && go test -race -v ./internal/core/... ./internal/security/...`
Expected: PASS

---

### Task 3: Multi-Realm Service Account Selection, Auth Handlers, Cross-Origin Cookies & Dynamic CORS

**Files:**
- Modify: `internal/config/config.go`
- Modify: `internal/middleware/cors.go`
- Modify: `internal/middleware/middleware_test.go`
- Modify: `internal/security/keycloak/cookie.go`
- Modify: `internal/security/keycloak/service_account.go`
- Modify: `internal/security/keycloak/provider.go`
- Modify: `internal/security/keycloak/http.go`
- Modify: `internal/security/keycloak/keycloak_test.go`
- Modify: `internal/security/keycloak/http_test.go`
- Modify: `internal/router/router.go`
- Modify: `internal/router/router_test.go`
- Modify: `cmd/main.go`

**Interfaces:**
- Consumes: `RealmResolver`, `RealmFromContext`, `OriginFromContext`, `NormalizeOrigin` from Task 2.
- Produces:
  - `(*config.Config).CookiePolicyForOrigin(frontendOrigin string) (domain string, sameSite http.SameSite)`
  - `middleware.CORSMiddleware(cfg *config.Config, dynamicOriginAllowed ...func(ctx context.Context, origin string) bool) gin.HandlerFunc`
  - `keycloak.WithRealmResolver(resolver *security.RealmResolver) Option` (or handler/provider wiring)
  - `router.Dependencies{ ..., RealmResolver *security.RealmResolver }`

- [ ] **Step 1: Write failing tests across `middleware_test.go`, `keycloak_test.go`, `http_test.go`, and `router_test.go`**

Cover:
1. `TestCORSMiddleware_AllowsDynamicMappedRealmOrigins`: allows origins approved by `RealmResolver.IsAllowedOrigin` while rejecting unknown origins.
2. `TestServiceAccountManagerResolvesRealmFromOriginContext`: `serviceAccountManager.Realm(ctx)` and `GetServiceAccountToken(ctx)` select `tenant-a` vs `tenant-b` credentials from `cfg.ServiceAccounts` based on `security.ContextWithRealm(ctx, ...)` even without a `Principal`, and reject if `Principal.Realm` conflicts with `RealmFromContext`.
3. `TestMultiRealmLoginCallbackRefreshLogoutAndCrossOriginCookies`:
   - `GET /api/auth/login?redirect_uri=https://app-b.com/home` (no `?realm=` param!) resolves `tenant-b` via `RealmResolver`, seals `FrontendOrigin: "https://app-b.com"` and `Realm: "tenant-b"` into `AuthState`, redirects to `/realms/tenant-b/protocol/openid-connect/auth` using `tenant-b`'s `clientID` from `cfg.ServiceAccounts`.
   - `GET /api/auth/login?realm=tenant-a` from `Origin: https://app-b.com` → `403 REALM_MISMATCH`.
   - `GET /api/auth/callback` exchanges code with `tenant-b`'s `clientSecret`, sets host-only `SameSite=None; Secure` cookies when `CookieSecure=true` and `https://app-b.com` ≠ `https://api.platform.com`, and redirects to `https://app-b.com/home`.
   - `POST /api/auth/refresh` from `Origin: https://app-a.com` presenting a `tenant-b` refresh cookie → `403 REALM_MISMATCH`.
   - Non-browser `GET /api/users` with `Authorization: Bearer <tenant-b-jwt>` and no `Origin` header → succeeds using `tenant-b`'s service account and UMA endpoint.

- [ ] **Step 2: Run `go test ./...` to confirm new tests fail**

Run: `go test -race ./...`
Expected: FAIL

- [ ] **Step 3: Implement multi-realm wiring across `config`, `middleware`, `keycloak`, `router`, and `cmd/main.go`**

1. **`internal/config/config.go`**: Extract `CookieDomainForFrontend(frontendURL string) string` (used by `CookieDomain()` with `c.FrontendBaseURL`) and `CookiePolicyForOrigin(frontendOrigin string) (domain string, sameSite http.SameSite)`:
   - If `frontendOrigin` shares a parent domain with `BackendBaseURL` (or either is localhost/127.0.0.1 or `frontendOrigin` is empty and `CookieDomain()` is used): `SameSite=http.SameSiteLaxMode` and shared parent domain (empty on localhost).
   - If `frontendOrigin` is a separate root domain from `BackendBaseURL`: `domain = ""` (host-only on API domain), `sameSite = http.SameSiteNoneMode` when `c.CookieSecure` is true (else `http.SameSiteLaxMode` so insecure local tests don't trigger browser `SameSite=None` without `Secure` rejection).
2. **`internal/security/keycloak/cookie.go`**: Add `FrontendOrigin string` (`json:"fo,omitempty"`) to `AuthState`. Update cookie helpers to resolve `frontendOrigin` from `security.OriginFromContext(c.Request.Context())` (or explicit origin on `Callback`) via `cfg.CookiePolicyForOrigin(frontendOrigin)`.
3. **`internal/security/keycloak/service_account.go` & `provider.go`**:
   - `serviceAccountManager.Realm(ctx)`: check `security.RealmFromContext(ctx)` and `security.PrincipalFromContext(ctx)`; if both exist and `!strings.EqualFold(ctxRealm, p.Realm)`, return `""` (and `GetServiceAccountToken` / `resolveRealmAndCredentials` return an explicit realm-mismatch error). Otherwise prefer `ctxRealm`, falling back to `p.Realm`.
   - `Provider.resolveRealmAndCredentials(ctx, tokens...)`: extract token realm (if any) and `ctxRealm, hasCtxRealm := security.RealmFromContext(ctx)`. If `hasCtxRealm` and `tokenRealm != ""` and `!strings.EqualFold(ctxRealm, tokenRealm)`, return a realm-mismatch error (`ErrRealmMismatch`). Use `ctxRealm` if set, else `tokenRealm`, else `Principal.Realm`, then look up `p.cfg.GetServiceAccount(targetRealm)`.
   - Add `WithRealmResolver(rr *security.RealmResolver) Option` on `Provider` so `Callback` can verify `AuthState.FrontendOrigin` still maps to `AuthState.Realm` when a resolver is active, and dynamically allow JWKS verification for any realm present in `cfg.ServiceAccounts`.
4. **`internal/security/keycloak/http.go`**:
   - `Login`: Check `ctxRealm, hasCtxRealm := security.RealmFromContext(c.Request.Context())` and `queryRealm := strings.TrimSpace(c.Query("realm"))`. If `hasCtxRealm && queryRealm != "" && !strings.EqualFold(ctxRealm, queryRealm)`, respond with `403 REALM_MISMATCH` (`core.RespondWithAppError`). Set `realm = ctxRealm` (or `queryRealm` when no resolver/origin context was set). Determine `frontendBase` from `security.OriginFromContext(c.Request.Context())` (falling back to `h.cfg.FrontendBaseURL` only when no origin context exists). Store `FrontendOrigin: frontendBase` in `AuthState`. Convert ad-hoc `c.JSON` errors in touched paths or new realm errors to `core.RespondWithAppError` while preserving existing test HTTP status codes.
   - `Callback`: After decrypting `AuthState`, if `h.provider.realmResolver != nil && authState.FrontendOrigin != ""`, verify `ResolveOrigin(ctx, authState.FrontendOrigin)` still maps to `authState.Realm` (else `403 ORIGIN_NOT_ALLOWED`). Set cookies using `authState.FrontendOrigin` policy and redirect to `sanitizeReturnTo(authState.ReturnTo, frontendBase)`.
   - `RefreshToken` & `Logout`: When `errors.Is(err, ErrRealmMismatch)`, respond with `403 REALM_MISMATCH` via `core.RespondWithAppError` without clearing another realm's state; on `GET /api/auth/logout`, redirect to resolved `OriginFromContext` (fallback `h.cfg.FrontendBaseURL`).
5. **`internal/middleware/cors.go`**: Support optional `allowOriginFn func(origin string) bool` in `CORSMiddleware`: sets `corsConfig.AllowOriginFunc` checking static `allowedOrigins` map first, then `allowOriginFn(origin)`.
6. **`internal/router/router.go` & `cmd/main.go`**:
   - Add `RealmResolver *security.RealmResolver` to `router.Dependencies`.
   - Wire `CORSMiddleware(deps.Config, ...)` using `deps.RealmResolver.IsAllowedOrigin` when `deps.RealmResolver != nil`.
   - Attach `deps.RealmResolver.Middleware()` to `/api` routes (skipping `/health`, `/api/auth/callback`, and `/redirect`).
   - In `cmd/main.go`, instantiate `queries := repository.New(pool)`, `realmResolver := security.NewRealmResolver(queries, cfg, 60*time.Second)`, pass `keycloak.WithRealmResolver(realmResolver)` to `keycloak.NewProvider`, and pass `RealmResolver: realmResolver` to `router.New`.

- [ ] **Step 4: Run full backend verification**

Run: `make sqlc && go vet ./... && go test -race -v ./...`
Expected: PASS

---

### Task 4: Documentation & `.env` / Schema Seed Guidance

**Files:**
- Modify: `README.md`

**Interfaces:**
- Documents how `realm_origins` works with `internal/config/service-accounts.json` and how operators insert/update rows using `SET LOCAL app.allow_realm_origins_write = 'on';`.

- [ ] **Step 1: Add concise Multi-Realm Origin Mapping section to `README.md`**

Show the `SET LOCAL app.allow_realm_origins_write = 'on'; INSERT INTO realm_origins (origin, realm) VALUES ...` SQL snippet and explain browser origin resolution vs non-browser Bearer JWT fallback.

- [ ] **Step 2: Final verification check**

Run: `go vet ./... && go test -race ./...`
Expected: PASS with zero warnings or uncommitted generated drift.
