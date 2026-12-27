import { z } from "zod";
import { userInfoSchema } from "./user.types";

export const logoutResponseSchema = z.object({
  success: z.boolean(),
  message: z.string(),
});
export type LogoutResponse = z.infer<typeof logoutResponseSchema>;

export const authMeResponseSchema = z.object({
  authenticated: z.boolean(),
  user: z
    .object({
      id: z.string().optional(),
      email: z.string().optional(),
      name: z.string().optional(),
      role: z.string().optional(),
      picture: z.string().optional(),
      status: z.string().optional(),
      emailVerified: z.boolean().optional(),
      email_verified: z.boolean().optional(),
      isActive: z.union([z.number(), z.boolean()]).optional(),
      phone: z.string().optional(),
      createdAt: z.string().optional(),
      updatedAt: z.string().optional(),
    })
    .optional(),
  keycloak: z
    .object({
      sub: z.string().optional(),
      email: z.string().optional(),
      name: z.string().optional(),
      picture: z.string().optional(),
      preferredUsername: z.string().optional(),
      emailVerified: z.boolean().optional(),
      email_verified: z.boolean().optional(),
      role: z.string().optional(),
      roles: z.union([z.array(z.string()), z.string()]).optional(),
      phone: z.string().optional(),
      realm: z.string().optional(),
    })
    .optional(),
  expiresAt: z.string().optional(),
  error: z.string().optional(),
});
export type AuthMeResponse = z.infer<typeof authMeResponseSchema>;

export const authContextSchema = z.object({
  user: userInfoSchema.nullable(),
  isLoading: z.boolean(),
});
export type AuthContextType = z.infer<typeof authContextSchema>;
