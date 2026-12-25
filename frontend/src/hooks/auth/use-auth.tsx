"use client";

import { useMemo, type ReactNode } from "react";
import { usePathname } from "next/navigation";
import { useGetMe } from "@/api/auth";
import { isPublicPageRoute } from "@/routes";
import { AuthContext } from "@/hooks/auth/auth-context";
import type { AuthContextType } from "@/types";

export function AuthProvider({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const isPublicAuthPage = isPublicPageRoute(pathname);

  const { data: user, isLoading } = useGetMe({
    enabled: !isPublicAuthPage,
  });

  const value = useMemo<AuthContextType>(
    () => ({
      user: user ?? null,
      isLoading: !isPublicAuthPage && isLoading,
    }),
    [user, isLoading, isPublicAuthPage],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
