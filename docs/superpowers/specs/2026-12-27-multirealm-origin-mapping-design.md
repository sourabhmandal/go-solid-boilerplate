# Multi-Realm Origin Mapping & Middleware Design

**Date:** 2026-12-27

## Intent & Why

Multiple separate frontend origins (for example `https://app1.com`, `https://app2.com`) call a single shared Go backend API (`https://api.platform.com`). Each frontend origin belongs to a specific Keycloak realm whose OAuth2 client credentials live in `internal/config/service-accounts.json` (or `KEYCLOAK_SERVICE_ACCOUNTS`). Rather than hardcoding a single realm or trusting unvalidated client query parameters, the backend resolves the caller's frontend origin against a read-only PostgreSQL mapping table (`realm_origins`) in middleware and selects the matching multi-realm service account automatically.

## Goals

1. Create a read-only-at-runtime PostgreSQL table `realm_origins` mapping normalized frontend origin (`scheme://host[:port]`) to a Keycloak `realm`.
2. Resolve the incoming request's frontend origin to a Keycloak realm via a 60-second TTL in-memory snapshot cache and store `(resolvedOrigin, resolvedRealm)` in `context.Context`.
3. Automatically select the resolved realm's credentials from `cfg.ServiceAccounts` (`internal/config/service-accounts.json` / `KEYCLOAK_SERVICE_ACCOUNTS`) for OIDC login, callback, token refresh, logout, UMA checks, and GoCloak Admin API user operations.
4. Enforce origin-strict behavior for browser requests while allowing verified Bearer JWT `iss` realm fallback for non-browser clients (no `Origin`/`Referer` header).
5. Support dynamic CORS origin validation, per-origin post-login/post-logout redirect validation, and cross-origin cookie attributes (`Domain=""` + `SameSite=None; Secure` when `CookieSecure` is true and frontend/backend do not share a parent domain).

## Non-Goals & Anti-Goals

- **No runtime write path:** No `INSERT`/`UPDATE`/`DELETE` `sqlc` queries or HTTP CRUD endpoints for `realm_origins`. Rows are managed exclusively via SQL/migrations; a database trigger also rejects mutations unless `app.allow_realm_origins_write = 'on'` is set in the SQL session by an operator/migration.
- **No cross-realm token replay:** A valid JWT minted by `realm-b` presented with an `Origin` (or `Referer`) mapped to `realm-a` must be rejected with `403 Forbidden` (`REALM_MISMATCH`).
- **No implicit fallback realm:** Never guess or fall back to a default realm when neither a mapped origin nor a verified JWT `iss` realm is present.

## Constraints

- Follow `AGENTS.md` structured error handling (`*core.AppError` + `core.RespondWithAppError` / `core.RespondWithError`), `snake_case` JSON tags, uppercase SQL keywords, and `sqlc` regeneration (`make sqlc`).
- Maintain PgBouncer transaction-pooling compatibility (`pgx/v5`).
- Preserve existing unit tests when `RealmResolver` is nil (optional dependency in isolated unit tests) while wiring it in `cmd/main.go` and testing full multi-realm flows.

## Approaches Considered

1. **Picked — Approach A: 60s TTL Snapshot Cache + Origin Middleware**
   - Loads active `origin -> realm` rows via `ListActiveRealmOrigins` into an in-memory map cached for 60s (mutex/single-flight refresh, stale-on-error resilience if initial snapshot exists).
   - Zero DB queries on the hot path and synchronous lookup support for `gin-contrib/cors` (`AllowOriginFunc`).
2. **Rejected — Approach B: Per-Origin DB Query + LRU Cache**
   - Requires negative-caching and bounded eviction so random `Origin` headers cannot exhaust DB connections or memory.

## Detailed Design

### 1. Database Schema (`pkg/schema/`)

Migration `000002_realm_origins.up.sql` (mirrored in `pkg/schema/schema.sql`):
- Table `realm_origins`:
  - `origin VARCHAR(255) PRIMARY KEY` — normalized lowercase `http(s)://host[:port]` with `CHECK` constraint (`origin = lower(btrim(origin)) AND origin ~ '^https?://[^/]+$'`).
  - `realm VARCHAR(255) NOT NULL CHECK (btrim(realm) <> '')`.
  - `is_active BOOLEAN NOT NULL DEFAULT TRUE`.
  - `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`.
  - `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`.
- Index `ix_realm_origins_realm ON realm_origins (realm) WHERE is_active = TRUE`.
- Read-only protection trigger `trg_realm_origins_readonly` (`BEFORE INSERT OR UPDATE OR DELETE ON realm_origins`): raises `read_only_sql_transaction` unless `current_setting('app.allow_realm_origins_write', true) = 'on'`, so application runtime sessions cannot mutate the table while migrations/DBA sessions can set `SET LOCAL app.allow_realm_origins_write = 'on'`.
- `sqlc` query (`pkg/schema/queries/realm_origins.sql`):
  - `ListActiveRealmOrigins :many` — `SELECT origin, realm FROM realm_origins WHERE is_active = TRUE ORDER BY origin ASC;`

### 2. Origin Normalization & Snapshot Resolver (`internal/security/realm_resolver.go`)

- `NormalizeOrigin(raw string) (string, bool)` parses a header or URL (`Origin`, `Referer`, `redirect_uri`), extracts `scheme://host[:port]` (lowercased scheme and host, stripping default ports `:80` for `http` and `:443` for `https`, rejecting credentials/empty hosts/non-http(s) schemes).
- `RealmOriginSource` interface (`ListActiveRealmOrigins(ctx context.Context) ([]*repository.ListActiveRealmOriginsRow, error)`), implemented by `*repository.Queries`.
- `RealmResolver` caches `map[string]string` (`normalizedOrigin -> realm`) with a 60-second TTL:
  - `ResolveRealm(ctx context.Context, rawOrigin string) (normalizedOrigin string, realm string, ok bool, err error)`
  - `IsAllowedOrigin(ctx context.Context, rawOrigin string) bool` (verifies both active DB mapping and `cfg.GetServiceAccount(realm)` existence).
- Context helpers in `internal/security/`:
  - `ContextWithRealm(ctx, realm)` / `RealmFromContext(ctx) (string, bool)`
  - `ContextWithOrigin(ctx, origin)` / `OriginFromContext(ctx) (string, bool)`
  - `SetResolvedRealmInGin(c, origin, realm)`

### 3. Origin-Strict Browser / JWT-Fallback Non-Browser Middleware

Registered on `/api` routes (excluding `/health` and `/api/auth/callback` / `/redirect`):
1. Extract browser origin from `Origin` header; if absent, extract origin from `Referer` header.
   - Special case for `GET /api/auth/login`: if `Origin`/`Referer` is absent, inspect `redirect_uri` query param if it is an absolute `http(s)://` URL. If both `Origin`/`Referer` and an absolute `redirect_uri` are present, their normalized origins must match (else `403 ORIGIN_MISMATCH`).
2. **When a browser origin is present:**
   - Look up `realm` in `RealmResolver`.
   - If DB query fails with no cached snapshot: `503 SERVICE_UNAVAILABLE` (`REALM_RESOLUTION_UNAVAILABLE`).
   - If origin is not mapped in `realm_origins`: `403 Forbidden` (`ORIGIN_NOT_ALLOWED`).
   - If mapped `realm` is missing in `cfg.ServiceAccounts` (`service-accounts.json`): `403 Forbidden` (`REALM_SERVICE_ACCOUNT_NOT_CONFIGURED`).
   - Inject `(origin, realm)` into Gin & `http.Request` context.
3. **When no `Origin`/`Referer` is present (non-browser client):**
   - Pass through without setting an origin-bound realm. Downstream `RequireAuth` / `CheckAuth` verifies `Authorization: Bearer <jwt>` and resolves the realm from the verified JWT's `iss` claim (which `Verifier` already restricts to `cfg.ServiceAccounts` realms).
   - Endpoints without a JWT that require a realm (`GET /api/auth/login`) return `403`/`400` `*core.AppError` if no mapped origin (or matching `?realm=` when resolver is disabled) is present.

### 4. Cross-Realm Guard & Service Account Selection

- **`RequireAuth` & `CheckAuth` (`internal/security/middleware.go`):**
  - After authenticating `principal`, if `resolvedRealm, ok := RealmFromContext(c.Request.Context())` is non-empty and `principal.Realm != ""` and `!strings.EqualFold(principal.Realm, resolvedRealm)`, abort with `403 Forbidden` (`REALM_MISMATCH`) via `core.RespondWithAppError` (in `CheckAuth` as well when an explicit cross-realm credential was sent from a browser origin, or reject cross-realm token abuse consistently).
- **`serviceAccountManager.Realm(ctx)` & `Provider.resolveRealmAndCredentials`:**
  - Check `security.RealmFromContext(ctx)` and `Principal.Realm`:
    - If both exist and differ → return a realm mismatch error.
    - If `RealmFromContext(ctx)` exists (even before Principal exists, or during client-credentials calls) → return it and load `cfg.GetServiceAccount(realm)` from `service-accounts.json`.
    - Otherwise fall back to `Principal.Realm` / raw JWT `iss` (for non-browser Bearer/refresh calls without `Origin`).
- **`Login`, `Callback`, `Logout`, `RefreshToken`, Cookies (`internal/security/keycloak/`):**
  - `Login`: Uses `security.RealmFromContext(c.Request.Context())` automatically (`?realm=` becomes optional; if both `?realm=` and resolved origin realm are present and differ, reject with `403 REALM_MISMATCH`). Stores `FrontendOrigin` in encrypted `AuthState`. Validates `ReturnTo` against the resolved `FrontendOrigin`. Uses `*core.AppError` + `core.RespondWithAppError`.
  - `Callback`: Decrypts `AuthState`, verifies `AuthState.FrontendOrigin` (when `RealmResolver` is configured) still maps to `AuthState.Realm`, exchanges code using `AuthState.Realm`'s `service-accounts.json` credentials, sets cookies with cross-origin awareness, and redirects to `sanitizeReturnTo(authState.ReturnTo, frontendBase)`.
  - `RefreshToken` & `Logout`: If `RealmFromContext` is set and differs from the refresh token's `iss` realm, reject `RefreshToken` with `403 REALM_MISMATCH` (and refuse cross-realm logout). `Logout` redirects browser `GET` callers back to their resolved `Origin` (or `cfg.FrontendBaseURL` fallback).
  - Cookies (`cookie.go`): Compute cookie `Domain` and `SameSite` against the request's resolved `FrontendOrigin` (falling back to `cfg.FrontendBaseURL`): when `FrontendOrigin` and `BackendBaseURL` share a parent domain, use shared `.parent.tld` + `SameSite=Lax`; when they are separate root domains, use host-only `Domain=""` and (`SameSite=None` when `cfg.CookieSecure` is true, else `SameSite=Lax` for local HTTP).
  - `CORSMiddleware`: Accepts an optional origin checker (`func(origin string) bool`) backed by `RealmResolver.IsAllowedOrigin` combined with configured static origins (`FrontendBaseURL`, `CORSAllowedOrigins`, local `http://localhost:3000`).
