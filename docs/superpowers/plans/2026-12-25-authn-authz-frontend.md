# AuthN/AuthZ Frontend Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Create a reusable Next.js 16 starter frontend in `frontend/` for `go-backend-template` that implements CampusBook's Keycloak OIDC/PKCE authentication and backend-driven `/api/config` authorization shell.

**Architecture:** Server-side authentication runs in `frontend/src/middleware.ts` (cookie checks, transparent `POST /api/auth/refresh` with `Set-Cookie` forwarding, and safe Keycloak login redirects), while client-side sessions use a credentialed fetch wrapper with single-flight 401 recovery, `AuthProvider` (`GET /api/auth/me` on protected routes only), and `UIConfigProvider` + `<ConfigGuard>` (`GET /api/config` with zero frontend role checks). UI surfaces stay minimal: a public sign-in landing page (`/`), a protected dashboard shell (`/dashboard`) displaying session claims and evaluated permissions, and a native `<dialog>` account settings modal for profile updates (`PUT /api/auth/me`), theme switching, and sign out (`POST /api/auth/logout`).

**Tech Stack:** Next.js 16 (App Router), React 19, TypeScript (strict), Tailwind CSS 4, TanStack Query v5, Zod v4, React Hook Form, Sonner, Lucide React, `next-themes`, Node built-in test runner (`node --experimental-strip-types --test`).

**Spec:** `docs/superpowers/specs/2026-12-25-authn-authz-frontend-design.md`

## Global Constraints

- Frontend lives in `frontend/` at repository root; Go backend files at repository root remain untouched (except README documentation update).
- Frontend runs at `http://localhost:3000`; backend defaults to `http://localhost:8000` via `NEXT_PUBLIC_BACKEND_BASE_URL`, `NEXT_PUBLIC_BASE_URL`, and `NEXT_PUBLIC_REALM_NAME` documented in `frontend/.env.example`.
- Roles match `go-backend-template`: `"DEVELOPER" | "ADMIN" | "USER" | "GUEST"` (no `"STUDENT"`, no `college_email`).
- Known UI config keys match `internal/uiconfig/default_rules.go`: `"sidebar_nav_home" | "sidebar_nav_users" | "user_list" | "user_view_detail" | "user_edit" | "user_edit_role" | "user_delete"`.
- Zero hardcoded role checks in UI components — all UI visibility goes through `useUIConfig` / `<ConfigGuard>`.
- Zero tokens in `localStorage` or client JS — all API calls use `credentials: "include"` with backend HttpOnly cookies (`access_token`, `refresh_token`, `id_token`).
- Modern web standards: native `<dialog>` (`showModal()`, `closedby="any"` + pointer fallback, `dialog:modal` and `dialog::backdrop` `overscroll-behavior: contain`, no redundant `role="dialog"` / `aria-modal`); `<meta name="color-scheme" content="light dark">` synced with theme; semantic landmarks (`<header>`, `<nav>`, `<main>`, `<aside>`) and accessible form validation (`aria-invalid`, `aria-describedby`, `autocomplete`).

## Review Focus

- **Missing `NEXT_PUBLIC_REALM_NAME`:** `getKeycloakLoginUrl` / `hasKeycloakRealm` must never send the user to `/api/auth/login` without `realm` (which triggers HTTP 400 from Go); middleware must redirect to `/?error=...` and `/` must show a configuration warning and disable login. (Tested in Tasks 1 and 3.)
- **Open-redirect payloads in `redirect_uri`:** Payloads like `//evil.com`, `/\evil.com`, `https://evil.com`, and empty strings must fall back to `/dashboard`. (Tested in Task 1.)
- **Concurrent 401 responses on a protected route:** Simultaneous 401s from `/api/auth/me` and `/api/config` (or multiple queries) must trigger at most one `window.location.replace(...)` redirect per page lifecycle. (Tested in Task 2.)
- **Expired `access_token` with valid, revoked, or unreachable `refresh_token`:** Middleware must forward `Set-Cookie` on 200 refresh, forward cleared cookies + redirect to login on 401 refresh, and fail closed to login on network error/timeout. (Tested in Task 3.)
- **Malformed/partial `/api/auth/me` or failed `/api/config`:** `authAPI.me` must safely normalize unknown/mixed-case roles to `"USER"` and fallback missing names to username/email prefix; `fetchUIConfig` must fail closed to `{}` so every `ConfigGuard` returns `false`. (Tested in Task 2.)

---

### Task 1: Project Scaffold, Types, Transformers & Auth Routes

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
- Create: `frontend/src/types/ui-config.types.ts`
- Create: `frontend/src/types/index.ts`
- Create: `frontend/src/lib/transformers.ts`
- Create: `frontend/src/lib/utils.ts`
- Create: `frontend/src/routes.ts`
- Test: `frontend/src/lib/auth-routes.test.ts`

**Interfaces:**
- Consumes: Environment variables `NEXT_PUBLIC_BACKEND_BASE_URL`, `NEXT_PUBLIC_BASE_URL`, `NEXT_PUBLIC_REALM_NAME`.
- Produces:
  - `src/types/index.ts`: `Role`, `roleSchema`, `UserInfo`, `AuthMeResponse`, `LogoutResponse`, `UpdateMeRequest`, `UserDetailResponse`, `AuthContextType`, `ErrorDetails`, `KnownUIConfigKey`, `UIConfigKey`, `UIConfigMap`.
  - `src/lib/transformers.ts`: `snakeToCamel(str: string): string`, `camelToSnake(str: string): string`, `snakeToCamelKeys<T>(obj: unknown): T`.
  - `src/lib/utils.ts`: `cn(...inputs: ClassValue[]): string`, `getInitials(name?: string | null): string`.
  - `src/routes.ts`: `LANDING_PAGE_ROUTE = "/"`, `DASHBOARD_PAGE_ROUTE = "/dashboard"`, `PUBLIC_PAGE_ROUTES`, `API_AUTH_LOGIN_ROUTE = "/api/auth/login"`, `API_AUTH_LOGOUT_ROUTE = "/api/auth/logout"`, `API_AUTH_ME_ROUTE = "/api/auth/me"`, `API_AUTH_REFRESH_ROUTE = "/api/auth/refresh"`, `API_CONFIG_ROUTE = "/api/config"`, `getBackendBaseUrl(): string`, `getFrontendBaseUrl(): string`, `getKeycloakRealm(): string`, `isPublicPageRoute(pathname: string | null | undefined): boolean`, `getKeycloakLoginUrl(returnToPath?: string): string | null`.

- [ ] **Step 1: Scaffold `frontend/` configuration files and install dependencies**

Create `frontend/package.json` matching CampusBook's Next.js 16 / React 19 / Tailwind CSS 4 / TanStack Query / Zod / React Hook Form / Sonner / Lucide / `next-themes` dependencies and scripts (`dev`, `build`, `start`, `lint`, `test: "node --experimental-strip-types --test src/lib/*.test.ts"`). Create `tsconfig.json`, `next.config.ts`, `postcss.config.mjs`, `eslint.config.mjs`, `.gitignore`, and `.env.example` (documenting `NEXT_PUBLIC_BACKEND_BASE_URL=http://localhost:8000`, `NEXT_PUBLIC_BASE_URL=http://localhost:3000`, `NEXT_PUBLIC_REALM_NAME=myrealm`). Run `npm install` in `frontend/`.

- [ ] **Step 2: Write the failing test in `frontend/src/lib/auth-routes.test.ts`**

```ts
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { snakeToCamelKeys } from "./transformers.ts";
import {
  DASHBOARD_PAGE_ROUTE,
  getKeycloakLoginUrl,
  isPublicPageRoute,
  LANDING_PAGE_ROUTE,
} from "../routes.ts";

describe("isPublicPageRoute", () => {
  it("matches landing route and rejects protected or empty paths", () => {
    assert.equal(isPublicPageRoute(LANDING_PAGE_ROUTE), true);
    assert.equal(isPublicPageRoute(DASHBOARD_PAGE_ROUTE), false);
    assert.equal(isPublicPageRoute("/dashboard/settings"), false);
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
      const raw = getKeycloakLoginUrl("/dashboard?tab=permissions");
      assert.ok(raw);
      const url = new URL(raw);
      assert.equal(url.pathname, "/api/auth/login");
      assert.equal(url.searchParams.get("realm"), "demo");
      assert.ok(url.searchParams.get("redirect_uri")?.endsWith("/dashboard?tab=permissions"));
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

describe("snakeToCamelKeys", () => {
  it("recursively converts snake_case keys to camelCase", () => {
    assert.deepEqual(
      snakeToCamelKeys({ email_verified: true, nested_obj: [{ is_active: 1 }] }),
      { emailVerified: true, nestedObj: [{ isActive: 1 }] },
    );
  });
});
```

- [ ] **Step 3: Run test to verify it fails**

Run: `cd frontend && npm test`
Expected: FAIL with module-not-found errors for `./transformers.ts` and `../routes.ts`.

- [ ] **Step 4: Implement `types/*`, `lib/transformers.ts`, `lib/utils.ts`, and `src/routes.ts`**

- `src/types/common.types.ts`: `ErrorDetails` (`statusCode`, `code`, `message`, `details?`).
- `src/types/auth.types.ts`: `roleSchema = z.enum(["DEVELOPER", "ADMIN", "USER", "GUEST"])`, `UserInfo`, `AuthMeResponse`, `LogoutResponse`, `UpdateMeRequest` (`name?`, `phone?`, `picture?`), `UserDetailResponse`, `AuthContextType`.
- `src/types/ui-config.types.ts`: `KnownUIConfigKey` matching `default_rules.go`, `UIConfigKey`, `UIConfigMap`.
- `src/lib/transformers.ts`: `snakeToCamel`, `camelToSnake`, recursive `snakeToCamelKeys`.
- `src/lib/utils.ts`: `cn` (`twMerge(clsx(...))`) and `getInitials`.
- `src/routes.ts`: Read `process.env.NEXT_PUBLIC_BACKEND_BASE_URL`, `NEXT_PUBLIC_BASE_URL`, and `NEXT_PUBLIC_REALM_NAME` dynamically via getters (so tests and runtime env overrides work without module reload). `getKeycloakLoginUrl` returns `null` when `getKeycloakRealm()` is empty; otherwise returns `${backend}/api/auth/login?redirect_uri=...&realm=...` with open-redirect sanitization matching CampusBook.

- [ ] **Step 5: Run tests and verify they pass**

Run: `cd frontend && npm test`
Expected: PASS (all tests in `auth-routes.test.ts` pass).

- [ ] **Step 6: Commit**

```bash
git add frontend/
git commit -m "feat(frontend): scaffold next.js app, types, transformers, and auth routes"
```

---

### Task 2: Credentialed API Client, Single-Flight 401 Recovery, Auth & UIConfig Hooks

**Files:**
- Create: `frontend/src/errors/base.ts`
- Create: `frontend/src/api/main.ts`
- Create: `frontend/src/api/fetch.ts`
- Create: `frontend/src/api/hoc.ts`
- Create: `frontend/src/api/auth.ts`
- Create: `frontend/src/api/config.ts`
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
  - `src/api/auth.ts`: `normalizeAuthMe(res: AuthMeResponse | null): UserInfo | null`, `authAPI` (`me`, `logout`), `useGetMe(options?)`, `useUpdateMe(options?)`.
  - `src/api/config.ts`: `fetchUIConfig(signal?: AbortSignal): Promise<UIConfigMap>`.
  - `src/hooks/auth`: `AuthProvider`, `useAuth()`.
  - `src/hooks/use-ui-config.tsx`: `UIConfigProvider`, `useUIConfig(componentKey?)` returning `{ config, isLoading, isVisible, getGroup, hasAny, hasAll, refresh, isAllowed }`.

- [ ] **Step 1: Write the failing test in `frontend/src/lib/api-fetch.test.ts`**

Register an `@/` path-alias hook (matching CampusBook's `security.test.ts`) and assert:
1. `apiGet` sends `credentials: "include"` and converts snake_case JSON responses to camelCase.
2. `handleApiError` does NOT redirect on 403/500.
3. Concurrent 401 responses from `apiGet("/api/auth/me")` and `apiGet("/api/config")` trigger `window.location.replace(getKeycloakLoginUrl("/dashboard?tab=1"))` exactly once (and redirect to `/?error=...` if `NEXT_PUBLIC_REALM_NAME` is unset).
4. `normalizeAuthMe` maps valid roles case-insensitively (`"admin"` → `"ADMIN"`), falls back unknown roles to `"USER"`, and derives fallback `name` from `preferredUsername` or email prefix.
5. `fetchUIConfig` preserves both `snake_case` and `camelCase` boolean entries (`sidebar_nav_users` and `sidebarNavUsers`), and returns `{}` (failing closed) when the fetch rejects.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd frontend && npm test`
Expected: FAIL because `src/api/fetch.ts`, `src/api/auth.ts`, and `src/api/config.ts` do not exist yet.

- [ ] **Step 3: Implement `errors/base.ts`, `api/*`, `hooks/auth/*`, and `hooks/use-ui-config.tsx`**

- `src/api/fetch.ts`: Mirror CampusBook's `apiGet`/`apiPost`/`apiPut`/`apiDelete` with `credentials: "include"`, `snakeToCamelKeys`, Sonner error toast for non-401 errors, and single-flight `redirectToKeycloakLogin()` on HTTP 401 (if `getKeycloakLoginUrl` returns `null`, redirect to `/?error=NEXT_PUBLIC_REALM_NAME+is+not+configured`). Export `resetRedirectStateForTests()` for deterministic unit tests.
- `src/api/auth.ts`: Implement `normalizeAuthMe` for `go-backend-template`'s `/api/auth/me` shape (`DEVELOPER | ADMIN | USER | GUEST`, default `"USER"`, no `collegeEmail`), `authAPI.me`, `authAPI.logout` (`POST /api/auth/logout`, always redirects to `/` in `finally`), `useGetMe`, and `useUpdateMe` (`PUT /api/auth/me` invalidating `["auth-me"]`).
- `src/api/config.ts`: `fetchUIConfig` calling `GET /api/config`, populating exact key + `snakeToCamel` + `camelToSnake` boolean values, returning `{}` on error.
- `src/hooks/auth/use-auth.tsx`: Enable `useGetMe` only when `!isPublicPageRoute(pathname)`.
- `src/hooks/use-ui-config.tsx`: Query `["ui-config", user?.id ?? null, user?.role ?? null]` when `!isAuthLoading`; implement `isVisible`, `getGroup`, `hasAny`, `hasAll`, `refresh`.

- [ ] **Step 4: Run tests and verify they pass**

Run: `cd frontend && npm test`
Expected: PASS (both `auth-routes.test.ts` and `api-fetch.test.ts` pass).

- [ ] **Step 5: Commit**

```bash
git add frontend/src/errors frontend/src/api frontend/src/hooks frontend/src/lib/api-fetch.test.ts
git commit -m "feat(frontend): add credentialed api client, auth provider, and ui config hooks"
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
4. `GET /dashboard?tab=flags` with no cookies redirects to `getKeycloakLoginUrl("/dashboard?tab=flags")` when `NEXT_PUBLIC_REALM_NAME` is set, and to `/?error=...` when unset.
5. `GET /dashboard` with only `refresh_token` calls `POST ${backend}/api/auth/refresh` forwarding the `cookie` header:
   - When backend returns `200` with `Set-Cookie` headers, passes through and forwards every `Set-Cookie` header.
   - When backend returns `401` with cookie-clearing `Set-Cookie` headers, redirects to Keycloak login AND forwards those `Set-Cookie` headers.
   - When backend `fetch` throws (network error / timeout), fails closed and redirects to Keycloak login.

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

### Task 4: Theme, Global Styles, Providers, `ConfigGuard` & Public Landing Page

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
  - `src/app/page.tsx`: Server component reading `searchParams` (`error`, `error_description`) and rendering the sign-in screen.

- [ ] **Step 1: Create `frontend/src/styles/global.css`**

Use Tailwind v4 (`@import "tailwindcss";`, `@custom-variant dark (&:is(.dark *));`), CampusBook's clean OKLCH neutral palette tokens, root `:root { color-scheme: light dark; }` mapped to `<meta name="color-scheme">` (`&:has(> head > meta[name="color-scheme"][content="dark"])` / `light`), and native `<dialog>` scroll-containment rules (`dialog:modal { overscroll-behavior: contain; }`, `dialog::backdrop { overflow: hidden; overscroll-behavior: contain; }`).

- [ ] **Step 2: Implement `theme-provider.tsx`, `app-providers.tsx`, and `config-guard.tsx`**

- `theme-provider.tsx`: Wraps `next-themes` (`attribute="class" defaultTheme="system" enableSystem`) and syncs `<meta name="color-scheme">` to `"light"`, `"dark"`, or `"light dark"` whenever `theme` changes.
- `app-providers.tsx`: Mirrors CampusBook's provider tree plus `ErrorToastFromSearchParams` for `?error=` notifications.
- `config-guard.tsx`: Exact `ConfigGuard` semantics from CampusBook (`componentKey`, `anyOf`, `allOf`, `fallback`, `loadingFallback`) with zero role checks.

- [ ] **Step 3: Implement `src/app/layout.tsx`, `src/app/page.tsx`, and `src/app/not-found.tsx`**

- `layout.tsx`: Loads `Geist` and `Geist_Mono`, sets `<html lang="en" suppressHydrationWarning>`, includes `<meta name="color-scheme" content="light dark" />`, and wraps `{children}` in `<AppProviders>`.
- `page.tsx`: Semantic `<header>` + `<main>` with a single `<h1>`, displays an accessible `role="alert"` destructive banner if `?error=` or `?error_description=` is present, displays a configuration warning if `getKeycloakLoginUrl()` is `null` (disabling login), and renders a primary "Sign in with Keycloak" link (`<a href={loginUrl}>`) pointing to `/api/auth/login?realm=...&redirect_uri=...`.
- `not-found.tsx`: Simple semantic 404 screen with link back to `/`.

- [ ] **Step 4: Type-check, lint, and run tests**

Run: `cd frontend && npx tsc --noEmit && npm run lint && npm test`
Expected: Zero TypeScript errors, zero ESLint errors, all tests pass.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/styles frontend/src/components frontend/src/app
git commit -m "feat(frontend): add styles, providers, config guard, and public sign-in page"
```

---

### Task 5: Protected Shell, Sidebar, Native `<dialog>` Account Settings, Dashboard & Docs

**Files:**
- Create: `frontend/src/components/account-settings-dialog.tsx`
- Create: `frontend/src/components/sidebar-nav.tsx`
- Create: `frontend/src/app/(protected)/layout.tsx`
- Create: `frontend/src/app/(protected)/dashboard/page.tsx`
- Modify: `README.md`

**Interfaces:**
- Consumes: `src/hooks/auth`, `src/hooks/use-ui-config.tsx`, `src/api/auth.ts`, `src/components/config-guard.tsx`, `src/routes.ts`.
- Produces:
  - `AccountSettingsDialog`: Triggered from the sidebar user button; uses native `<dialog>` (`showModal()`, `closedby="any"` + pointerdown/pointerup fallback when `!('closedBy' in HTMLDialogElement.prototype)`), `<h1>` dialog title via `aria-labelledby`, accessible `<form>` for `PUT /api/auth/me` (`name`, `phone`) with Zod + React Hook Form (`mode: "onBlur"`, `aria-invalid`, `aria-describedby`, `autocomplete`), 3-state Light / Dark / System theme selector, and Sign Out button (`authAPI.logout()`).
  - `SidebarNav`: Semantic `<aside>` + `<nav aria-label="Primary">` rendering items gated by `useUIConfig` (`sidebar_nav_home`, `sidebar_nav_users`), loading skeletons while config loads, and the user profile button opening `AccountSettingsDialog`.
  - `/dashboard`: Displays authenticated `UserInfo` (name, email, role, status, verified badge, refresh profile action), live `/api/config` key/value permission table with a "Refresh permissions" button, and `<ConfigGuard>` demonstration cards (`sidebar_nav_users`, `user_list`, `user_edit_role`, `user_delete`).

- [ ] **Step 1: Implement `frontend/src/components/account-settings-dialog.tsx`**

Build the native `<dialog>` modal following the Modern Web Guidance dialog and forms rules:
- Open via `dialogRef.current.showModal()`; close via native close button (`type="button"`), `Esc`, or light-dismiss (`closedby="any"` with pointerdown/pointerup outside-rect fallback).
- Do not add `role="dialog"`, `aria-modal`, or custom focus traps.
- Display read-only `role`, `email`, `status`, and verification badge; editable `name` (`required`, `autocomplete="name"`) and `phone` (`type="tel"`, `autocomplete="tel"`) submitted via `useUpdateMe()`.
- Include 3-state Light / Dark / System theme buttons inside the settings modal (showing current resolved system scheme on the System option).
- Include Sign Out button invoking `authAPI.logout()`.

- [ ] **Step 2: Implement `sidebar-nav.tsx`, `(protected)/layout.tsx`, and `(protected)/dashboard/page.tsx`**

- `sidebar-nav.tsx`: Renders the signed-in user trigger (with initials avatar + skeleton while `isAuthLoading`), plus navigation entries filtered strictly through `isVisible(...)` (`sidebar_nav_home` → `/dashboard`, `sidebar_nav_users` → `/dashboard#admin-permissions` badge).
- `(protected)/layout.tsx`: Responsive flex shell with `<SidebarNav />` and `<main id="main-content">` (with skip link).
- `(protected)/dashboard/page.tsx`: Single `<h1>`, three focused cards:
  1. **Session & Profile** (live data from `useAuth()` + "Account settings" trigger button + "Sign out" button).
  2. **Evaluated UI Permissions (`/api/config`)** (renders every snake_case flag returned by `GET /api/config` as granted/denied badges + "Refresh" button calling `refresh()`).
  3. **Authorization Guards (`<ConfigGuard>`)** (demonstrates `ConfigGuard` on `sidebar_nav_users`, `user_edit`, and `user_delete` with explicit denied fallbacks — zero role checks in JSX).

- [ ] **Step 3: Update root `README.md`**

Add a concise **Frontend (AuthN/AuthZ Starter)** section explaining `cd frontend`, `cp .env.example .env.local`, `npm install`, `npm run dev`, and `npm test`.

- [ ] **Step 4: Run full verification suite**

Run: `cd frontend && npm test && npx tsc --noEmit && npm run lint && npm run build`
Expected:
- All Node unit tests pass.
- `tsc --noEmit` exits 0.
- `eslint` exits 0 with no errors.
- `next build` succeeds cleanly and compiles `/`, `/dashboard`, and middleware.

- [ ] **Step 5: Commit**

```bash
git add frontend/ README.md
git commit -m "feat(frontend): add protected dashboard shell, account settings dialog, and docs"
```
