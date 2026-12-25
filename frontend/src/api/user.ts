import type {
  ApiSuccessResponse,
  Role,
  UpdateUserRequest,
  UserDetailResponse,
  UserListResponse,
} from "@/types";
import {
  API_USERS_ROUTE,
  API_USER_BY_ID_ROUTE,
  API_USER_ROLE_ROUTE,
} from "@/routes";
import { apiDelete, apiGet, apiPut, type QueryParamValue } from "@/api/fetch";
import { createApiMutationHook, createApiQueryHook } from "@/api/hoc";

export interface ListUsersParams extends Record<string, QueryParamValue> {
  limit?: number;
  offset?: number;
  search?: string;
  status?: string[];
}

export interface UpdateUserByIdPayload extends UpdateUserRequest {
  userId: string;
}

export interface UpdateUserRolePayload {
  userId: string;
  role: Role;
}

/**
 * Plain async helpers for Keycloak UMA user-management endpoints.
 */
export async function listUsersApi(
  params: ListUsersParams = {},
  signal?: AbortSignal,
): Promise<UserListResponse> {
  return await apiGet<UserListResponse>(API_USERS_ROUTE, {}, params, { signal });
}

export async function updateUserRoleApi(
  userId: string,
  role: Role,
): Promise<UserDetailResponse> {
  return await apiPut<UserDetailResponse>(API_USER_ROLE_ROUTE(userId), { role });
}

export async function deleteUserApi(userId: string): Promise<ApiSuccessResponse> {
  return await apiDelete<ApiSuccessResponse>(API_USER_BY_ID_ROUTE(userId));
}

export const useGetUsers = createApiQueryHook<UserListResponse, ListUsersParams>(
  ["users"],
  API_USERS_ROUTE,
);

const useGeneratedUserById = createApiQueryHook<UserDetailResponse, string>(
  ["user-by-id"],
  (userId) => API_USER_BY_ID_ROUTE(userId),
);

export function useGetUserById(userId: string) {
  return useGeneratedUserById(userId, { enabled: Boolean(userId) });
}

/**
 * Strips path-only `userId` from PUT /api/users/:id payloads.
 */
export function toUpdateUserBody({ userId: _userId, ...body }: UpdateUserByIdPayload): UpdateUserRequest {
  return body;
}

/**
 * Builds the PUT /api/users/:id/role request body without leaking `userId`.
 */
export function toUpdateUserRoleBody({ role }: UpdateUserRolePayload): { role: Role } {
  return { role };
}

export const useUpdateUserById = createApiMutationHook<UserDetailResponse, UpdateUserByIdPayload>({
  method: "PUT",
  url: ({ userId }) => API_USER_BY_ID_ROUTE(userId),
  transformBody: toUpdateUserBody,
  invalidateQueryKeys: [["users"], ["user-by-id"], ["auth-me"]],
  successMessage: "User updated successfully",
});

export const useUpdateUserRole = createApiMutationHook<UserDetailResponse, UpdateUserRolePayload>({
  method: "PUT",
  url: ({ userId }) => API_USER_ROLE_ROUTE(userId),
  transformBody: toUpdateUserRoleBody,
  invalidateQueryKeys: [["users"], ["user-by-id"], ["auth-me"]],
  successMessage: (_, variables) => `Role updated to ${variables.role}`,
});

export const useDeleteUserById = createApiMutationHook<ApiSuccessResponse, string>({
  method: "DELETE",
  url: (userId) => API_USER_BY_ID_ROUTE(userId),
  invalidateQueryKeys: [["users"]],
  successMessage: "User permanently deleted",
});
