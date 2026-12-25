# AuthN/AuthZ Frontend Shell Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.
>
> **Shell Mindset (Read First):** This frontend is a **reusable AuthN/AuthZ starter shell** paired with `go-backend-template` — future developers and LLMs will build product features *on top of* it. Keep the UI intentionally minimal and clean, migrate **all** AuthN and AuthZ API clients/hooks from CampusBook to match every built-in backend endpoint (`/api/auth/*`, `/api/config`, `/api/users/*`), preserve strict security invariants, and ship `frontend/AGENTS.md` so any LLM extending this template understands the shell architecture and extension points immediately.

**Goal:** Build a minimal, extensible Next.js 16 AuthN/AuthZ frontend shell in `frontend/` for `go-backend-template`, migrating CampusBook's authentication, authorization (`UIConfig` + `ConfigGuard`), and user-management API layer to cover every built-in authn/authz endpoint in this template.

**Architecture:** Server-side authentication runs in `frontend/src/middleware.ts` (cookie checks, transparent `POST /api/auth/refresh` with `Set-Cookie` forwarding, and open-redirect-safe Keycloak login redirects). Client-side API calls flow through a CampusBook-migrated credentialed fetch + React Query HOC layer (`src/api/fetch.ts`, `src/api/hoc.ts`, `src/api/auth.ts`, `src/api/config.ts`, `src/api/user.ts`) with single-flight 401 recovery, `AuthProvider`, and `UIConfigProvider` + `<ConfigGuard>` (zero frontend role checks). Minimal UI surfaces (`/`, `/dashboard`, `/users`, and a native `<dialog>` account settings modal) exercise every AuthN/AuthZ flow without heavy domain/table bloat, while `frontend/AGENTS.md` documents how to build product modules on top of the shell.

**Tech Stack:** Next.js 16 (App Router), React 19, TypeScript (strict), Tailwind CSS 4, TanStack Query v5, Zod v4, React Hook Form, Sonner, Lucide React, `next-themes`, Node built-in test runner (`node --experimental-strip-types --test`).

**Spec:** `docs/superpowers/specs/2026-12-25-authn-authz-frontend-design.md`

## Global Constraints

- **Shell architecture:** Frontend lives in `frontend/` at repository root; Go backend at repository root stays untouched (except root `README.md`). No CampusBook domain modules (posts, reports, attachments, campus drives, bulk Excel upload, TipTap, TanStack Table).
- **Origins & env vars:** Frontend at `http://localhost:3000`, backend default `http://localhost:8000`; `NEXT_PUBLIC_BACKEND_BASE_URL`, `NEXT_PUBLIC_BASE_URL`, and `NEXT_PUBLIC_REALM_NAME` documented in `frontend/.env.example`.
- **Backend contract alignment:**
  - Roles: `"DEVELOPER" | "ADMIN" | "USER" | "GUEST"` (no `"STUDENT"`, no `college_email`).
  - UI config keys (`internal/uiconfig/default_rules.go`): `"sidebar_nav_home" | "sidebar_nav_users" | "user_list" | "user_view_detail" | "user_edit" | "user_edit_role" | "user_delete"`.
  - Endpoints covered in `src/routes.ts` & `src/api/*`: `GET /api/auth/login`, `POST /api/auth/refresh`, `POST /api/auth/logout`, `GET /api/auth/me`, `PUT /api/auth/me`, `GET /api/config`, `GET /api/users`, `GET /api/users/:id`, `PUT /api/users/:id`, `PUT /api/users/:id/role`, `DELETE /api/users/:id`.
- **Auth invariants:** Zero hardcoded role checks in UI components (use `<ConfigGuard>` / `useUIConfig`); zero tokens in `localStorage` or client JS (`credentials: "include"` HttpOnly cookies only); all new API hooks built via `src/api/hoc.ts` + `src/api/fetch.ts`.
- **Modern web standards:** Native `<dialog>` (`showModal()`, `closedby="any"` + pointer fallback, `dialog:modal` and `dialog::backdrop` `overscroll-behavior: contain`, no redundant `role="dialog"` / `aria-modal`); `<meta name="color-scheme" content="light dark">` synced with theme; semantic landmarks (`<header>`, `<nav>`, `<main>`, `<aside>`), semantic `<table>` (`<caption>`, `<th scope="col">`), and accessible form validation (`aria-invalid`, `aria-describedby`, `autocomplete`).

## Review Focus

- **Missing `NEXT_PUBLIC_REALM_NAME`:** `getKeycloakLoginUrl` returns `null` rather than redirecting to `/api/auth/login` without `realm` (which returns HTTP 400 from Go); middleware redirects to `/?error=...` and `/` shows a configuration warning and disables login. (Tested in Tasks 1 and 3.)
- **Open-redirect payloads in `redirect_uri`:** Payloads like `//evil.com`, `/\evil.com`, `https://evil.com`, and empty strings must fall back to `/dashboard`. (Tested in Task 1.)
- **Concurrent 401 responses on a protected route:** Simultaneous 401s from `/api/auth/me` and `/api/config` (or `/api/users`) must trigger at most one `window.location.replace(...)` call per page lifecycle. (Tested in Task 2.)
- **Expired `access_token` with valid, revoked, or unreachable `refresh_token`:** Middleware must forward `Set-Cookie` on 200 refresh, forward cleared cookies + redirect to login on 401 refresh, and fail closed to login on network error/timeout. (Tested in Task 3.)
- **Malformed/partial `/api/auth/me`, failed `/api/config`, or role/user mutation payload shape:** `normalizeAuthMe` must safely normalize unknown/mixed-case roles to `"USER"` and fallback missing names; `fetchUIConfig` must fail closed to `{}`; `user.ts` must build exact `/api/users`, `/api/users/:id`, `/api/users/:id/role` URLs and strip path/id fields from JSON bodies where appropriate. (Tested in Task 2.)

---

### Task 1: Project Scaffold, Types, Transformers & Complete Auth/User Routes

**Files:**
- Create: `frontend/package.json`
- Create: `frontend/tsconfig.json`
- Create: `frontend/next.config.ts`
- Create: `frontend/postcss.config.mjs`
- Create: `frontend/eslint.config.mjs`
- Create: `frontend/.env.example`
- Create: `frontend/.gitignore`
- Create: `frontend/src/types/common.types.ts`
- Create: `frontend/src/types/auth.types.ts`
- Create: `frontend/src/types/user.types.ts`
- Create: `frontend/src/types/ui-config.types.ts`
- Create: `frontend/src/types/index.ts`
- Create: `frontend/src/lib/transformers.ts`
- Create: `frontend/src/lib/utils.ts`
- Create: `frontend/src/routes.ts`
- Test: `frontend/src/lib/auth-routes.test.ts`

**Interfaces:**
- Consumes: Environment variables `NEXT_PUBLIC_BACKEND_BASE_URL`, `NEXT_PUBLIC_BASE_URL`, `NEXT_PUBLIC_REALM_NAME`.
- Produces:
  - `src/types/index.ts`: `Role`, `ROLES`, `roleSchema`, `UserStatusFilter`, `USER_STATUS_OPTIONS`, `UserInfo`, `AuthMeResponse`, `LogoutResponse`, `UpdateUserRequest`, `UpdateUserRoleRequest`, `UserItemResponse`, `UserDetailResponse`, `UserListResponse`, `AuthContextType`, `ErrorDetails`, `KnownUIConfigKey`, `UIConfigKey`, `UIConfigMap`.
  - `src/lib/transformers.ts`: `snakeToCamel(str: string): string`, `camelToSnake(str: string): string`, `snakeToCamelKeys<T>(obj: unknown): T`.
  - `src/lib/utils.ts`: `cn(...inputs: ClassValue[]): string`, `getInitials(name?: string | null): string`.
  - `src/routes.ts`: `LANDING_PAGE_ROUTE = "/"`, `DASHBOARD_PAGE_ROUTE = "/dashboard"`, `USERS_PAGE_ROUTE = "/users"`, `PUBLIC_PAGE_ROUTES`, `API_AUTH_LOGIN_ROUTE`, `API_AUTH_LOGOUT_ROUTE`, `API_AUTH_ME_ROUTE`, `API_AUTH_REFRESH_ROUTE`, `API_CONFIG_ROUTE`, `API_USERS_ROUTE = "/api/users"`, `API_USER_BY_ID_ROUTE(id: string)`, `API_USER_ROLE_ROUTE(id: string)`, `getBackendBaseUrl()`, `getFrontendBaseUrl()`, `getKeycloakRealm()`, `isPublicPageRoute(pathname)`, `getKeycloakLoginUrl(returnToPath?)`.

- [ ] **Step 1: Scaffold `frontend/` configuration files and install dependencies**

Create `frontend/package.json` with minimal dependencies matching CampusBook's core stack (`next`, `react`, `react-dom`, `@tanstack/react-query`, `zod`, `react-hook-form`, `@hookform/resolvers`, `sonner`, `lucide-react`, `next-themes`, `clsx`, `tailwind-merge`, plus Tailwind CSS 4 / TypeScript / ESLint devDependencies) and scripts (`dev`, `build`, `start`, `lint`, `test: "node --experimental-strip-types --test src/lib/*.test.ts"`). Create `tsconfig.json`, `next.config.ts`, `postcss.config.mjs`, `eslint.config.mjs`, `.gitignore`, and `.env.example` (`NEXT_PUBLIC_BACKEND_BASE_URL=http://localhost:8000`, `NEXT_PUBLIC_BASE_URL=http://localhost:3000`, `NEXT_PUBLIC_REALM_NAME=myrealm`). Run `npm install` in `frontend/`.

- [ ] **Step 2: Write the failing test in `frontend/src/lib/auth-routes.test.ts`**

```ts
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { snakeToCamelKeys } from "./transformers.ts";
import {
  API_USER_BY_ID_ROUTE,
  API_USER_ROLE_ROUTE,
  DASHBOARD_PAGE_ROUTE,
  USERS_PAGE_ROUTE,
  getKeycloakLoginUrl,
  isPublicPageRoute,
  LANDING_PAGE_ROUTE,
} from "../routes.ts";

describe("isPublicPageRoute", () => {
  it("matches landing route and rejects protected or empty paths", () => {
    assert.equal(isPublicPageRoute(LANDING_PAGE_ROUTE), true);
    assert.equal(isPublicPageRoute(DASHBOARD_PAGE_ROUTE), false);
    assert.equal(isPublicPageRoute(USERS_PAGE_ROUTE), false);
    assert.equal(isPublicPageRoute(""), false);
    assert.equal(isPublicPageRoute(null), false);
    assert.equal(isPublicPageRoute(undefined), false);
  });
});

describe("getKeycloakLoginUrl", () => {
  it("returns null when NEXT_PUBLIC_REALM_NAME is unset", () => {
    const prev = process.env.NEXT_PUBLIC_REALM_NAME;
    try {
      delete process.env.NEXT_PUBLIC_REALM_NAME;
      assert.equal(getKeycloakLoginUrl("/dashboard"), null);
    } finally {
      if (prev !== undefined) process.env.NEXT_PUBLIC_REALM_NAME = prev;
    }
  });

  it("preserves safe relative paths with query strings and includes realm", () => {
    const prev = process.env.NEXT_PUBLIC_REALM_NAME;
    try {
      process.env.NEXT_PUBLIC_REALM_NAME = "demo";
      const raw = getKeycloakLoginUrl("/users?search=alice");
      assert.ok(raw);
      const url = new URL(raw);
      assert.equal(url.pathname, "/api/auth/login");
      assert.equal(url.searchParams.get("realm"), "demo");
      assert.ok(url.searchParams.get("redirect_uri")?.endsWith("/users?search=alice"));
    } finally {
      if (prev === undefined) delete process.env.NEXT_PUBLIC_REALM_NAME;
      else process.env.NEXT_PUBLIC_REALM_NAME = prev;
    }
  });

  it("falls back to dashboard for open-redirect payloads", () => {
    const prev = process.env.NEXT_PUBLIC_REALM_NAME;
    try {
      process.env.NEXT_PUBLIC_REALM_NAME = "demo";
      for (const unsafe of ["//evil.com", "/\\evil.com", "https://evil.com/phish", ""]) {
        const raw = getKeycloakLoginUrl(unsafe);
        assert.ok(raw);
        const url = new URL(raw);
        assert.ok(
          url.searchParams.get("redirect_uri")?.endsWith(DASHBOARD_PAGE_ROUTE),
          `expected dashboard fallback for ${unsafe}`,
        );
      }
    } finally {
      if (prev === undefined) delete process.env.NEXT_PUBLIC_REALM_NAME;
      else process.env.NEXT_PUBLIC_REALM_NAME = prev;
    }
  });
});

describe("user API route builders & snakeToCamelKeys", () => {
  it("encodes user IDs in /api/users routes", () => {
    assert.equal(API_USER_BY_ID_ROUTE("u-123"), "/api/users/u-123");
    assert.equal(API_USER_ROLE_ROUTE("u/123"), "/api/users/u%2F123/role");
  });

  it("recursively converts snake_case keys to camelCase", () => {
    assert.deepEqual(
      snakeToCamelKeys({ email_verified: true, next_offset: 10, users: [{ created_at: "2026-01-01" }] }),
      { emailVerified: true, nextOffset: 10, users: [{ createdAt: "2026-01-01" }] },
    );
  });
});
```

- [ ] **Step 3: Run test to verify it fails**

Run: `cd frontend && npm test`
Expected: FAIL with module-not-found errors for `./transformers.ts` and `../routes.ts`.

- [ ] **Step 4: Implement `types/*`, `lib/transformers.ts`, `lib/utils.ts`, and `src/routes.ts`**

- `src/types/common.types.ts`: `ErrorDetails` (`statusCode`, `code`, `message`, `details?`).
- `src/types/user.types.ts`: `roleSchema = z.enum(["DEVELOPER", "ADMIN", "USER", "GUEST"])`, `ROLES`, `USER_STATUS_OPTIONS = ["ACTIVE", "INACTIVE"] as const`, `UpdateUserRequest`, `UpdateUserRoleRequest`, `UserItemResponse`, `UserDetailResponse`, `UserListResponse`, `UserInfo` (aligned verbatim to `internal/security/keycloak/users.go`).
- `src/types/auth.types.ts`: `LogoutResponse`, `AuthMeResponse`, `AuthContextType`.
- `src/types/ui-config.types.ts`: `KnownUIConfigKey` matching `internal/uiconfig/default_rules.go`, `UIConfigKey`, `UIConfigMap`.
- `src/lib/transformers.ts`: Migrated directly from CampusBook (`snakeToCamel`, `camelToSnake`, recursive `snakeToCamelKeys`).
- `src/lib/utils.ts`: `cn` (`twMerge(clsx(...))`) and `getInitials`.
- `src/routes.ts`: Dynamic env getters (`getBackendBaseUrl`, `getFrontendBaseUrl`, `getKeycloakRealm`), `isPublicPageRoute`, open-redirect-safe `getKeycloakLoginUrl` returning `null` when realm is unset, and URL-encoded `API_USER_BY_ID_ROUTE` / `API_USER_ROLE_ROUTE`.

- [ ] **Step 5: Run tests and verify they pass**

Run: `cd frontend && npm test`
Expected: PASS (all tests in `auth-routes.test.ts` pass).

- [ ] **Step 6: Commit**

```bash
git add frontend/
git commit -m "feat(frontend): scaffold auth shell, types, transformers, and routes"
```

---

### Task 2: CampusBook API Layer Migration (`fetch`, `hoc`, `auth`, `config`, `user`) & Context Hooks

**Files:**
- Create: `frontend/src/errors/base.ts`
- Create: `frontend/src/api/main.ts`
- Create: `frontend/src/api/fetch.ts`
- Create: `frontend/src/api/hoc.ts`
- Create: `frontend/src/api/auth.ts`
- Create: `frontend/src/api/config.ts`
- Create: `frontend/src/api/user.ts`
- Create: `frontend/src/hooks/auth/auth-context.ts`
- Create: `frontend/src/hooks/auth/use-auth.tsx`
- Create: `frontend/src/hooks/auth/index.ts`
- Create: `frontend/src/hooks/use-ui-config.tsx`
- Test: `frontend/src/lib/api-fetch.test.ts`

**Interfaces:**
- Consumes: `src/routes.ts`, `src/lib/transformers.ts`, `src/types/index.ts`.
- Produces:
  - `src/api/main.ts`: `queryClient` (`staleTime: 60_000`, `gcTime: 900_000`, `retry: false`).
  - `src/api/fetch.ts`: `getApiUrl`, `apiGet`, `apiPost`, `apiPut`, `apiDelete`, `handleApiError`, `resetRedirectStateForTests`.
  - `src/api/hoc.ts`: `createApiQueryHook`, `createApiInfiniteQueryHook`, `createApiMutationHook` (supporting optional `transformBody?: (variables: TVariables) => unknown` so path params like `userId` are not leaked into PUT bodies).
  - `src/api/auth.ts`: `normalizeAuthMe(res: AuthMeResponse | null): UserInfo | null`, `authAPI` (`me`, `logout`), `useGetMe(options?)`, `useUpdateMe(options?)`.
  - `src/api/config.ts`: `fetchUIConfig(signal?: AbortSignal): Promise<UIConfigMap>`.
  - `src/api/user.ts`: `useGetUsers(params?, options?)`, `useGetUserById(userId: string)`, `useUpdateUserById(options?)`, `useUpdateUserRole(options?)`, `useDeleteUserById(options?)`, plus plain async helpers `listUsersApi`, `updateUserRoleApi`, `deleteUserApi` for clean testability and reuse.
  - `src/hooks/auth`: `AuthProvider`, `useAuth()`.
  - `src/hooks/use-ui-config.tsx`: `UIConfigProvider`, `useUIConfig(componentKey?)` returning `{ config, isLoading, isVisible, getGroup, hasAny, hasAll, refresh, isAllowed }`.

- [ ] **Step 1: Write the failing test in `frontend/src/lib/api-fetch.test.ts`**

Register an `@/` path-alias hook (matching CampusBook's `security.test.ts`) and assert:
1. `apiGet` sends `credentials: "include"`, appends query params (`limit`, `offset`, `search`, `status`), and converts snake_case JSON responses to camelCase.
2. `handleApiError` does NOT redirect on 403/500.
3. Concurrent 401 responses from `apiGet("/api/auth/me")` and `apiGet("/api/config")` trigger `window.location.replace(getKeycloakLoginUrl("/dashboard?tab=1"))` exactly once (and redirect to `/?error=...` if `NEXT_PUBLIC_REALM_NAME` is unset).
4. `normalizeAuthMe` maps valid roles case-insensitively (`"admin"` → `"ADMIN"`), falls back unknown roles to `"USER"`, and derives fallback `name` from `preferredUsername` or email prefix.
5. `fetchUIConfig` preserves both `snake_case` and `camelCase` boolean entries (`sidebar_nav_users` and `sidebarNavUsers`), and returns `{}` (failing closed) when the fetch rejects.
6. `updateUserRoleApi("u-1", "ADMIN")` sends `PUT /api/users/u-1/role` with `{ role: "ADMIN" }` and `credentials: "include"`; `deleteUserApi("u-1")` sends `DELETE /api/users/u-1` with `credentials: "include"`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd frontend && npm test`
Expected: FAIL because `src/api/fetch.ts`, `src/api/auth.ts`, `src/api/config.ts`, and `src/api/user.ts` do not exist yet.

- [ ] **Step 3: Implement `errors/base.ts`, `api/*`, `hooks/auth/*`, and `hooks/use-ui-config.tsx`**

- Migrate CampusBook's `fetch.ts` and `hoc.ts` cleanly, preserving exact `credentials: "include"`, `snakeToCamelKeys`, Sonner error toasts, and single-flight 401 redirect (falling back to `/?error=...` if realm is unset). Add `transformBody` option to `createApiMutationHook` so `useUpdateUserById` and `useUpdateUserRole` omit `userId` from the request JSON payload.
- Implement `src/api/auth.ts` aligned to `go-backend-template`'s `/api/auth/me` and `/api/auth/logout` (`DEVELOPER | ADMIN | USER | GUEST`, default `"USER"`, no `collegeEmail`).
- Implement `src/api/config.ts` aligned to `GET /api/config`.
- Implement `src/api/user.ts` covering all 5 built-in `/api/users` endpoints (`GET /api/users`, `GET /api/users/:id`, `PUT /api/users/:id`, `PUT /api/users/:id/role`, `DELETE /api/users/:id`), invalidating `["users"]`, `["user-by-id"]`, and `["auth-me"]` on mutations.
- Implement `AuthProvider` (only calls `useGetMe` when `!isPublicPageRoute(pathname)`) and `UIConfigProvider` / `useUIConfig` (exact CampusBook contract).

- [ ] **Step 4: Run tests and verify they pass**

Run: `cd frontend && npm test`
Expected: PASS (both `auth-routes.test.ts` and `api-fetch.test.ts` pass).

- [ ] **Step 5: Commit**

```bash
git add frontend/src/errors frontend/src/api frontend/src/hooks frontend/src/lib/api-fetch.test.ts
git commit -m "feat(frontend): migrate campusbook api client, auth, ui-config, and user hooks"
```

---

### Task 3: Server-Side Auth Middleware (`src/middleware.ts`)

**Files:**
- Create: `frontend/src/middleware.ts`
- Test: `frontend/src/lib/middleware.test.ts`

**Interfaces:**
- Consumes: `src/routes.ts` (`API_AUTH_REFRESH_ROUTE`, `DASHBOARD_PAGE_ROUTE`, `LANDING_PAGE_ROUTE`, `getBackendBaseUrl`, `getKeycloakLoginUrl`, `isPublicPageRoute`).
- Produces:
  - `src/middleware.ts`: `middleware(request: NextRequest): Promise<NextResponse>`, `config = { matcher: ["/((?!api|_next/static|_next/image|favicon.ico|robots.txt|sitemap.xml|images).*)"] }`.

- [ ] **Step 1: Write the failing test in `frontend/src/lib/middleware.test.ts`**

Using `NextRequest` from `next/server` and mocked `globalThis.fetch`, assert:
1. `GET /` with no cookies returns a pass-through response (`x-middleware-next: 1`).
2. `GET /` with `access_token` or `refresh_token` cookie redirects (`307`) to `/dashboard`.
3. `GET /dashboard` with `access_token` cookie passes through without calling refresh.
4. `GET /users?search=bob` with no cookies redirects to `getKeycloakLoginUrl("/users?search=bob")` when `NEXT_PUBLIC_REALM_NAME` is set, and to `/?error=...` when unset.
5. `GET /dashboard` with only `refresh_token` calls `POST ${backend}/api/auth/refresh` forwarding the `cookie` header:
   - On `200` with `Set-Cookie`, passes through and forwards every `Set-Cookie` header.
   - On `401` with cookie-clearing `Set-Cookie`, redirects to Keycloak login AND forwards those `Set-Cookie` headers.
   - On `fetch` throw (network error / timeout), fails closed and redirects to Keycloak login.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd frontend && npm test`
Expected: FAIL because `src/middleware.ts` does not exist.

- [ ] **Step 3: Implement `frontend/src/middleware.ts`**

Mirror CampusBook's [middleware.ts](file:///Users/sourabhmandal/Personal%20Project/sambav/campusbook/src/middleware.ts) with 5-second `AbortController` timeout on `refreshSession`, `forwardSetCookies`, and a helper that falls back to `/?error=Authentication+realm+is+not+configured` whenever `getKeycloakLoginUrl(...)` returns `null`.

- [ ] **Step 4: Run tests and verify they pass**

Run: `cd frontend && npm test`
Expected: PASS (all 3 test files pass).

- [ ] **Step 5: Commit**

```bash
git add frontend/src/middleware.ts frontend/src/lib/middleware.test.ts
git commit -m "feat(frontend): add server-side auth middleware with transparent token refresh"
```

---

### Task 4: Styling, Providers, `ConfigGuard` & Public Sign-In Page

**Files:**
- Create: `frontend/src/styles/global.css`
- Create: `frontend/src/components/theme-provider.tsx`
- Create: `frontend/src/components/app-providers.tsx`
- Create: `frontend/src/components/config-guard.tsx`
- Create: `frontend/src/app/layout.tsx`
- Create: `frontend/src/app/page.tsx`
- Create: `frontend/src/app/not-found.tsx`

**Interfaces:**
- Consumes: `src/api/main.ts`, `src/hooks/auth`, `src/hooks/use-ui-config.tsx`, `src/routes.ts`.
- Produces:
  - `src/components/config-guard.tsx`: `ConfigGuard({ componentKey?, anyOf?, allOf?, fallback?, loadingFallback?, children })`.
  - `src/components/app-providers.tsx`: `AppProviders({ children })` (wraps `QueryClientProvider` → `AuthProvider` → `UIConfigProvider` → `ThemeProvider` → `<Toaster />` + search-param error toast).
  - `src/app/page.tsx`: Minimal public sign-in entry reading `searchParams` (`error`, `error_description`).

- [ ] **Step 1: Create `frontend/src/styles/global.css`**

Tailwind v4 (`@import "tailwindcss";`, `@custom-variant dark (&:is(.dark *));`), CampusBook's neutral OKLCH palette tokens, `:root { color-scheme: light dark; }` mapped to `<meta name="color-scheme">` (`&:has(> head > meta[name="color-scheme"][content="dark"])` / `light`), and native `<dialog>` scroll-containment rules (`dialog:modal { overscroll-behavior: contain; }`, `dialog::backdrop { overflow: hidden; overscroll-behavior: contain; }`).

- [ ] **Step 2: Implement `theme-provider.tsx`, `app-providers.tsx`, and `config-guard.tsx`**

- `theme-provider.tsx`: Wraps `next-themes` (`attribute="class" defaultTheme="system" enableSystem`) and syncs `<meta name="color-scheme">` to `"light"`, `"dark"`, or `"light dark"`.
- `app-providers.tsx`: Mirrors CampusBook's provider tree plus `ErrorToastFromSearchParams`.
- `config-guard.tsx`: Exact CampusBook `ConfigGuard` (`componentKey`, `anyOf`, `allOf`, `fallback`, `loadingFallback`) with zero frontend role checks.

- [ ] **Step 3: Implement `src/app/layout.tsx`, `src/app/page.tsx`, and `src/app/not-found.tsx`**

- `layout.tsx`: Geist fonts, `<html lang="en" suppressHydrationWarning>`, `<meta name="color-scheme" content="light dark" />`, `<AppProviders>`.
- `page.tsx`: Minimal semantic `<header>` + `<main>` with single `<h1>`, accessible `role="alert"` banner for `?error=` / `?error_description=`, warning + disabled state if `getKeycloakLoginUrl()` is `null`, and primary "Sign in" link (`<a href={loginUrl}>`).
- `not-found.tsx`: Minimal semantic 404 screen with link to `/`.

- [ ] **Step 4: Verify types, lint, and tests**

Run: `cd frontend && npx tsc --noEmit && npm run lint && npm test`
Expected: Zero TypeScript errors, zero ESLint errors, all tests pass.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/styles frontend/src/components frontend/src/app
git commit -m "feat(frontend): add styles, providers, config guard, and minimal sign-in page"
```

---

### Task 5: Minimal Protected Shell (`/dashboard`, `/users`, Native `<dialog>` Account Settings) & LLM Shell Docs

**Files:**
- Create: `frontend/src/components/account-settings-dialog.tsx`
- Create: `frontend/src/components/sidebar-nav.tsx`
- Create: `frontend/src/app/(protected)/layout.tsx`
- Create: `frontend/src/app/(protected)/dashboard/page.tsx`
- Create: `frontend/src/app/(protected)/users/page.tsx`
- Create: `frontend/AGENTS.md`
- Modify: `README.md`

**Interfaces:**
- Consumes: `src/hooks/auth`, `src/hooks/use-ui-config.tsx`, `src/api/auth.ts`, `src/api/user.ts`, `src/components/config-guard.tsx`, `src/routes.ts`, `src/types/index.ts`.
- Produces:
  - `AccountSettingsDialog`: Native `<dialog>` (`showModal()`, `closedby="any"` + pointer outside-click fallback, `<h1>` via `aria-labelledby`, no redundant `role="dialog"` / `aria-modal`) with read-only role/email/status/verified badge, accessible `PUT /api/auth/me` form (`name`, `phone`), 3-state Light/Dark/System theme selector, and Sign Out (`authAPI.logout()`).
  - `SidebarNav`: Semantic `<aside>` + `<nav aria-label="Primary">` driven strictly by `useUIConfig` (`sidebar_nav_home` → `/dashboard`, `sidebar_nav_users` → `/users`) + user trigger opening `AccountSettingsDialog`.
  - `/dashboard`: Minimal AuthN/AuthZ overview (authenticated `UserInfo`, live `/api/config` permission map with Refresh, and a clean `<ConfigGuard>` extension placeholder showing where product features plug in).
  - `/users`: Minimal `ConfigGuard`-gated (`user_list`, access-denied fallback) semantic HTML `<table>` (`<caption>`, `<th scope="col">`) wired to `useGetUsers` (search + prev/next pagination), `useUpdateUserById` (status toggle gated by `user_edit`), `useUpdateUserRole` (role `<select>` gated by `user_edit_role`), and `useDeleteUserById` (delete button gated by `user_delete`, disabled for self).
  - `frontend/AGENTS.md`: Explicit LLM/developer guide documenting that this frontend is an AuthN/AuthZ starter shell to build on top of, detailing all built-in auth/user hooks, security invariants, and step-by-step recipes for adding new routes, `UIConfig` flags, and API modules.

- [ ] **Step 1: Implement `frontend/src/components/account-settings-dialog.tsx` and `frontend/src/components/sidebar-nav.tsx`**

Build both components cleanly with minimal markup and strict accessibility/Modern Web Guidance compliance:
- Native `<dialog>` for account settings (`showModal()`, `closedby="any"` + pointerdown/pointerup fallback, `useUpdateMe()`, 3-state theme selector, `authAPI.logout()`).
- `SidebarNav` rendering `Home` (`sidebar_nav_home`) and `Users` (`sidebar_nav_users`) strictly via `isVisible(...)`, with loading skeletons while `isLoading`.

- [ ] **Step 2: Implement `frontend/src/app/(protected)/layout.tsx`, `dashboard/page.tsx`, and `users/page.tsx`**

- `(protected)/layout.tsx`: Skip link to `#main-content`, `<SidebarNav />`, `<main id="main-content">`.
- `dashboard/page.tsx`: Minimal cards for Session/Profile (`useAuth`), Live UI Permissions (`useUIConfig` + Refresh button), and Shell Extension Slot (`<ConfigGuard>` demo + note pointing to `frontend/AGENTS.md`).
- `users/page.tsx`: Guarded by `<ConfigGuard componentKey="user_list" fallback={...}>` (zero role checks). Minimal search input (`<search>`), semantic `<table>` listing `users` from `useGetUsers({ limit: 10, offset, search, status })`, inline `<ConfigGuard componentKey="user_edit_role">` role selector (`useUpdateUserRole`), `<ConfigGuard componentKey="user_edit">` Active/Inactive toggle (`useUpdateUserById`), `<ConfigGuard componentKey="user_delete">` delete button disabled when `u.id === currentUser?.id` (`useDeleteUserById`), and simple Previous / Next pagination controls.

- [ ] **Step 3: Write `frontend/AGENTS.md` and update root `README.md`**

- `frontend/AGENTS.md`: Clearly state at the top that `frontend/` is a **starter AuthN/AuthZ shell** meant to be built on top of. Document:
  1. Architecture map (`middleware.ts`, `routes.ts`, `api/fetch.ts`, `api/hoc.ts`, `api/auth.ts`, `api/config.ts`, `api/user.ts`, `hooks/auth`, `hooks/use-ui-config.tsx`, `components/config-guard.tsx`).
  2. Non-negotiable AuthN/AuthZ invariants (HttpOnly cookies only, no `localStorage` tokens, single-flight 401 redirect, zero frontend role checks — always `<ConfigGuard>` / `useUIConfig`, open-redirect-safe `redirect_uri`).
  3. Concrete recipes for extending the shell:
     - Adding a new protected page under `src/app/(protected)/...` (automatically protected by `middleware.ts` and `AuthProvider`).
     - Adding a new public page (register in `PUBLIC_PAGE_ROUTES` in `src/routes.ts`).
     - Adding a new permission flag (register rule in Go `internal/uiconfig/`, add key to `KnownUIConfigKey` in `src/types/ui-config.types.ts`, wrap UI with `<ConfigGuard>`).
     - Adding a new domain API module (add route constants in `src/routes.ts`, build hooks with `createApiQueryHook` / `createApiInfiniteQueryHook` / `createApiMutationHook` in `src/api/<domain>.ts`).
- `README.md`: Add concise **Frontend (AuthN/AuthZ Shell)** setup instructions (`cd frontend`, `cp .env.example .env.local`, `npm install`, `npm run dev`, `npm test`, and link to `frontend/AGENTS.md`).

- [ ] **Step 4: Run full verification suite**

Run: `cd frontend && npm test && npx tsc --noEmit && npm run lint && npm run build`
Expected:
- All Node unit tests pass.
- `tsc --noEmit` exits 0.
- `eslint` exits 0 with no errors.
- `next build` succeeds cleanly and compiles `/`, `/dashboard`, `/users`, and middleware.

- [ ] **Step 5: Commit**

```bash
git add frontend/ README.md
git commit -m "feat(frontend): add minimal protected shell, users authz page, and LLM shell guide"
```
