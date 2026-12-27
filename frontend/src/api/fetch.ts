import { z } from "zod";
import type { ErrorDetails } from "@/types";
import { toast } from "sonner";
import { camelToSnake, camelToSnakeKeys, snakeToCamelKeys } from "@/lib/transformers";
import {
  getBackendBaseUrl,
  getKeycloakLoginUrl,
  LANDING_PAGE_ROUTE,
} from "@/routes";

export const queryParamValueSchema = z.union([
  z.string(),
  z.number(),
  z.boolean(),
  z.array(z.number()),
  z.array(z.string()),
  z.null(),
  z.undefined(),
]);
export type QueryParamValue = z.infer<typeof queryParamValueSchema>;

function getApiUrl(url: string): URL {
  if (url.startsWith("http://") || url.startsWith("https://")) {
    return new URL(url);
  }
  const cleanPath = url.startsWith("/") ? url : `/${url}`;
  return new URL(cleanPath, getBackendBaseUrl());
}

async function parseJsonBody<T>(
  res: Response,
  options?: { skipKeyTransform?: boolean },
): Promise<T | null> {
  const text = await res.text();
  if (!text) {
    return null;
  }

  try {
    const parsed: unknown = JSON.parse(text);
    return (options?.skipKeyTransform ? parsed : snakeToCamelKeys<T>(parsed)) as T;
  } catch {
    return null;
  }
}

function prepareHeaders(headers: Record<string, string> = {}): Record<string, string> {
  const reqHeaders: Record<string, string> = { ...headers };
  if (reqHeaders["Content-Type"] == null) {
    reqHeaders["Content-Type"] = "application/json";
  }
  return reqHeaders;
}

function buildSearchParams(
  params: Record<string | number, QueryParamValue>,
  options?: { skipKeyTransform?: boolean },
): URLSearchParams {
  const qp = new URLSearchParams();
  Object.entries(params).forEach(([rawKey, value]) => {
    if (value == null) return;
    const key = options?.skipKeyTransform ? rawKey : camelToSnake(rawKey);
    if (Array.isArray(value)) {
      if (value.length > 0) {
        qp.append(key, value.join(","));
      }
      return;
    }
    const strVal = String(value);
    if (strVal.length > 0) {
      qp.append(key, strVal);
    }
  });
  return qp;
}

function serializeJsonBody(
  body: unknown,
  options?: { skipKeyTransform?: boolean },
): string | undefined {
  if (body === undefined) {
    return undefined;
  }
  const payload = options?.skipKeyTransform ? body : camelToSnakeKeys(body);
  return JSON.stringify(payload);
}

function extractErrorMessage(jsonResponse: ErrorDetails | null, status: number): string {
  return jsonResponse?.message ?? jsonResponse?.error ?? `Request failed with status ${status}`;
}

export async function apiGet<T>(
  url: string,
  headers: Record<string, string> = {},
  params: Record<string | number, QueryParamValue> = {},
  init?: RequestInit,
  options?: { skipKeyTransform?: boolean },
): Promise<T> {
  const apiURL = getApiUrl(url);
  const qp = buildSearchParams(params, options);
  if (qp.size > 0) {
    apiURL.search = qp.toString();
  }

  const res = await fetch(apiURL.toString(), {
    method: "GET",
    headers: prepareHeaders(headers),
    credentials: "include",
    ...init,
  });

  const jsonResponse = await parseJsonBody<T & ErrorDetails>(res, options);
  if (!res.ok) {
    handleApiError(res.status, (jsonResponse ?? {}) as ErrorDetails, url);
    throw new Error(extractErrorMessage(jsonResponse as ErrorDetails | null, res.status));
  }
  return jsonResponse as T;
}

export async function apiPost<T>(
  url: string,
  body: unknown,
  headers: Record<string, string> = {},
  init?: RequestInit,
  options?: { skipKeyTransform?: boolean },
): Promise<T> {
  const apiURL = getApiUrl(url);
  const res = await fetch(apiURL.toString(), {
    method: "POST",
    headers: prepareHeaders(headers),
    credentials: "include",
    body: serializeJsonBody(body, options),
    ...init,
  });

  const jsonResponse = await parseJsonBody<T & ErrorDetails>(res, options);
  if (!res.ok) {
    handleApiError(res.status, (jsonResponse ?? {}) as ErrorDetails, url);
    throw new Error(extractErrorMessage(jsonResponse as ErrorDetails | null, res.status));
  }
  return jsonResponse as T;
}

export async function apiPut<T>(
  url: string,
  body: unknown,
  headers: Record<string, string> = {},
  init?: RequestInit,
  options?: { skipKeyTransform?: boolean },
): Promise<T> {
  const apiURL = getApiUrl(url);
  const res = await fetch(apiURL.toString(), {
    method: "PUT",
    headers: prepareHeaders(headers),
    credentials: "include",
    body: serializeJsonBody(body, options),
    ...init,
  });

  const jsonResponse = await parseJsonBody<T & ErrorDetails>(res, options);
  if (!res.ok) {
    handleApiError(res.status, (jsonResponse ?? {}) as ErrorDetails, url);
    throw new Error(extractErrorMessage(jsonResponse as ErrorDetails | null, res.status));
  }
  return jsonResponse as T;
}

export async function apiDelete<T>(
  url: string,
  headers: Record<string, string> = {},
  params: Record<string | number, QueryParamValue> = {},
  init?: RequestInit,
  options?: { skipKeyTransform?: boolean },
): Promise<T> {
  const apiURL = getApiUrl(url);
  const qp = buildSearchParams(params, options);
  if (qp.size > 0) {
    apiURL.search = qp.toString();
  }

  const res = await fetch(apiURL.toString(), {
    method: "DELETE",
    headers: prepareHeaders(headers),
    credentials: "include",
    ...init,
  });

  const jsonResponse = await parseJsonBody<T & ErrorDetails>(res, options);
  if (!res.ok) {
    handleApiError(res.status, (jsonResponse ?? {}) as ErrorDetails, url);
    throw new Error(extractErrorMessage(jsonResponse as ErrorDetails | null, res.status));
  }
  return jsonResponse as T;
}

let isRedirectingToLogin = false;

/**
 * Resets the single-flight 401 redirect guard (intended for unit tests).
 */
export function resetRedirectStateForTests(): void {
  isRedirectingToLogin = false;
}

/**
 * Redirects the browser to Keycloak login once per page lifecycle, preserving
 * the current relative path and query string. Falls back to /?error=... if
 * NEXT_PUBLIC_REALM_NAME is unset.
 */
function redirectToKeycloakLogin(): void {
  if (typeof window === "undefined" || isRedirectingToLogin) {
    return;
  }

  isRedirectingToLogin = true;
  const returnToPath = `${window.location.pathname ?? ""}${window.location.search ?? ""}`;
  const loginUrl = getKeycloakLoginUrl(returnToPath);
  if (loginUrl) {
    window.location.replace(loginUrl);
    return;
  }

  const fallbackParams = new URLSearchParams({
    error: "Authentication realm (NEXT_PUBLIC_REALM_NAME) is not configured",
  });
  window.location.replace(`${LANDING_PAGE_ROUTE}?${fallbackParams.toString()}`);
}

/**
 * Handles non-OK API responses: redirects once to Keycloak login on HTTP 401
 * or displays an error toast for other status codes when a message is present.
 */
export function handleApiError(status: number, jsonResponse: ErrorDetails, _url?: string): void {
  if (status === 401) {
    redirectToKeycloakLogin();
    return;
  }

  const message = jsonResponse?.message || jsonResponse?.error;
  if (message && typeof window !== "undefined") {
    toast.error(message, { position: "top-center", closeButton: true });
  }
}
