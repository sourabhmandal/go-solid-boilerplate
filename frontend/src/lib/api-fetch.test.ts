import { describe, it } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import * as nodeModule from "node:module";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { getKeycloakLoginUrl } from "../routes.ts";

const srcRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

type ResolveContext = { parentURL?: string };
type ResolveNext = (specifier: string, context: ResolveContext) => unknown;
const registerHooksFn = (
  nodeModule as unknown as {
    registerHooks: (hooks: {
      resolve: (specifier: string, context: ResolveContext, nextResolve: ResolveNext) => unknown;
    }) => void;
  }
).registerHooks;

function resolveTsFile(basePath: string): string | null {
  for (const candidate of [
    basePath,
    `${basePath}.ts`,
    `${basePath}.tsx`,
    path.join(basePath, "index.ts"),
    path.join(basePath, "index.tsx"),
  ]) {
    if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) {
      return pathToFileURL(candidate).href;
    }
  }
  return null;
}

registerHooksFn({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith("@/")) {
      const resolved = resolveTsFile(path.join(srcRoot, specifier.slice(2)));
      if (resolved) {
        return nextResolve(resolved, context);
      }
    }
    if (
      (specifier.startsWith("./") || specifier.startsWith("../")) &&
      context.parentURL?.startsWith("file://")
    ) {
      const parentPath = fileURLToPath(context.parentURL);
      if (parentPath.startsWith(srcRoot)) {
        const resolved = resolveTsFile(path.resolve(path.dirname(parentPath), specifier));
        if (resolved) {
          return nextResolve(resolved, context);
        }
      }
    }
    return nextResolve(specifier, context);
  },
});

describe("API fetch client & single-flight 401 redirect", () => {
  it("sends credentials: include, appends query params, and converts snake_case keys to camelCase", async () => {
    const { apiGet } = await import("../api/fetch.ts");
    const g = globalThis as Record<string, unknown>;
    const origFetch = g.fetch;
    let capturedUrl = "";
    let capturedInit: RequestInit | undefined;

    try {
      g.fetch = async (url: string, init?: RequestInit) => {
        capturedUrl = url;
        capturedInit = init;
        return new Response(
          JSON.stringify({
            has_next: true,
            next_offset: 10,
            users: [{ id: "u-1", email_verified: true }],
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      };

      const res = await apiGet<{
        hasNext: boolean;
        nextOffset: number;
        users: Array<{ id: string; emailVerified: boolean }>;
      }>("/api/users", {}, { limit: 10, offset: 0, search: "alice", status: ["ACTIVE"] });

      assert.equal(capturedInit?.credentials, "include");
      const parsedUrl = new URL(capturedUrl);
      assert.equal(parsedUrl.pathname, "/api/users");
      assert.equal(parsedUrl.searchParams.get("limit"), "10");
      assert.equal(parsedUrl.searchParams.get("offset"), "0");
      assert.equal(parsedUrl.searchParams.get("search"), "alice");
      assert.equal(parsedUrl.searchParams.get("status"), "ACTIVE");
      assert.deepEqual(res, {
        hasNext: true,
        nextOffset: 10,
        users: [{ id: "u-1", emailVerified: true }],
      });
    } finally {
      g.fetch = origFetch;
    }
  });

  it("redirects once across concurrent 401 responses, ignores 403, and falls back to /?error when realm is unset", async () => {
    const { apiGet, handleApiError, resetRedirectStateForTests } = await import("../api/fetch.ts");
    const g = globalThis as Record<string, unknown>;
    const origWindow = g.window;
    const origFetch = g.fetch;
    const prevRealm = process.env.NEXT_PUBLIC_REALM_NAME;
    const redirectedUrls: string[] = [];

    try {
      process.env.NEXT_PUBLIC_REALM_NAME = "demo";
      resetRedirectStateForTests();
      g.window = {
        location: {
          pathname: "/home",
          search: "?tab=1",
          replace(url: string) {
            redirectedUrls.push(url);
          },
        },
      };

      handleApiError(403, { statusCode: 403, code: "FORBIDDEN", message: "" });
      assert.equal(redirectedUrls.length, 0);

      g.fetch = async () =>
        new Response(JSON.stringify({ message: "authentication required" }), {
          status: 401,
          headers: { "Content-Type": "application/json" },
        });

      await Promise.all([
        assert.rejects(() => apiGet("/api/auth/me"), /authentication required/),
        assert.rejects(() => apiGet("/api/config"), /authentication required/),
      ]);

      assert.equal(redirectedUrls.length, 1);
      assert.equal(redirectedUrls[0], getKeycloakLoginUrl("/home?tab=1"));

      // When NEXT_PUBLIC_REALM_NAME is unset, redirect safely to /?error=... instead of /api/auth/login
      delete process.env.NEXT_PUBLIC_REALM_NAME;
      resetRedirectStateForTests();
      redirectedUrls.length = 0;

      await assert.rejects(() => apiGet("/api/auth/me"), /authentication required/);
      assert.equal(redirectedUrls.length, 1);
      assert.ok(redirectedUrls[0].startsWith("/?error="));
    } finally {
      g.window = origWindow;
      g.fetch = origFetch;
      if (prevRealm === undefined) delete process.env.NEXT_PUBLIC_REALM_NAME;
      else process.env.NEXT_PUBLIC_REALM_NAME = prevRealm;
      resetRedirectStateForTests();
    }
  });
});

describe("normalizeAuthMe", () => {
  it("normalizes mixed-case and unknown roles safely and derives fallback names", async () => {
    const { normalizeAuthMe } = await import("../api/auth.ts");

    assert.equal(normalizeAuthMe(null), null);
    assert.equal(normalizeAuthMe({ authenticated: false }), null);

    const adminUser = normalizeAuthMe({
      authenticated: true,
      user: { id: "u-1", email: "admin@example.com", role: "admin", status: "ACTIVE" },
      keycloak: { preferredUsername: "adminuser", emailVerified: true, realm: "demo" },
    });
    assert.equal(adminUser?.role, "ADMIN");
    assert.equal(adminUser?.name, "adminuser");
    assert.equal(adminUser?.emailVerified, true);
    assert.equal(adminUser?.realm, "demo");

    const unknownRoleUser = normalizeAuthMe({
      authenticated: true,
      user: { id: "u-2", email: "bob@example.com", role: "SUPER_UNKNOWN" },
    });
    assert.equal(unknownRoleUser?.role, "GUEST");
    assert.equal(unknownRoleUser?.name, "bob");

    const missingRoleUser = normalizeAuthMe({
      authenticated: true,
      user: { id: "u-3", email: "carol@example.com" },
    });
    assert.equal(missingRoleUser?.role, "GUEST");
  });
});

describe("authAPI.logout", () => {
  it("redirects to / on success and stays on page when logout fails", async () => {
    const { authAPI } = await import("../api/auth.ts");
    const g = globalThis as Record<string, unknown>;
    const origWindow = g.window;
    const origFetch = g.fetch;

    try {
      // Failure case: should NOT navigate away
      const locationState = { pathname: "/home", href: "/home" };
      g.window = { location: locationState };
      g.fetch = async () =>
        new Response(JSON.stringify({ message: "backend unavailable" }), {
          status: 500,
          headers: { "Content-Type": "application/json" },
        });

      const failRes = await authAPI.logout();
      assert.equal(failRes.success, false);
      assert.equal(locationState.href, "/home");

      // Success case: should navigate to /
      g.fetch = async () =>
        new Response(JSON.stringify({ success: true, message: "logged out" }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });

      const okRes = await authAPI.logout();
      assert.equal(okRes.success, true);
      assert.equal(locationState.href, "/");
    } finally {
      g.window = origWindow;
      g.fetch = origFetch;
    }
  });
});

describe("fetchUIConfig", () => {
  it("preserves exact raw keys (including digits and acronyms) plus camelCase aliases and fails closed on error", async () => {
    const { fetchUIConfig } = await import("../api/config.ts");
    const g = globalThis as Record<string, unknown>;
    const origFetch = g.fetch;

    try {
      g.fetch = async () =>
        new Response(
          JSON.stringify({
            sidebar_nav_home: true,
            sidebar_nav_users: false,
            step_2_view: true,
            user_API_read: true,
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );

      const cfg = await fetchUIConfig();
      assert.equal(cfg.sidebar_nav_home, true);
      assert.equal(cfg.sidebarNavHome, true);
      assert.equal(cfg.sidebar_nav_users, false);
      assert.equal(cfg.sidebarNavUsers, false);
      assert.equal(cfg.step_2_view, true);
      assert.equal(cfg.user_API_read, true);

      g.fetch = async () => {
        throw new Error("network down");
      };
      const emptyCfg = await fetchUIConfig();
      assert.deepEqual(emptyCfg, {});
    } finally {
      g.fetch = origFetch;
    }
  });
});

describe("User management API helpers", () => {
  it("strips userId from PUT mutation bodies via transform helpers", async () => {
    const { toUpdateUserBody, toUpdateUserRoleBody } = await import("../api/user.ts");

    assert.deepEqual(
      toUpdateUserBody({ userId: "u-1", name: "Alice", status: "ACTIVE" }),
      { name: "Alice", status: "ACTIVE" },
    );
    assert.deepEqual(
      toUpdateUserRoleBody({ userId: "u-1", role: "ADMIN" }),
      { role: "ADMIN" },
    );
  });

  it("sends PUT /api/users/:id/role with { role } and DELETE /api/users/:id with credentials: include", async () => {
    const { apiPut, apiDelete } = await import("../api/fetch.ts");
    const { API_USER_BY_ID_ROUTE, API_USER_ROLE_ROUTE } = await import("../routes.ts");
    const { toUpdateUserRoleBody } = await import("../api/user.ts");
    const g = globalThis as Record<string, unknown>;
    const origFetch = g.fetch;
    const calls: Array<{ url: string; method?: string; body?: unknown; credentials?: RequestCredentials }> = [];

    try {
      g.fetch = async (url: string, init?: RequestInit) => {
        calls.push({
          url,
          method: init?.method,
          body: init?.body ? JSON.parse(String(init.body)) : undefined,
          credentials: init?.credentials,
        });
        return new Response(
          JSON.stringify({ id: "u-1", role: "ADMIN", success: true }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      };

      await apiPut(API_USER_ROLE_ROUTE("u-1"), toUpdateUserRoleBody({ userId: "u-1", role: "ADMIN" }));
      await apiDelete(API_USER_BY_ID_ROUTE("u-1"));

      assert.equal(calls.length, 2);
      assert.equal(new URL(calls[0].url).pathname, "/api/users/u-1/role");
      assert.equal(calls[0].method, "PUT");
      assert.deepEqual(calls[0].body, { role: "ADMIN" });
      assert.equal(calls[0].credentials, "include");

      assert.equal(new URL(calls[1].url).pathname, "/api/users/u-1");
      assert.equal(calls[1].method, "DELETE");
      assert.equal(calls[1].credentials, "include");
    } finally {
      g.fetch = origFetch;
    }
  });

  it("transforms camelCase request payloads and query params to snake_case across API helpers", async () => {
    const { apiGet, apiPost, apiPut, apiDelete } = await import("../api/fetch.ts");
    const g = globalThis as Record<string, unknown>;
    const origFetch = g.fetch;
    const calls: Array<{ url: string; method?: string; body?: unknown }> = [];

    try {
      g.fetch = async (url: string, init?: RequestInit) => {
        calls.push({
          url,
          method: init?.method,
          body: init?.body ? JSON.parse(String(init.body)) : undefined,
        });
        return new Response(JSON.stringify({ ok: true }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      };

      await apiGet("/api/users", {}, { pageSize: 20, sortBy: "createdAt" });
      await apiPost("/api/items", { firstName: "Ada", metaInfo: { phoneNumber: "123" } });
      await apiPut("/api/items/1", { emailVerified: true, nestedList: [{ itemId: 7 }] });
      await apiDelete("/api/items/1", {}, { hardDelete: true });

      const getUrl = new URL(calls[0].url);
      assert.equal(getUrl.searchParams.get("page_size"), "20");
      assert.equal(getUrl.searchParams.get("sort_by"), "createdAt");

      assert.deepEqual(calls[1].body, { first_name: "Ada", meta_info: { phone_number: "123" } });
      assert.deepEqual(calls[2].body, { email_verified: true, nested_list: [{ item_id: 7 }] });

      const delUrl = new URL(calls[3].url);
      assert.equal(delUrl.searchParams.get("hard_delete"), "true");
    } finally {
      g.fetch = origFetch;
    }
  });
});
