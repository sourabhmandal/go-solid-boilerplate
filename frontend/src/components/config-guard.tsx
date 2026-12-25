"use client";

import type { ReactNode } from "react";
import { useUIConfig } from "@/hooks/use-ui-config";
import type { UIConfigKey } from "@/types";

export interface ConfigGuardProps {
  componentKey?: UIConfigKey;
  anyOf?: UIConfigKey[];
  allOf?: UIConfigKey[];
  fallback?: ReactNode;
  loadingFallback?: ReactNode;
  children: ReactNode;
}

/**
 * Conditionally renders children based strictly on backend UI configuration flags
 * returned by GET /api/config. Contains zero hardcoded frontend role checks.
 */
export function ConfigGuard({
  componentKey,
  anyOf,
  allOf,
  fallback = null,
  loadingFallback = null,
  children,
}: ConfigGuardProps) {
  const { isVisible, hasAny, hasAll, isLoading } = useUIConfig();

  if (isLoading) {
    return loadingFallback !== null ? <>{loadingFallback}</> : null;
  }

  let allowed = true;
  if (componentKey) {
    allowed = isVisible(componentKey);
  } else if (anyOf && anyOf.length > 0) {
    allowed = hasAny(...anyOf);
  } else if (allOf && allOf.length > 0) {
    allowed = hasAll(...allOf);
  }

  if (!allowed) {
    return <>{fallback}</>;
  }

  return <>{children}</>;
}
