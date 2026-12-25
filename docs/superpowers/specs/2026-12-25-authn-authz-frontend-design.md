# AuthN/AuthZ Frontend Design

**Date:** 2026-12-25
**Status:** Approved

## Intent & Why

Provide a reusable starter frontend in `frontend/` paired with `go-backend-template`, modeled directly on CampusBook's authentication and authorization architecture. Any new application cloned from this template gets working Keycloak OIDC + PKCE login, stateless HttpOnly cookie sessions, silent server-side refresh, single-flight client 401 recovery, and backend-driven UI permission guards out of the box—without CampusBook's domain features.

## Goals

- Replicate CampusBook's end-to-end AuthN flow against `go-backend-template`:
  - `GET /api/auth/login?realm=<realm>&redirect_uri=<safePath>`
  - `POST /api/auth/refresh` (server-side transparent cookie refresh in Next.js middleware)
  - `POST /api/auth/logout` (session revocation + redirect to `/`)
  - `GET /api/auth/me` and `PUT /api/auth/me` (live session profile + self-profile update)
- Replicate CampusBook's dynamic AuthZ flow:
  - `GET /api/config` loaded by `UIConfigProvider`, consumed via `useUIConfig` and `<ConfigGuard>` with zero hardcoded frontend role checks.
  - Known keys aligned to `go-backend-template`'s `internal/uiconfig/default_rules.go`: `sidebar_nav_home`, `sidebar_nav_users`, `user_list`, `user_view_detail`, `user_edit`, `user_edit_role`, `user_delete`.
- Align roles and profile fields to `go-backend-template`: `DEVELOPER`, `ADMIN`, `USER`, `GUEST` (no `STUDENT`, no `college_email`).
- Handle the backend constraint that `GET /api/auth/login` strictly requires `realm` (`NEXT_PUBLIC_REALM_NAME`), surfacing a clear UI error when unconfigured.
- Keep the Go backend layout at the repository root untouched.

## Non-Goals & Anti-Goals

- **Non-goals:** Full `/users` CRUD table, bulk upload, posts, reports, attachments, campus drives, or rich-text editing.
- **Anti-goals:**
  - Hardcoded role checks (`user.role === "ADMIN"`) in UI components instead of `ConfigGuard` / `useUIConfig`.
  - Storing tokens in `localStorage` or exposing tokens to client JavaScript.
  - Open-redirect vulnerabilities in `redirect_uri` handling.
  - Duplicate concurrent 401 redirects when multiple protected queries fail simultaneously.

## Constraints

- **Location:** `frontend/` inside this repo; Go backend stays at root.
- **Ports & Origins:** Frontend runs on `http://localhost:3000`, backend on `http://localhost:8000` (matching `.env.example` and `internal/middleware/cors.go`).
- **Environment Variables:** `NEXT_PUBLIC_BACKEND_BASE_URL`, `NEXT_PUBLIC_BASE_URL`, `NEXT_PUBLIC_REALM_NAME` documented in `frontend/.env.example`.
- **Tech Stack:** Next.js 16 (App Router), React 19, TypeScript (strict), Tailwind CSS 4, TanStack Query, Zod, React Hook Form, Sonner, Lucide icons, `next-themes`.
- **Modern Web Standards:** Native `<dialog>` (`showModal()`, `closedby="any"` with pointer fallback, backdrop scroll containment) for the account settings modal, `<meta name="color-scheme" content="light dark">` synced with theme selection, semantic HTML landmarks and accessible form validation.

## Approaches Considered

1. **Pure AuthN/AuthZ Shell (Picked):** Public landing page with Keycloak login + callback error banner, Next.js auth middleware with silent refresh, credentialed fetch + single-flight 401 redirect, `AuthProvider`, `UIConfigProvider` + `ConfigGuard`, protected `/dashboard` shell with `UIConfig`-gated sidebar, live session + permission inspector, and native `<dialog>` account settings modal (profile view/edit, theme selector, sign out).
   - *Tradeoff:* Minimal, clean starter with zero domain clutter; does not exercise `/api/users` CRUD UI out of the box.
2. **AuthN/AuthZ Shell + Admin Users Table:** Same foundation plus a `/users` management screen wired to `/api/users` (`list`, `edit`, `role`, `delete`).
   - *Tradeoff:* Exercises UMA endpoints end-to-end immediately, but adds TanStack Table and user-CRUD boilerplate beyond pure AuthN/AuthZ.

## Architecture & Decisions

- **Public & Protected Routes (`frontend/src/routes.ts`):**
  - Public: `/` (`LANDING_PAGE_ROUTE`).
  - Protected: `/dashboard` (`DASHBOARD_PAGE_ROUTE`) and any non-public route.
  - `isPublicPageRoute(pathname)` handles exact match, trailing slash normalization, and empty/null values.
  - `getKeycloakLoginUrl(returnToPath)` rejects open-redirect payloads (`//...`, `/\...`, full URLs) and falls back to `/dashboard`; attaches `redirect_uri` and `realm` (`NEXT_PUBLIC_REALM_NAME`).
- **Server-Side Middleware (`frontend/src/middleware.ts`):**
  - Redirects signed-in users (`access_token` or `refresh_token`) from `/` to `/dashboard`.
  - Passes protected routes when `access_token` is present.
  - When only `refresh_token` is present, calls `POST ${BACKEND_BASE_URL}/api/auth/refresh` with a 5s timeout, forwards `Set-Cookie` headers on success, or redirects to Keycloak login (forwarding cleared cookies) on failure.
  - When unconfigured (`NEXT_PUBLIC_REALM_NAME` missing), redirects to `/?error=...` instead of hitting `/api/auth/login` with a missing realm.
- **Client Fetch & Providers:**
  - `frontend/src/api/fetch.ts`: `credentials: "include"`, recursive `snake_case` → `camelCase` key conversion, single-flight 401 redirect preserving `pathname + search`, Sonner error toasts for non-401 errors.
  - `frontend/src/hooks/auth/`: `AuthProvider` calls `GET /api/auth/me` only on protected routes; `authAPI.logout()` calls `POST /api/auth/logout` and redirects to `/`.
  - `frontend/src/hooks/use-ui-config.tsx` + `frontend/src/components/config-guard.tsx`: fetches `GET /api/config` once auth settles, exposes `isVisible`, `getGroup`, `hasAny`, `hasAll`, `refresh`, and renders `<ConfigGuard>` without any frontend role checks.
- **UI Surfaces:**
  - `/` (`src/app/page.tsx`): Clean sign-in screen displaying `?error=` / `?error_description=` alerts, realm-configuration warning when `NEXT_PUBLIC_REALM_NAME` is unset, and primary "Sign in" action.
  - `/dashboard` (`src/app/(protected)/layout.tsx` + `src/app/(protected)/dashboard/page.tsx`): Sidebar driven by `UIConfig` (`sidebar_nav_home`, plus `ConfigGuard`-gated `sidebar_nav_users` indicator), user button opening the native `<dialog>` Account Settings modal (profile info, `PUT /api/auth/me` form for `name`/`phone`, 3-state Light/Dark/System theme selector, Sign Out), and main content showing authenticated principal details, live `/api/config` permission flags, and a `ConfigGuard` showcase.
- **Testing:** Node built-in test runner (`node --experimental-strip-types --test`) covering `isPublicPageRoute`, `getKeycloakLoginUrl` (including realm & open-redirect rejection), `snakeToCamelKeys`, `handleApiError` / single-flight 401 redirect, and middleware session/refresh/redirect behavior.

## Left to the Builder

- Exact visual polish, spacing, and Tailwind utility classes within CampusBook's clean neutral palette (`src/styles/global.css`).
- Helper utility organization under `frontend/src/lib/`.
