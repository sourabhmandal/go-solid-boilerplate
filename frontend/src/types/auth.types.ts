import type { UserInfo } from "./user.types";

export interface LogoutResponse {
  success: boolean;
  message: string;
}

export interface AuthMeResponse {
  authenticated: boolean;
  user?: {
    id?: string;
    email?: string;
    name?: string;
    role?: string;
    picture?: string;
    status?: string;
    emailVerified?: boolean;
    email_verified?: boolean;
    isActive?: number | boolean;
    phone?: string;
    createdAt?: string;
    updatedAt?: string;
  };
  keycloak?: {
    sub?: string;
    email?: string;
    name?: string;
    picture?: string;
    preferredUsername?: string;
    emailVerified?: boolean;
    email_verified?: boolean;
    role?: string;
    roles?: string[] | string;
    phone?: string;
    realm?: string;
  };
  expiresAt?: string;
  error?: string;
}

export interface AuthContextType {
  user: UserInfo | null;
  isLoading: boolean;
}
