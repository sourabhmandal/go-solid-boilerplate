import type {
  ApiSuccessResponse,
  ListUsersParams,
  Role,
  UpdateUserByIdPayload,
  UpdateUserRequest,
  UpdateUserRolePayload,
  UserDetailResponse,
  UserListResponse,
} from "@/types";
import {
  API_USERS_ROUTE,
  API_USER_BY_ID_ROUTE,
  API_USER_ROLE_ROUTE,
} from "@/routes";
import { createApiMutationHook, createApiQueryHook } from "@/api/hoc";

export const useGetUsers = createApiQueryHook<UserListResponse, ListUsersParams>(
  ["users"],
  API_USERS_ROUTE,
);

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
  invalidateQueryKeys: [["users"], ["auth-me"]],
  successMessage: "User updated successfully",
});

export const useUpdateUserRole = createApiMutationHook<UserDetailResponse, UpdateUserRolePayload>({
  method: "PUT",
  url: ({ userId }) => API_USER_ROLE_ROUTE(userId),
  transformBody: toUpdateUserRoleBody,
  invalidateQueryKeys: [["users"], ["auth-me"]],
  successMessage: (_, variables) => `Role updated to ${variables.role}`,
});

export const useDeleteUserById = createApiMutationHook<ApiSuccessResponse, string>({
  method: "DELETE",
  url: (userId) => API_USER_BY_ID_ROUTE(userId),
  invalidateQueryKeys: [["users"]],
  successMessage: "User permanently deleted",
});
