import { z } from "zod";

export const roleSchema = z.enum(["DEVELOPER", "ADMIN", "USER", "GUEST"]);
export const ROLES = roleSchema.options;
export type Role = z.infer<typeof roleSchema>;

export const USER_STATUS_OPTIONS = ["ACTIVE", "INACTIVE"] as const;
export type UserStatusFilter = (typeof USER_STATUS_OPTIONS)[number];

export const updateUserRequestSchema = z.object({
  name: z.string().optional(),
  email: z.string().optional(),
  phone: z.string().optional(),
  status: z.string().optional(),
  role: roleSchema.optional(),
  picture: z.string().optional(),
});
export type UpdateUserRequest = z.infer<typeof updateUserRequestSchema>;

export const updateUserRoleRequestSchema = z.object({
  role: roleSchema,
});
export type UpdateUserRoleRequest = z.infer<typeof updateUserRoleRequestSchema>;

export interface UserInfo {
  id: string;
  email: string;
  name: string;
  picture: string;
  role: Role;
  roles?: string[];
  status: string;
  emailVerified: boolean;
  phone?: string;
  isActive: boolean;
  realm?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface UserItemResponse {
  id: string;
  name: string;
  email: string;
  picture: string;
  role: Role;
  roles?: string[];
  status: string;
  phone?: string | null;
  emailVerified: boolean;
  createdAt: string;
  updatedAt: string;
}

export type UserDetailResponse = UserItemResponse;

export interface UserListResponse {
  users: UserItemResponse[];
  total: number;
  limit: number;
  offset: number;
  nextOffset?: number | null;
  hasNext: boolean;
}
