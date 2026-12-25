import { describe, it } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import * as nodeModule from "node:module";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { NextRequest } from "next/server.js";
import { DASHBOARD_PAGE_ROUTE, getKeycloakLoginUrl } from "../routes.ts";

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
  ]) {
    if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) {
      return pathToFileURL(candidate).href;
    }
  }
  return null;
}

registerHooksFn({
  resolve(specifier, context, nextResolve) {
    if (specifier === "next/server") {
      return nextResolve("next/server.js", context);
    }
    if (specifier.startsWith("@/")) {
      const resolved = resolveTsFile(path.join(srcRoot, specifier.slice(2)));
      if (resolved) return nextResolve(resolved, context);
    }
    if (
      (specifier.startsWith("./") || specifier.startsWith("../")) &&
      context.parentURL?.startsWith("file://")
    ) {
      const parentPath = fileURLToPath(context.parentURL);
      if (parentPath.startsWith(srcRoot)) {
        const resolved = resolveTsFile(path.resolve(path.dirname(parentPath), specifier));
        if (resolved) return nextResolve(resolved, context);
      }
    }
    return nextResolve(specifier, context);
  },
});

describe("Auth middleware", () => {
  it("allows unauthenticated public landing route and redirects signed-in users to /dashboard", async () => {
    const { middleware } = await import("../middleware.ts");

    const publicRes = await middleware(new NextRequest("http://localhost:3000/"));
    assert.equal(publicRes.headers.get("x-middleware-next"), "1");

    const authedAccessRes = await middleware(
      new NextRequest("http://localhost:3000/", {
        headers: { cookie: "access_token=abc" },
      }),
    );
    assert.equal(authedAccessRes.status, 307);
    assert.equal(authedAccessRes.headers.get("location"), `http://localhost:3000${DASHBOARD_PAGE_ROUTE}`);

    const authedRefreshRes = await middleware(
      new NextRequest("http://localhost:3000/", {
        headers: { cookie: "refresh_token=xyz" },
      }),
    );
    assert.equal(authedRefreshRes.status, 307);
    assert.equal(authedRefreshRes.headers.get("location"), `http://localhost:3000${DASHBOARD_PAGE_ROUTE}`);

    // Must NOT redirect loop when / carries ?error= or ?error_description= alongside a stale cookie
    const errorWithCookieRes = await middleware(
      new NextRequest("http://localhost:3000/?error=access_denied", {
        headers: { cookie: "refresh_token=stale" },
      }),
    );
    assert.equal(errorWithCookieRes.headers.get("x-middleware-next"), "1");

    const errorDescWithCookieRes = await middleware(
      new NextRequest("http://localhost:3000/?error_description=Realm+missing", {
        headers: { cookie: "access_token=stale" },
      }),
    );
    assert.equal(errorDescWithCookieRes.headers.get("x-middleware-next"), "1");
  });

  it("anchors matcher exclusions so prefix-matching protected pages are still guarded", async () => {
    const { config } = await import("../middleware.ts");
    const matcherPattern = config.matcher[0];
    const re = new RegExp(`^${matcherPattern}$`);

    // Protected routes sharing prefixes with static/API exclusions MUST match middleware
    assert.equal(re.test("/api-keys"), true);
    assert.equal(re.test("/images-gallery"), true);
    assert.equal(re.test("/robots-settings"), true);
    assert.equal(re.test("/dashboard"), true);

    // Excluded routes MUST NOT match middleware
    assert.equal(re.test("/api/health"), false);
    assert.equal(re.test("/api"), false);
    assert.equal(re.test("/images/logo.png"), false);
    assert.equal(re.test("/favicon.ico"), false);
    assert.equal(re.test("/robots.txt"), false);
    assert.equal(re.test("/sitemap.xml"), false);
  });

  it("passes through protected route with access_token and redirects unauthenticated requests", async () => {
    const { middleware } = await import("../middleware.ts");
    const prevRealm = process.env.NEXT_PUBLIC_REALM_NAME;

    try {
      const okRes = await middleware(
        new NextRequest("http://localhost:3000/dashboard", {
          headers: { cookie: "access_token=valid-token" },
        }),
      );
      assert.equal(okRes.headers.get("x-middleware-next"), "1");

      process.env.NEXT_PUBLIC_REALM_NAME = "demo";
      const unauthedRes = await middleware(
        new NextRequest("http://localhost:3000/users?search=bob"),
      );
      assert.equal(unauthedRes.status, 307);
      assert.equal(unauthedRes.headers.get("location"), getKeycloakLoginUrl("/users?search=bob"));

      delete process.env.NEXT_PUBLIC_REALM_NAME;
      const missingRealmRes = await middleware(
        new NextRequest("http://localhost:3000/users?search=bob"),
      );
      assert.equal(missingRealmRes.status, 307);
      const loc = new URL(missingRealmRes.headers.get("location") ?? "");
      assert.equal(loc.pathname, "/");
      assert.ok(loc.searchParams.get("error")?.includes("realm"));
    } finally {
      if (prevRealm === undefined) delete process.env.NEXT_PUBLIC_REALM_NAME;
      else process.env.NEXT_PUBLIC_REALM_NAME = prevRealm;
    }
  });

  it("refreshes transparently on refresh_token, forwards Set-Cookie on 200/401, and fails closed on network error", async () => {
    const { middleware } = await import("../middleware.ts");
    const g = globalThis as Record<string, unknown>;
    const origFetch = g.fetch;
    const prevRealm = process.env.NEXT_PUBLIC_REALM_NAME;

    try {
      process.env.NEXT_PUBLIC_REALM_NAME = "demo";

      // 1. Successful refresh (200) forwards Set-Cookie and passes through
      let capturedCookieHeader = "";
      g.fetch = async (url: string, init?: RequestInit) => {
        assert.ok(String(url).endsWith("/api/auth/refresh"));
        assert.equal(init?.method, "POST");
        capturedCookieHeader = (init?.headers as Record<string, string>)?.cookie ?? "";
        const headers = new Headers();
        headers.append("set-cookie", "access_token=new-access; Path=/; HttpOnly");
        headers.append("set-cookie", "refresh_token=new-refresh; Path=/; HttpOnly");
        return new Response(JSON.stringify({ success: true }), { status: 200, headers });
      };

      const refreshedRes = await middleware(
        new NextRequest("http://localhost:3000/dashboard", {
          headers: { cookie: "refresh_token=old-refresh" },
        }),
      );
      assert.equal(capturedCookieHeader, "refresh_token=old-refresh");
      assert.equal(refreshedRes.headers.get("x-middleware-next"), "1");
      assert.deepEqual(refreshedRes.headers.getSetCookie(), [
        "access_token=new-access; Path=/; HttpOnly",
        "refresh_token=new-refresh; Path=/; HttpOnly",
      ]);

      // 2. Rejected refresh (401) redirects to login AND forwards cookie-clearing Set-Cookie headers
      g.fetch = async () => {
        const headers = new Headers();
        headers.append("set-cookie", "refresh_token=; Max-Age=0; Path=/; HttpOnly");
        return new Response(JSON.stringify({ error: "invalid_grant" }), { status: 401, headers });
      };

      const revokedRes = await middleware(
        new NextRequest("http://localhost:3000/dashboard", {
          headers: { cookie: "refresh_token=revoked" },
        }),
      );
      assert.equal(revokedRes.status, 307);
      assert.equal(revokedRes.headers.get("location"), getKeycloakLoginUrl("/dashboard"));
      assert.deepEqual(revokedRes.headers.getSetCookie(), [
        "refresh_token=; Max-Age=0; Path=/; HttpOnly",
      ]);

      // 3. Network failure / timeout fails closed to Keycloak login
      g.fetch = async () => {
        throw new Error("ECONNREFUSED");
      };

      const networkErrRes = await middleware(
        new NextRequest("http://localhost:3000/dashboard", {
          headers: { cookie: "refresh_token=old-refresh" },
        }),
      );
      assert.equal(networkErrRes.status, 307);
      assert.equal(networkErrRes.headers.get("location"), getKeycloakLoginUrl("/dashboard"));
    } finally {
      g.fetch = origFetch;
      if (prevRealm === undefined) delete process.env.NEXT_PUBLIC_REALM_NAME;
      else process.env.NEXT_PUBLIC_REALM_NAME = prevRealm;
    }
  });
});
