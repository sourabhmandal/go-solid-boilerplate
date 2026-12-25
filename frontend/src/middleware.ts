import { NextResponse } from "next/server";
import type { NextRequest } from "next/server";
import {
  API_AUTH_REFRESH_ROUTE,
  DASHBOARD_PAGE_ROUTE,
  getBackendBaseUrl,
  getKeycloakLoginUrl,
  isPublicPageRoute,
  LANDING_PAGE_ROUTE,
} from "./routes";

const ACCESS_TOKEN_COOKIE = "access_token";
const REFRESH_TOKEN_COOKIE = "refresh_token";
const REFRESH_TIMEOUT_MS = 5_000;

function readCookie(request: NextRequest, name: string): string {
  return request.cookies.get(name)?.value.trim() ?? "";
}

function forwardSetCookies(source: Response, target: NextResponse): void {
  for (const cookie of source.headers.getSetCookie()) {
    target.headers.append("set-cookie", cookie);
  }
}

function redirectToKeycloakLogin(request: NextRequest, source?: Response): NextResponse {
  const { pathname, search } = request.nextUrl;
  const loginUrl = getKeycloakLoginUrl(`${pathname}${search}`);

  const targetUrl = loginUrl
    ? new URL(loginUrl, request.url)
    : (() => {
        const fallback = new URL(LANDING_PAGE_ROUTE, request.url);
        fallback.searchParams.set(
          "error",
          "Authentication realm (NEXT_PUBLIC_REALM_NAME) is not configured",
        );
        return fallback;
      })();

  const response = NextResponse.redirect(targetUrl);
  if (source) {
    forwardSetCookies(source, response);
  }
  return response;
}

async function refreshSession(request: NextRequest): Promise<Response | null> {
  const cookieHeader = request.headers.get("cookie");
  if (!cookieHeader) {
    return null;
  }

  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), REFRESH_TIMEOUT_MS);

  try {
    return await fetch(`${getBackendBaseUrl()}${API_AUTH_REFRESH_ROUTE}`, {
      method: "POST",
      headers: { cookie: cookieHeader },
      cache: "no-store",
      signal: controller.signal,
    });
  } catch {
    return null;
  } finally {
    clearTimeout(timeoutId);
  }
}

/**
 * Enforces server-side authentication on all page routes:
 * - Public routes remain accessible without a session (`/` redirects signed-in users to /dashboard).
 * - Protected routes pass through with an active `access_token`, transparently refresh via
 *   `POST /api/auth/refresh` when only `refresh_token` is present, and redirect to Keycloak login
 *   whenever no session exists or refresh fails.
 */
export async function middleware(request: NextRequest) {
  const { pathname } = request.nextUrl;
  const accessToken = readCookie(request, ACCESS_TOKEN_COOKIE);
  const refreshToken = readCookie(request, REFRESH_TOKEN_COOKIE);
  const hasSession = Boolean(accessToken || refreshToken);

  if (isPublicPageRoute(pathname)) {
    const hasAuthError =
      request.nextUrl.searchParams.has("error") ||
      request.nextUrl.searchParams.has("error_description");
    if (pathname === LANDING_PAGE_ROUTE && hasSession && !hasAuthError) {
      return NextResponse.redirect(new URL(DASHBOARD_PAGE_ROUTE, request.url));
    }
    return NextResponse.next();
  }

  if (accessToken) {
    return NextResponse.next();
  }

  if (!refreshToken) {
    return redirectToKeycloakLogin(request);
  }

  const refreshResponse = await refreshSession(request);
  if (refreshResponse?.ok) {
    const response = NextResponse.next();
    forwardSetCookies(refreshResponse, response);
    return response;
  }

  return redirectToKeycloakLogin(request, refreshResponse ?? undefined);
}

export const config = {
  matcher: [
    "/((?!api(?:/|$)|_next/static(?:/|$)|_next/image(?:/|$)|favicon\\.ico$|robots\\.txt$|sitemap\\.xml$|images(?:/|$)).*)",
  ],
};
