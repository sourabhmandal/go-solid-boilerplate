"use client";

import { createContext, useContext } from "react";
import type { AuthContextType } from "@/types";

export const AuthContext = createContext<AuthContextType | undefined>(undefined);

/**
 * Returns the authenticated user session state from AuthProvider.
 */
export function useAuth(): AuthContextType {
  const context = useContext(AuthContext);
  if (context === undefined) {
    throw new Error("useAuth must be used within an AuthProvider");
  }
  return context;
}
