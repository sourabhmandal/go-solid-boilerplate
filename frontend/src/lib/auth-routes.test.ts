import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { camelToSnake, camelToSnakeKeys, snakeToCamelKeys } from "./transformers.ts";
import {
  API_USER_BY_ID_ROUTE,
  API_USER_ROLE_ROUTE,
  HOME_PAGE_ROUTE,
  USERS_PAGE_ROUTE,
  getBackendBaseUrl,
  getKeycloakLoginUrl,
  isPublicPageRoute,
  LANDING_PAGE_ROUTE,
} from "../routes.ts";

describe("isPublicPageRoute", () => {
  it("matches landing route and rejects protected or empty paths", () => {
    assert.equal(isPublicPageRoute(LANDING_PAGE_ROUTE), true);
    assert.equal(isPublicPageRoute(HOME_PAGE_ROUTE), false);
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
      assert.equal(getKeycloakLoginUrl("/home"), null);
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

  it("falls back to home for open-redirect and control-character payloads", () => {
    const prev = process.env.NEXT_PUBLIC_REALM_NAME;
    try {
      process.env.NEXT_PUBLIC_REALM_NAME = "demo";
      for (const unsafe of [
        "//evil.com",
        "/\\evil.com",
        "/\t/evil.com",
        "/\n/evil.com",
        "/\r\\evil.com",
        "/home\\evil",
        "https://evil.com/phish",
        "",
      ]) {
        const raw = getKeycloakLoginUrl(unsafe);
        assert.ok(raw);
        const url = new URL(raw);
        assert.ok(
          url.searchParams.get("redirect_uri")?.endsWith(HOME_PAGE_ROUTE),
          `expected home fallback for ${JSON.stringify(unsafe)}`,
        );
      }
    } finally {
      if (prev === undefined) delete process.env.NEXT_PUBLIC_REALM_NAME;
      else process.env.NEXT_PUBLIC_REALM_NAME = prev;
    }
  });

  it("falls back to http://localhost:8000 when NEXT_PUBLIC_BACKEND_BASE_URL is empty or whitespace", () => {
    const prev = process.env.NEXT_PUBLIC_BACKEND_BASE_URL;
    try {
      process.env.NEXT_PUBLIC_BACKEND_BASE_URL = "   ";
      assert.equal(getBackendBaseUrl(), "http://localhost:8000");
    } finally {
      if (prev === undefined) delete process.env.NEXT_PUBLIC_BACKEND_BASE_URL;
      else process.env.NEXT_PUBLIC_BACKEND_BASE_URL = prev;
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

  it("recursively converts camelCase keys to snake_case", () => {
    assert.equal(camelToSnake("emailVerified"), "email_verified");
    assert.equal(camelToSnake("userID"), "user_id");
    assert.equal(camelToSnake("already_snake"), "already_snake");
    assert.deepEqual(
      camelToSnakeKeys({
        emailVerified: true,
        pageSize: 20,
        nestedItems: [{ createdAt: "2026-01-01", userId: "u-1" }],
      }),
      {
        email_verified: true,
        page_size: 20,
        nested_items: [{ created_at: "2026-01-01", user_id: "u-1" }],
      },
    );
  });
});
