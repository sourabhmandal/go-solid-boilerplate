# Go Backend Template

A production-ready **Go** backend service template following **SOLID** architecture, extracted and generalized from the Sambav/CampusBook backend.

## Tech Stack

- **Language:** Go 1.26+
- **HTTP Router & Middleware:** [Gin](https://github.com/gin-gonic/gin), [gin-contrib/cors](https://github.com/gin-contrib/cors), Request ID Logging, Panic Recovery
- **Authentication & Authorization:**
  - [GoCloak v13](https://github.com/Nerzal/gocloak) (Keycloak OIDC, UMA permissions, Admin API, multi-realm Service Accounts)
  - [golang.org/x/oauth2](https://pkg.go.dev/golang.org/x/oauth2) (Authorization Code + PKCE S256)
  - [coreos/go-oidc/v3](https://github.com/coreos/go-oidc) (Multi-realm JWKS JWT signature verification)
  - [golang-jwt/jwt/v5](https://github.com/golang-jwt/jwt) (Typed JWT claims & unverified routing extraction)
  - AES-256-GCM encrypted OAuth2 state cookie (multi-tab safe) + stateless HttpOnly auth cookies + single-flight refresh-token deduplication
- **Database & Migrations:** [pgx/v5](https://github.com/jackc/pgx/v5) (`pgxpool`, PgBouncer-safe `QueryExecModeExec`), [sqlc](https://sqlc.dev/), [golang-migrate/migrate/v4](https://github.com/golang-migrate/migrate)
- **Configuration:** [godotenv](https://github.com/joho/godotenv) (`.env` + `.env.<env>`) + optional AWS Secrets Manager sync
- **Observability:** OpenTelemetry OTLP HTTP tracing (`otelgin` + W3C trace propagation, opt-in)

---

## Project Layout

```text
go-backend-template/
├── cmd/
│   └── main.go                       # Entrypoint, flags (-env, -migrate, -service-accounts), DI, graceful shutdown
├── internal/
│   ├── config/                       # godotenv loader, DB pool validator, Keycloak URL helpers, AWS Secrets Manager, service-accounts sync
│   ├── core/                         # Standardized AppError, ErrorDetailsResponseDTO, pagination helpers, /health handler
│   ├── middleware/                   # Gin CORS, Request-ID + OTel Logging, Panic Recovery
│   ├── repository/                   # sqlc generated type-safe PostgreSQL queries & models
│   ├── router/                       # Centralized Gin router and route group registration
│   ├── security/                     # Provider-agnostic Principal, Authenticator, Authorizer, Gin AuthN/AuthZ middleware
│   │   └── keycloak/                 # GoCloak + go-oidc + oauth2 + jwt + AES-GCM cookies + UMA AuthZ + User management proxy
│   └── uiconfig/                     # Dynamic role-based UI permission registry (/api/config)
├── pkg/
│   ├── database/                     # pgxpool lifecycle, UUID type registration, health check
│   ├── schema/
│   │   ├── migrations/               # golang-migrate SQL migrations (000001_init.up/down.sql)
│   │   ├── queries/                  # sqlc SQL query definitions
│   │   └── schema.sql                # Consolidated schema for sqlc
│   └── telemetry/                    # OpenTelemetry OTLP tracer provider
├── .air.toml                         # Live reload configuration
├── .env.example                      # Documented environment variable template
├── Dockerfile                        # Multi-stage Alpine container build
├── docker-compose.yml                # Local PostgreSQL 16 setup
├── Makefile                          # Build, run, test, vet, sqlc, migrate, docker, watch
└── sqlc.yaml                         # sqlc v2 configuration (pgx/v5, UUID & JSONB overrides)
```

---

## Using This Template for a New Application

1. **Copy this folder** to your new project directory.
2. **Rename the Go module** (`go-backend-template` → your module path, e.g. `github.com/org/my-service`):
   ```bash
   go mod edit -module github.com/org/my-service
   grep -rl "go-backend-template" . | xargs sed -i '' 's|go-backend-template|github.com/org/my-service|g'
   ```
3. **Configure environment variables:**
   ```bash
   cp .env.example .env.local
   ```
4. **Start local PostgreSQL & run migrations:**
   ```bash
   make docker-run
   make migrate-local
   ```
5. **Sync Keycloak service accounts (optional) or set `KEYCLOAK_SERVICE_ACCOUNTS` in `.env.local`:**
   ```bash
   make sync-service-accounts
   ```
6. **Run the server or tests:**
   ```bash
   make run     # or `make watch` for live reload via Air
   make test    # runs `go test -race -v ./...`
   ```

---

## Built-In Endpoints

### Public
| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/health` | Liveness/readiness check (verifies PostgreSQL pool + returns `APP_VERSION`) |
| `GET` | `/api/config` | Evaluates UI permission flags for the current caller (`CheckAuth`) |
| `GET` | `/api/auth/login` | Starts Keycloak OAuth2 + PKCE S256 login (resolves realm from caller origin via `realm_origins`, or `?realm=<realm>` when standalone) |
| `GET/POST` | `/api/auth/callback` | Exchanges authorization code, verifies JWKS, sets HttpOnly cookies |
| `GET/POST` | `/api/auth/logout` | Revokes Keycloak session and clears auth cookies |
| `POST` | `/api/auth/refresh` | Rotates HttpOnly access/refresh cookies via Keycloak |

### Protected (`RequireAuth`)
| Method | Endpoint | Authorization | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/auth/me` | Authenticated | Live profile from Keycloak Admin API / OIDC UserInfo |
| `PUT` | `/api/auth/me` | Authenticated | Self-profile update in Keycloak |
| `GET` | `/api/users` | `user#list` (UMA) | Paginated Keycloak user search/list |
| `GET` | `/api/users/:id` | `user#read` (UMA) | User detail (Admin/Developer or self) |
| `PUT` | `/api/users/:id` | `user#update` (UMA) | Update user attributes/status/role |
| `PUT` | `/api/users/:id/role` | `user#role:update` (UMA) | Update user's realm role with hierarchy guard |
| `DELETE` | `/api/users/:id` | `user#delete` (UMA) | Permanently delete user (self-deletion prohibited) |

---

## Multi-Realm Origin Mapping (`realm_origins`)

Multiple separate frontend origins can call one shared Go backend API, with each origin mapped to a Keycloak realm in PostgreSQL and automatically matched to its credentials in `internal/config/service-accounts.json` (or `KEYCLOAK_SERVICE_ACCOUNTS`):

- **Origin-strict for browsers:** `RealmResolver` caches active `origin -> realm` rows from `realm_origins` (60s TTL), dynamically allows mapped origins in CORS, rejects unmapped origins (`403 ORIGIN_NOT_ALLOWED`), blocks cross-realm token replay (`403 REALM_MISMATCH`), and uses host-only `SameSite=None; Secure` cookies when frontend and backend live on separate root domains.
- **Bearer JWT fallback for non-browser clients:** Requests without `Origin`/`Referer` headers (CLI, `curl`, server-to-server) fall back to the verified `Authorization: Bearer <jwt>` `iss` realm.
- **Read-only at runtime:** The Go application exposes zero write queries/endpoints on `realm_origins`, and a PostgreSQL trigger (`trg_realm_origins_readonly`) blocks mutations unless `app.allow_realm_origins_write = 'on'` is set in an admin SQL transaction:

```sql
BEGIN;
SET LOCAL app.allow_realm_origins_write = 'on';

INSERT INTO realm_origins (origin, realm, is_active)
VALUES
    ('http://localhost:3000', 'template', TRUE),
    ('https://app-a.example.com', 'tenant-a', TRUE),
    ('https://app-b.example.org', 'tenant-b', TRUE)
ON CONFLICT (origin) DO UPDATE
    SET realm = EXCLUDED.realm,
        is_active = EXCLUDED.is_active;
COMMIT;
```

---

## Adding a New Domain Module

Follow the `internal/<domain>/` convention:

1. Add migration files in `pkg/schema/migrations/` and update `pkg/schema/schema.sql`.
2. Add SQL queries in `pkg/schema/queries/<domain>.sql` and run `make sqlc`.
3. Create `internal/<domain>/dto.go`, `service.go`, and `http.go`.
4. Wire the service and handler in `cmd/main.go` and register routes in `internal/router/router.go` guarded by `AuthMiddleware.RequirePermission("resource#action")` or `AuthMiddleware.RequireRole("ADMIN")`.

---

## Frontend (AuthN/AuthZ Starter Shell)

The `frontend/` directory contains a minimal Next.js 16 (App Router) starter shell pre-wired to every AuthN/AuthZ endpoint in this Go backend (`/api/auth/*`, `/api/config`, and `/api/users/*`):

- **Server-side auth middleware** (`frontend/src/middleware.ts`) with transparent `POST /api/auth/refresh` cookie forwarding and open-redirect-safe Keycloak login redirects.
- **Credentialed API & React Query layer** (`frontend/src/api/`) with single-flight 401 recovery and hooks for auth, UI config, and Keycloak UMA user management.
- **Backend-driven UI authorization** (`UIConfigProvider`, `useUIConfig`, `<ConfigGuard>`) with zero hardcoded frontend role checks.

### Running the Frontend

```bash
cd frontend
cp .env.example .env.local   # Set NEXT_PUBLIC_REALM_NAME to match your Keycloak realm
npm install
npm run dev                  # Runs on http://localhost:3000
npm test                     # Runs unit tests for routes, API 401 recovery, and middleware
```

See [frontend/AGENTS.md](frontend/AGENTS.md) for the shell architecture map and recipes for building new application features on top of this auth layer.
