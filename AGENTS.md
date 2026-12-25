# Backend Agent Rules

For frontend rules, see `frontend/AGENTS.md`.

## Structured Error Handling (`internal/core/errors.go`)
- `internal/core/errors.go` must define all common application/HTTP error constructors (`NewBadRequestError`, `NewValidationError`, `NewUnauthorizedError`, `NewForbiddenError`, `NewNotFoundError`, `NewConflictError`, `NewGoneError`, `NewInternalError`, `NewAppError`); add any new common HTTP error types there rather than inline in handlers.
- Services and controllers/HTTP handlers must always return `*core.AppError` via `internal/core/errors.go` and send error responses through `core.RespondWithError` / `core.RespondWithAppError` so every endpoint emits a consistent `ErrorDetailsResponseDTO` (`code`, `status_code`, `message`, optional `details`) with centralized logging and 5xx detail redaction.
- Do not write ad-hoc error payloads with raw `c.JSON(status, gin.H{"error": ...})` in new API handlers.

## API & Domain Conventions
- **JSON casing:** Always use `snake_case` JSON struct tags (`json:"..."`) on Go request/response DTOs and query parameters; the frontend transforms `camelCase` ↔ `snake_case` automatically at its HTTP boundary.
- **AuthN / AuthZ:** Register routes in `internal/router/router.go` under `AuthMiddleware.RequireAuth()` with `RequirePermission("resource#action")` (Keycloak UMA) or `RequireRole(...)`, and expose corresponding UI flags in `internal/uiconfig/`.
- **Database:** Keep SQL migrations in `pkg/schema/migrations/`, update `pkg/schema/schema.sql`, define queries in `pkg/schema/queries/`, and regenerate `internal/repository/` with `make sqlc`.

## Verification
```bash
go vet ./... && go test -race ./...
```
