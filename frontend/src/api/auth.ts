import { useQuery } from "@tanstack/react-query";
import { ToastableError } from "@/errors/base";
import {
  ROLES,
  type AuthMeResponse,
  type LogoutResponse,
  type Role,
  type UpdateUserRequest,
  type UserDetailResponse,
  type UserInfo,
} from "@/types";
import {
  API_AUTH_LOGOUT_ROUTE,
  API_AUTH_ME_ROUTE,
  LANDING_PAGE_ROUTE,
} from "@/routes";
import { apiGet, apiPost } from "@/api/fetch";
import { createApiMutationHook } from "@/api/hoc";

const VALID_ROLE_SET = new Set<string>(ROLES);

/**
 * Normalizes a GET /api/auth/me response into a typed UserInfo object aligned
 * with go-backend-template's DEVELOPER | ADMIN | USER | GUEST role hierarchy.
 */
export function normalizeAuthMe(res: AuthMeResponse | null): UserInfo | null {
  if (!res || !res.authenticated) {
    return null;
  }

  const user = res.user;
  const claims = res.keycloak;
  const claimsPrimaryRole =
    claims?.role ??
    (Array.isArray(claims?.roles) ? claims.roles[0] : claims?.roles);
  const rawRole = (user?.role || claimsPrimaryRole || "GUEST").trim().toUpperCase();
  const role: Role = VALID_ROLE_SET.has(rawRole) ? (rawRole as Role) : "GUEST";

  const email = user?.email || claims?.email || "";
  const emailPrefix = email.includes("@") ? email.split("@")[0] : "";
  const name =
    user?.name?.trim() ||
    claims?.name?.trim() ||
    claims?.preferredUsername?.trim() ||
    emailPrefix ||
    "User";

  const roles = Array.isArray(claims?.roles)
    ? claims.roles
    : claimsPrimaryRole
      ? [claimsPrimaryRole]
      : [role];

  return {
    id: user?.id || claims?.sub || "",
    email,
    name,
    picture: user?.picture || claims?.picture || "",
    role,
    roles,
    status: user?.status || "ACTIVE",
    emailVerified: Boolean(
      user?.emailVerified ??
        user?.email_verified ??
        claims?.emailVerified ??
        claims?.email_verified ??
        false,
    ),
    phone: user?.phone || claims?.phone || undefined,
    isActive: Boolean(user?.isActive ?? true),
    realm: claims?.realm,
    createdAt: user?.createdAt,
    updatedAt: user?.updatedAt,
  };
}

export class AuthAPI {
  async me(showToast: boolean = false, signal?: AbortSignal): Promise<UserInfo | null> {
    try {
      const res = await apiGet<AuthMeResponse>(API_AUTH_ME_ROUTE, {}, {}, { signal });
      return normalizeAuthMe(res);
    } catch (error) {
      if (showToast) {
        if (error instanceof ToastableError) {
          throw error;
        }
        const message = error instanceof Error ? error.message : "Failed to fetch user";
        throw new ToastableError(401, {
          statusCode: 401,
          code: "AUTH_ERROR",
          message,
        });
      }
      return null;
    }
  }

  async logout(): Promise<LogoutResponse> {
    try {
      const res = await apiPost<LogoutResponse>(API_AUTH_LOGOUT_ROUTE, {});
      if (res?.success && typeof window !== "undefined" && window.location.pathname !== LANDING_PAGE_ROUTE) {
        window.location.href = LANDING_PAGE_ROUTE;
      }
      return res;
    } catch (error) {
      return {
        success: false,
        message: error instanceof Error ? error.message : "Logout failed",
      };
    }
  }
}

export const authAPI = new AuthAPI();

export function useGetMe(options?: { enabled?: boolean }) {
  return useQuery<UserInfo | null, Error>({
    queryKey: ["auth-me"],
    queryFn: ({ signal }) => authAPI.me(false, signal),
    ...options,
  });
}

export const useUpdateMe = createApiMutationHook<UserDetailResponse, UpdateUserRequest>({
  method: "PUT",
  url: API_AUTH_ME_ROUTE,
  invalidateQueryKeys: [["auth-me"]],
  successMessage: "Profile updated successfully",
});
