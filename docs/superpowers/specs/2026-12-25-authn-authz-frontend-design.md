# AuthN/AuthZ Frontend Shell Design

**Date:** 2026-12-25
**Status:** Approved (Updated for Full Template AuthN/AuthZ Coverage & LLM Shell Extensibility)

## Intent & Why

Provide a reusable **AuthN/AuthZ starter shell** in `frontend/` paired with `go-backend-template`, migrated cleanly from CampusBook's authentication, authorization, and API patterns.

This frontend is intentionally a **minimal shell built to be extended**: any developer or LLM cloning this template gets complete, production-ready AuthN and AuthZ wiring for every built-in backend endpoint (`/api/auth/*`, `/api/config`, `/api/users/*`), minimal UI to exercise and verify those flows, and explicit architectural guidance (`frontend/AGENTS.md` + inline extension points) explaining how to build new product features on top of the auth shell without breaking security invariants.

## Goals

- **Complete CampusBook AuthN & AuthZ API Migration (matching all `go-backend-template` endpoints):**
  - AuthN:
    - `GET /api/auth/login?realm=<realm>&redirect_uri=<safePath>`
    - `POST /api/auth/refresh` (server-side transparent cookie refresh in Next.js middleware)
    - `POST /api/auth/logout` (session revocation + redirect to `/`)
    - `GET /api/auth/me` and `PUT /api/auth/me` (live session profile + self-profile update)
  - AuthZ (UI Config):
    - `GET /api/config` loaded by `UIConfigProvider`, consumed via `useUIConfig` and `<ConfigGuard>` with zero hardcoded frontend role checks.
    - Known keys aligned verbatim to `internal/uiconfig/default_rules.go`: `sidebar_nav_home`, `sidebar_nav_users`, `user_list`, `user_view_detail`, `user_edit`, `user_edit_role`, `user_delete`.
  - AuthZ (Keycloak UMA User Management Proxy):
    - `GET /api/users` (`user#list`) — paginated/filtered list (`limit`, `offset`, `search`, `status`)
    - `GET /api/users/:id` (`user#read`) — user detail
    - `PUT /api/users/:id` (`user#update`) — update user attributes/status
    - `PUT /api/users/:id/role` (`user#role:update`) — update realm role with hierarchy guard
    - `DELETE /api/users/:id` (`user#delete`) — permanent user delete (self-deletion prevented)
  - Reusable API layer migrated from CampusBook: `src/api/fetch.ts` (credentialed requests, `snake_case` → `camelCase` key mapping, single-flight 401 redirect, error toasts) and `src/api/hoc.ts` (`createApiQueryHook`, `createApiInfiniteQueryHook`, `createApiMutationHook`).
- **Minimal UI Shell:**
  - Keep UI intentionally lean, semantic, and dependency-light — no CampusBook domain modules, no TanStack Table, no TipTap, no Excel/bulk upload, no carousels, no heavy drawer libraries.
  - Provide only the minimal views needed to operate and verify every AuthN/AuthZ capability: `/` (sign in), `/dashboard` (auth session, `/api/config` flags, extension slot), `/users` (minimal `ConfigGuard`-gated semantic table exercising `/api/users/*`), and a native `<dialog>` account settings modal.
- **LLM-Ready Shell Documentation (`frontend/AGENTS.md`):**
  - Clearly document for future LLMs and engineers that this frontend is an AuthN/AuthZ shell to build on top of, including exact recipes for adding new protected/public routes, adding backend/frontend `UIConfig` flags, creating API hooks via `src/api/hoc.ts`, and preserving AuthN/AuthZ invariants.
- **Backend Alignment:**
  - Roles: `DEVELOPER`, `ADMIN`, `USER`, `GUEST` (no `STUDENT`, no `college_email`).
  - Handle the backend constraint that `GET /api/auth/login` strictly requires `realm` (`NEXT_PUBLIC_REALM_NAME`), surfacing a clear warning/error when unconfigured.
  - Keep the Go backend layout at the repository root untouched.

## Non-Goals & Anti-Goals

- **Non-goals:** CampusBook domain features (posts, campus drives, issue reports, file attachments, bulk Excel upload, rich-text editing, notifications) or heavy table/UI libraries (`@tanstack/react-table`, `@tanstack/react-virtual`, `@tiptap/*`, `xlsx`).
- **Anti-goals:**
  - Hardcoded role checks (`user.role === "ADMIN"`) in UI components instead of `<ConfigGuard>` / `useUIConfig`.
  - Storing tokens in `localStorage` or exposing tokens to client JavaScript.
  - Open-redirect vulnerabilities in `redirect_uri` handling.
  - Duplicate concurrent 401 redirects when multiple protected queries fail simultaneously.
  - Treating the shell UI as a fixed product rather than an extensible starter layer.

## Constraints

- **Location:** `frontend/` inside this repo; Go backend stays at root.
- **Ports & Origins:** Frontend runs on `http://localhost:3000`, backend on `http://localhost:8000` (matching `.env.example` and `internal/middleware/cors.go`).
- **Environment Variables:** `NEXT_PUBLIC_BACKEND_BASE_URL`, `NEXT_PUBLIC_BASE_URL`, `NEXT_PUBLIC_REALM_NAME` documented in `frontend/.env.example`.
- **Tech Stack:** Next.js 16 (App Router), React 19, TypeScript (strict), Tailwind CSS 4, TanStack Query v5, Zod v4, React Hook Form, Sonner, Lucide React, `next-themes`.
- **Modern Web Standards:** Native `<dialog>` (`showModal()`, `closedby="any"` with pointer fallback, `dialog:modal` and `dialog::backdrop` scroll containment, no redundant `role="dialog"` / `aria-modal`); `<meta name="color-scheme" content="light dark">` synced with theme; semantic landmarks (`<header>`, `<nav>`, `<main>`, `<aside>`) and semantic `<table>` (`<caption>`, `<th scope="col">`) + accessible form validation.

## Approaches Considered

1. **Minimal AuthN/AuthZ Shell + Full Backend Auth/User API Migration (Picked):** Migrates CampusBook's exact authn/authz core (`middleware.ts`, `fetch.ts`, `hoc.ts`, `auth.ts`, `config.ts`, `user.ts`, `AuthProvider`, `UIConfigProvider`, `ConfigGuard`), pairs it with minimal semantic UI (`/`, `/dashboard`, `/users`, native `<dialog>` account settings), and ships `frontend/AGENTS.md` so future LLMs know how to extend the shell.
   - *Tradeoff:* Covers 100% of `go-backend-template`'s built-in AuthN and UMA AuthZ endpoints with minimal code and zero heavy UI/table dependencies.
2. **AuthN-Only Shell without `/api/users`:** Omits `src/api/user.ts` and `/users`.
   - *Tradeoff:* Leaves `go-backend-template`'s built-in UMA-protected `/api/users/*` endpoints and `user_*` UI config rules unexercised and unmigrated.
3. **Full CampusBook UI Port (TanStack Table + Drawers + shadcn primitives):** Copies CampusBook's rich team table, resizable drawer, and full component library.
   - *Tradeoff:* Adds heavy UI dependencies and boilerplate that get in the way of extending the starter shell.

## Architecture & Extension Model

- **Public & Protected Routes (`frontend/src/routes.ts`):**
  - Public: `/` (`LANDING_PAGE_ROUTE`).
  - Protected: `/dashboard` (`DASHBOARD_PAGE_ROUTE`), `/users` (`USERS_PAGE_ROUTE`), and any route not listed in `PUBLIC_PAGE_ROUTES`.
  - API routes for every built-in backend endpoint: `/api/auth/login`, `/api/auth/logout`, `/api/auth/me`, `/api/auth/refresh`, `/api/config`, `/api/users`, `/api/users/:id`, `/api/users/:id/role`.
  - `getKeycloakLoginUrl(returnToPath)` rejects open-redirect payloads (`//...`, `/\...`, full URLs) and returns `null` when `NEXT_PUBLIC_REALM_NAME` is unset.
- **Server-Side Middleware (`frontend/src/middleware.ts`):**
  - Redirects signed-in users (`access_token` or `refresh_token`) from `/` to `/dashboard`.
  - Passes protected routes when `access_token` is present.
  - When only `refresh_token` is present, calls `POST ${BACKEND_BASE_URL}/api/auth/refresh` (5s timeout), forwards `Set-Cookie` headers on success, or redirects to Keycloak login (forwarding cleared cookies) on failure.
  - Falls back to `/?error=...` if `NEXT_PUBLIC_REALM_NAME` is unset.
- **Migrated API & Auth Hooks (`frontend/src/api/*`, `frontend/src/hooks/*`):**
  - `fetch.ts`: `credentials: "include"`, recursive `snake_case` → `camelCase` key conversion, single-flight 401 redirect preserving `pathname + search`, Sonner error toasts for non-401 errors.
  - `hoc.ts`: `createApiQueryHook`, `createApiInfiniteQueryHook`, `createApiMutationHook` (the standard pattern for adding domain APIs on top of this shell).
  - `auth.ts`: `normalizeAuthMe`, `authAPI` (`me`, `logout`), `useGetMe`, `useUpdateMe`.
  - `config.ts`: `fetchUIConfig` preserving snake_case + camelCase keys, failing closed to `{}`.
  - `user.ts`: `useGetUsers`, `useGetUserById`, `useUpdateUserById`, `useUpdateUserRole`, `useDeleteUserById`.
  - `hooks/auth`: `AuthProvider` (queries `/api/auth/me` on protected routes only) + `useAuth`.
  - `hooks/use-ui-config.tsx` + `components/config-guard.tsx`: `UIConfigProvider`, `useUIConfig`, `<ConfigGuard>` with zero hardcoded role checks.
- **Minimal UI Surfaces:**
  - `/`: Minimal sign-in screen with callback `?error`/`?error_description` alert and missing-realm warning.
  - `/(protected)/layout.tsx`: Shell layout with `UIConfig`-driven sidebar (`sidebar_nav_home`, `sidebar_nav_users`) and user trigger opening the native `<dialog>` Account Settings modal (`PUT /api/auth/me`, 3-state theme selector, Sign Out).
  - `/(protected)/dashboard/page.tsx`: Authenticated session summary, live `/api/config` permission flags table, and clear extension point for new product modules.
  - `/(protected)/users/page.tsx`: Minimal `ConfigGuard`-gated (`user_list`) semantic table wired to `GET /api/users` (search + prev/next pagination), status toggle (`PUT /api/users/:id`, gated by `user_edit`), role selector (`PUT /api/users/:id/role`, gated by `user_edit_role`), and delete (`DELETE /api/users/:id`, gated by `user_delete`, disabled for current user).
- **LLM Shell Guide (`frontend/AGENTS.md`):**
  - Documents the shell architecture, auth invariants, and step-by-step extension instructions for adding new protected pages, backend/frontend `UIConfig` flags, and API hooks.

## Left to the Builder

- Visual polish, spacing, and Tailwind utility classes within CampusBook's clean neutral palette (`src/styles/global.css`).
- Helper utility placement under `frontend/src/lib/`.
