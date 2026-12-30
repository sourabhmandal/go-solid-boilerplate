# Frontend Agent Rules

Inherits general engineering principles from root `AGENTS.md`.

## Technology Stack
- Next.js 16 (App Router)
- React 19
- TypeScript + Zod
- Tailwind CSS 4 + shadcn/ui

## AuthN / AuthZ
- **No hardcoded role checks:** Never check `user?.role` to gate UI. Always use `<ConfigGuard componentKey="..." />` or `useUIConfig("...")` driven by backend `GET /api/config` (`internal/uiconfig/`).
- **HttpOnly cookies only:** Never store JWTs, access tokens, or refresh tokens in `localStorage`, `sessionStorage`, or client state.
- **Safe login redirects:** Always build Keycloak login URLs with `getKeycloakLoginUrl(returnToPath)` (`src/routes.ts`), preserving open-redirect validation and required `NEXT_PUBLIC_REALM_NAME` (`?realm=`).
- **Single-flight 401 handling:** Route all browser API calls through `src/api/fetch.ts` (or `createApiQueryHook` / `createApiMutationHook` in `src/api/hoc.ts`) with `credentials: "include"`.

## API Key Casing, Types & Data
- **Zod-first type definitions:** Define all DTOs and shared domain types in `src/types/` using Zod schemas and derive TypeScript types via `z.infer<typeof ...>`.
- Write all frontend DTOs, request payloads, and query params in `camelCase` only.
- `src/api/fetch.ts` automatically converts outgoing request bodies (`camelToSnakeKeys`) and query param keys (`camelToSnake`) to `snake_case` for the Go backend, and converts incoming backend `snake_case` JSON responses to `camelCase` (`snakeToCamelKeys`).
- Do not hand-write `snake_case` keys in frontend request payloads or manually convert keys at call sites.
- Never transform data values coming from the server unless explicitly requested (beyond the standard `snake_case` ↔ `camelCase` HTTP key boundary); clean up and normalize client form/request inputs before submission.

## Routing & UI
- Place protected pages under `src/app/(protected)/` (automatically guarded by `src/middleware.ts`); register sidebar links in `NAV_MAIN_ITEMS` (`src/components/app-sidebar.tsx`) with a matching `KnownUIConfigKey` (`src/types/ui-config.types.ts`).
- Place public pages outside `src/app/(protected)/` and add them to `PUBLIC_PAGE_ROUTES` in `src/routes.ts`.
- **Never modify shadcn/ui components (`src/components/ui/`):** Treat all files inside `src/components/ui/` as read-only primitives installed by the shadcn CLI; always customize via their public extendable props (`className`, `variant`, `size`, `asChild`, slot props, composition) or wrapper components outside `src/components/ui/`.
- Use Tailwind theme tokens in `src/styles/global.css`; avoid unnecessary custom CSS overrides.
- **ui-sdk:** Before using `ui-sdk`, follow the `ui-sdk` skill if it's installed, and read `node_modules/@ui-sdk/react/docs/llms.txt`. To build a new component, also search `node_modules/@ui-sdk/react/docs/core.md` by heading, and read `rendering.md` next to it.

## Code Quality & Pre-PR Checklist
- [ ] No `console.log` statements in production paths
- [ ] No direct modifications to installed shadcn/ui components in `src/components/ui/`
- [ ] All DTOs and request payloads use Zod + `camelCase`
- [ ] No hardcoded role checks or client-side token storage
- [ ] Tests cover happy paths and failure/edge cases
- [ ] Dependencies declared in `frontend/package.json`

## Verification
```bash
cd frontend && npm test && npx tsc --noEmit && npm run lint && npm run build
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
