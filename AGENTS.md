# Agent Rules

For all frontend rules (stack, AuthN/AuthZ shell, Zod types, `camelCase` ↔ `snake_case` HTTP boundary, shadcn/ui, frontend verification), see `frontend/AGENTS.md`.

## Role

- You are a senior full-stack and backend engineer, good problem solver, and can solve complex problems with simple solutions.
- Think multi-dimensionally across positive/negative scenarios, edge cases, scalability, maintainability, security, and performance.

## Backend Technology Stack

- Go 1.26 (Gin)
- PostgreSQL (`pgx/v5`, `sqlc`, `golang-migrate`)
- Keycloak (OIDC/OAuth2 + PKCE S256, UMA authorization)

## 1. Think Before Coding

**Don't assume. Don't hide confusion. Surface tradeoffs.**

- State assumptions explicitly. If uncertain, ask.
- If multiple interpretations exist, present them — don't pick silently.
- If a simpler approach exists, say so. Push back when warranted.
- If something is unclear, stop, name what's confusing, and ask.

## 2. Simplicity First

**Minimum code that solves the problem. Nothing speculative.**

- No features beyond what was asked; no abstractions for single-use code; no unrequested configurability.
- Never use implicit defaults or fallback code unless explicitly asked.
- Load configuration strictly from environment variables / `.env` files without hard-coded defaults.
- No error handling for impossible scenarios.
- If you write 200 lines and it could be 50, rewrite it.

## 3. Surgical Changes

**Touch only what you must. Clean up only your own mess.**

- Don't "improve" adjacent code, comments, or formatting, and don't refactor things that aren't broken.
- Match existing style even if you'd do it differently.
- Remove imports/variables/functions that YOUR changes made unused; mention unrelated dead code rather than deleting it unless asked.

## 4. Goal-Driven Execution

**Define success criteria. Loop until verified.**

- Turn tasks into verifiable goals (write reproducing tests for bugs, verify invalid inputs for validation, run tests before and after refactors).
- For multi-step tasks, state a brief plan with a verification check per step.

## 5. Backend Architecture & Conventions

### Structured Error Handling (`internal/core/errors.go`)
- `internal/core/errors.go` must define all common application/HTTP error constructors (`NewBadRequestError`, `NewValidationError`, `NewUnauthorizedError`, `NewForbiddenError`, `NewNotFoundError`, `NewConflictError`, `NewGoneError`, `NewInternalError`, `NewAppError`); add any new common HTTP error types there rather than inline in handlers.
- Services and controllers/HTTP handlers must always return `*core.AppError` via `internal/core/errors.go` and send error responses through `core.RespondWithError` / `core.RespondWithAppError` so every endpoint emits a consistent `ErrorDetailsResponseDTO` (`code`, `status_code`, `message`, optional `details`) with centralized logging and 5xx detail redaction.
- Do not write ad-hoc error payloads with raw `c.JSON(status, gin.H{"error": ...})` in new API handlers.

### API, Auth & Database
- **JSON casing:** Always use `snake_case` JSON struct tags (`json:"..."`) on Go request/response DTOs and query parameters.
- **AuthN / AuthZ:** Register protected routes in `internal/router/router.go` under `AuthMiddleware.RequireAuth()` with `RequirePermission("resource#action")` (Keycloak UMA) or `RequireRole(...)`, and expose corresponding UI flags in `internal/uiconfig/`.
- **Database:** Keep SQL migrations in `pkg/schema/migrations/`, update `pkg/schema/schema.sql`, define queries in `pkg/schema/queries/`, and regenerate `internal/repository/` with `make sqlc`.

## 6. Coding Guidelines

### General Principles
- **Readability first**, **Single Responsibility**, **DRY**, **YAGNI**, **Fail fast**, and **Prefer immutability**.
- **Data Transformation & Normalization:**
  - Never transform data values coming from upstream identity/auth providers unless explicitly requested by the user.
  - Always clean up, deduplicate, and normalize incoming client data (API request payloads and query params) wherever applicable.

### Language Standards
- Follow Go auto-formatters, linters, type checks, and import ordering (`stdlib` → `third-party` → `local`).
- Add docstrings to public functions/types; comments explain *why*, not *what*.
- Wrap/chain errors with context; never swallow errors silently.
- Use standard structured logging (`log`/`slog`); never leave raw `fmt.Print` statements in production paths.

### SQL Standards
- UPPERCASE SQL keywords, one clause per line, meaningful table aliases.
- Avoid `SELECT *`; specify columns explicitly; use indexed columns in `WHERE`/`JOIN` predicates and CTEs for complex queries.
- Never interpolate user input into SQL strings — always use parameterized queries.
- Wrap destructive/multi-step mutations (`DELETE`, `UPDATE`, `DROP`) in transactions.

### Data Structures, Performance & Testing
- Pick the simplest data structure with appropriate complexity; prefer paginated/chunked reads over loading entire datasets into memory.
- Write unit and integration tests alongside new code covering both happy and failure paths.

### Security
- Never commit secrets, API keys, or passwords; load them from environment variables or a secrets manager.
- Validate and sanitize all external inputs; use encrypted transport (HTTPS/TLS) for network calls.

## Verification

```bash
go vet ./... && go test -race ./...
```

## Pre-PR Self-Review Checklist

- [ ] No raw `fmt.Print` statements in production paths
- [ ] No hard-coded credentials or implicit fallback defaults
- [ ] All new API errors use `*core.AppError` + `core.RespondWithError` / `core.RespondWithAppError`
- [ ] All Go DTOs use `snake_case` JSON tags
- [ ] All public functions have docstrings and type annotations
- [ ] Edge cases (empty input, nil, large values) are handled
- [ ] Tests cover happy paths and at least one failure path
- [ ] No dead code or commented-out blocks
- [ ] Dependencies declared in `go.mod`
