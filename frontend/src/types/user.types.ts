import { z } from "zod";

export const roleSchema = z.enum(["DEVELOPER", "ADMIN", "USER", "GUEST"]);
export const ROLES = roleSchema.options;
export type Role = z.infer<typeof roleSchema>;

export const updateUserRequestSchema = z.object({
  name: z.string().optional(),
  email: z.string().optional(),
  phone: z.string().optional(),
  status: z.string().optional(),
  role: roleSchema.optional(),
  picture: z.string().optional(),
});
export type UpdateUserRequest = z.infer<typeof updateUserRequestSchema>;

export const listUsersParamsSchema = z.object({
  limit: z.number().optional(),
  offset: z.number().optional(),
  search: z.string().optional(),
  status: z.array(z.string()).optional(),
});
export type ListUsersParams = z.infer<typeof listUsersParamsSchema>;

export const updateUserByIdPayloadSchema = updateUserRequestSchema.extend({
  userId: z.string(),
});
export type UpdateUserByIdPayload = z.infer<typeof updateUserByIdPayloadSchema>;

export const updateUserRolePayloadSchema = z.object({
  userId: z.string(),
  role: roleSchema,
});
export type UpdateUserRolePayload = z.infer<typeof updateUserRolePayloadSchema>;

export const userInfoSchema = z.object({
  id: z.string(),
  email: z.string(),
  name: z.string(),
  picture: z.string(),
  role: roleSchema,
  roles: z.array(z.string()).optional(),
  status: z.string(),
  emailVerified: z.boolean(),
  phone: z.string().optional(),
  isActive: z.boolean(),
  realm: z.string().optional(),
  createdAt: z.string().optional(),
  updatedAt: z.string().optional(),
});
export type UserInfo = z.infer<typeof userInfoSchema>;

export const userItemResponseSchema = z.object({
  id: z.string(),
  name: z.string(),
  email: z.string(),
  picture: z.string(),
  role: roleSchema,
  roles: z.array(z.string()).optional(),
  status: z.string(),
  phone: z.string().nullable().optional(),
  emailVerified: z.boolean(),
  createdAt: z.string(),
  updatedAt: z.string(),
});
export type UserItemResponse = z.infer<typeof userItemResponseSchema>;

export const userDetailResponseSchema = userItemResponseSchema;
export type UserDetailResponse = z.infer<typeof userDetailResponseSchema>;

export const userListResponseSchema = z.object({
  users: z.array(userItemResponseSchema),
  total: z.number(),
  limit: z.number(),
  offset: z.number(),
  nextOffset: z.number().nullable().optional(),
  hasNext: z.boolean(),
});
export type UserListResponse = z.infer<typeof userListResponseSchema>;
