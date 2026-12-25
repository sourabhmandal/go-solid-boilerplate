# Frontend Agent & Extension Guide (AuthN / AuthZ Starter Shell)

## What This Frontend Is

This `frontend/` application is an **AuthN / AuthZ starter shell** paired with `go-backend-template`.
It intentionally ships **minimal UI** and a **complete, migrated CampusBook authentication, authorization, and API layer** so you (humans and LLMs) can build domain features directly on top of working Keycloak authentication and backend-driven authorization without re-implementing auth plumbing.

Do **not** treat the starter `/dashboard` or `/users` UI as a finished product — extend or replace the dashboard content with your application's features while keeping the auth shell architecture intact.

## Built-In AuthN / AuthZ Architecture

| Layer | File(s) | Responsibility |
| --- | --- | --- |
| Route registry & login URL | `src/routes.ts` | Public vs. protected routes (`PUBLIC_PAGE_ROUTES`), open-redirect-safe `getKeycloakLoginUrl`, and backend endpoint constants (`/api/auth/*`, `/api/config`, `/api/users/*`). |
| Server-side auth gate | `src/middleware.ts` | Redirects signed-in users from `/` to `/dashboard`; protects every non-public route; transparently refreshes expired sessions via `POST /api/auth/refresh` and forwards `Set-Cookie`; redirects unauthenticated requests to Keycloak login (or `/?error=...` if `NEXT_PUBLIC_REALM_NAME` is unset). |
| Credentialed HTTP client | `src/api/fetch.ts` | Sends `credentials: "include"` on every request, converts backend `snake_case` JSON to `camelCase`, shows error toasts for non-401 failures, and performs a single-flight browser redirect to Keycloak login on HTTP 401. |
| React Query hook factories | `src/api/hoc.ts` | `createApiQueryHook`, `createApiInfiniteQueryHook`, `createApiMutationHook` — standard builders for all new domain API modules. |
| AuthN API & context | `src/api/auth.ts`, `src/hooks/auth/` | `AuthProvider` / `useAuth()` (`GET /api/auth/me` enabled on protected routes only), `useUpdateMe()` (`PUT /api/auth/me`), `authAPI.logout()` (`POST /api/auth/logout`). |
| Dynamic AuthZ (`UIConfig`) | `src/api/config.ts`, `src/hooks/use-ui-config.tsx`, `src/components/config-guard.tsx` | Fetches `GET /api/config` once auth settles, normalizes snake/camel keys, fails closed to `{}`, and gates UI via `<ConfigGuard>` / `useUIConfig`. |
| Keycloak UMA User API | `src/api/user.ts` | Full hooks for `GET /api/users`, `GET /api/users/:id`, `PUT /api/users/:id`, `PUT /api/users/:id/role`, and `DELETE /api/users/:id`. |
| Minimal protected shell | `src/app/(protected)/`, `src/components/sidebar-nav.tsx`, `src/components/account-settings-dialog.tsx` | App shell with `UIConfig`-driven sidebar, native `<dialog>` account settings modal, session/permissions inspector (`/dashboard`), and minimal UMA users table (`/users`). |

## Non-Negotiable AuthN / AuthZ Invariants

1. **Zero hardcoded frontend role checks:** Never write `user?.role === "ADMIN"` to hide or show UI. Always evaluate backend-computed permissions via `<ConfigGuard componentKey="..." />` or `useUIConfig("...")`.
2. **Stateless HttpOnly cookies only:** Never store JWTs, access tokens, or refresh tokens in `localStorage`, `sessionStorage`, or React state. Always send `credentials: "include"` via `src/api/fetch.ts`.
3. **Preserve open-redirect protection:** Always build login URLs with `getKeycloakLoginUrl(returnToPath)` from `src/routes.ts`.
4. **Preserve `NEXT_PUBLIC_REALM_NAME` checks:** `go-backend-template`'s `GET /api/auth/login` strictly requires `?realm=<realm>`. Never redirect to `/api/auth/login` without a configured realm.
5. **Preserve single-flight 401 handling:** All browser API requests must flow through `src/api/fetch.ts` so concurrent 401 responses trigger at most one redirect.

## How to Build Features on Top of This Shell

### 1. Add a new protected page
1. Create `src/app/(protected)/<feature>/page.tsx`.
2. `src/middleware.ts` automatically protects it (no middleware changes needed) and `AuthProvider` automatically fetches `/api/auth/me`.
3. If the page belongs in the sidebar, add an entry to `NAV_ITEMS` in `src/components/sidebar-nav.tsx` with its backend `configKey`.

### 2. Add a new public page
1. Create the page outside `src/app/(protected)/` (e.g., `src/app/about/page.tsx`).
2. Add its route constant to `PUBLIC_PAGE_ROUTES` in `src/routes.ts` so both `src/middleware.ts` and `AuthProvider` treat it as public.

### 3. Add a new authorization flag (`UIConfig` + UMA)
1. Register the backend UI rule in Go (`internal/uiconfig/`) and guard the backend API route with `AuthMiddleware.RequirePermission("resource#action")` or `AuthMiddleware.RequireRole(...)` in `internal/router/router.go`.
2. Add the snake_case flag name to `KnownUIConfigKey` in `src/types/ui-config.types.ts`.
3. Wrap the frontend feature or control with `<ConfigGuard componentKey="your_new_flag">...</ConfigGuard>` (or check `const { isAllowed } = useUIConfig("your_new_flag")`).

### 4. Add a new domain API module
1. Define TypeScript DTOs/schemas in `src/types/<domain>.types.ts` and export them from `src/types/index.ts`.
2. Add route constants in `src/routes.ts`.
3. Create `src/api/<domain>.ts` using `createApiQueryHook`, `createApiInfiniteQueryHook`, and `createApiMutationHook` from `src/api/hoc.ts` so cookies, `snake_case` → `camelCase` conversion, error toasts, and 401 recovery work automatically.

## Verification Commands

```bash
cd frontend
npm test            # Node built-in unit tests (routes, fetch/401, middleware)
npx tsc --noEmit    # Strict TypeScript check
npm run lint        # ESLint
npm run build       # Production Next.js build
```

<!-- BEGIN:nextjs-agent-rules -->

## This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` (resolved from this file's directory; in monorepos the `next` package may not be visible from the repo root) before writing any code. Heed deprecation notices.

This block is written and re-added by `next dev` — verify at `node_modules/next/dist/server/lib/generate-agent-files.js`. Removing it from a diff only re-creates the uncommitted change; committing it with your work keeps the tree clean.

<!-- END:nextjs-agent-rules -->

<!-- BEGIN:nextjs-agent-upgrade -->

## Next.js upgrade reminders

Upgrade reminders emitted by this project's installed Next.js CLI during `next dev` or `next build` are part of the `experimental.agentUpgrade` workflow. Follow these reminders' instructions while respecting user instructions declining upgrades.

<!-- END:nextjs-agent-upgrade -->
