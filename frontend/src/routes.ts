// Page Routes
export const LANDING_PAGE_ROUTE = "/";
export const HOME_PAGE_ROUTE = "/home";
export const USERS_PAGE_ROUTE = "/users";
export const AWS_ACCOUNTS_PAGE_ROUTE = "/aws-accounts";
export const AWS_CONNECT_PAGE_ROUTE = "/aws-accounts/connect";

/**
 * Page routes accessible without an active session.
 * Every route outside this list is automatically guarded by src/middleware.ts.
 */
export const PUBLIC_PAGE_ROUTES = [LANDING_PAGE_ROUTE] as const;

/**
 * Returns true if the given pathname matches a public page route.
 */
export function isPublicPageRoute(pathname: string | null | undefined): boolean {
  if (!pathname) {
    return false;
  }

  const normalizedPath = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  return PUBLIC_PAGE_ROUTES.some(
    (route) =>
      normalizedPath === route ||
      (route !== "/" && normalizedPath.startsWith(`${route}/`)),
  );
}

// Backend AuthN & AuthZ API Routes
export const API_AUTH_LOGIN_ROUTE = "/api/auth/login";
export const API_AUTH_LOGOUT_ROUTE = "/api/auth/logout";
export const API_AUTH_ME_ROUTE = "/api/auth/me";
export const API_AUTH_REFRESH_ROUTE = "/api/auth/refresh";
export const API_CONFIG_ROUTE = "/api/config";

// Backend Keycloak UMA User Management Routes
export const API_USERS_ROUTE = "/api/users";
export const API_USER_BY_ID_ROUTE = (userId: string) =>
  `${API_USERS_ROUTE}/${encodeURIComponent(userId)}`;
export const API_USER_ROLE_ROUTE = (userId: string) =>
  `${API_USERS_ROUTE}/${encodeURIComponent(userId)}/role`;

// Backend AWS Onboarding & Coverage Routes
export const API_AWS_ONBOARDING_ROUTE = "/api/aws/onboarding";
export const API_AWS_ACCOUNTS_ROUTE = "/api/aws/accounts";
export const API_AWS_CONNECTIONS_ROUTE = "/api/aws/connections";
export const API_AWS_CHECKS_ROUTE = "/api/aws/checks";
export const API_AWS_CONNECTION_BY_ID_ROUTE = (id: string) =>
  `${API_AWS_CONNECTIONS_ROUTE}/${encodeURIComponent(id)}`;

/**
 * Returns the configured backend origin without trailing slashes.
 */
export function getBackendBaseUrl(): string {
  const configured = (process.env.NEXT_PUBLIC_BACKEND_BASE_URL ?? "").trim().replace(/\/+$/, "");
  return configured || "http://localhost:8000";
}

/**
 * Returns the configured frontend origin without trailing slashes, or empty string if unset.
 */
export function getFrontendBaseUrl(): string {
  return (process.env.NEXT_PUBLIC_BASE_URL ?? "").trim().replace(/\/+$/, "");
}

/**
 * Returns the configured Keycloak realm name required by GET /api/auth/login.
 */
export function getKeycloakRealm(): string {
  return (process.env.NEXT_PUBLIC_REALM_NAME ?? "").trim();
}

/**
 * Builds the backend Keycloak OAuth2 + PKCE login URL with a validated relative redirect target.
 * Returns null if NEXT_PUBLIC_REALM_NAME is not configured, preventing HTTP 400 errors on login.
 */
export function getKeycloakLoginUrl(returnToPath: string = HOME_PAGE_ROUTE): string | null {
  const realm = getKeycloakRealm();
  if (!realm) {
    return null;
  }

  const hasControlOrBackslash = /[\u0000-\u001f\u007f\\]/.test(returnToPath);
  const safePath =
    !hasControlOrBackslash &&
    returnToPath.startsWith("/") &&
    !returnToPath.startsWith("//")
      ? returnToPath
      : HOME_PAGE_ROUTE;

  const frontendBase = getFrontendBaseUrl();
  const redirectTarget = frontendBase ? `${frontendBase}${safePath}` : safePath;
  const params = new URLSearchParams({
    realm,
    redirect_uri: redirectTarget,
  });

  return `${getBackendBaseUrl()}${API_AUTH_LOGIN_ROUTE}?${params.toString()}`;
}
