"use client";

import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  type ReactNode,
} from "react";
import { useQuery } from "@tanstack/react-query";
import { fetchUIConfig } from "@/api/config";
import { useAuth } from "@/hooks/auth";
import type { UIConfigKey, UIConfigMap } from "@/types";

export interface UIConfigContextType {
  config: UIConfigMap;
  isLoading: boolean;
  isVisible: (componentKey: UIConfigKey) => boolean;
  getGroup: (groupName: string) => Record<string, boolean>;
  hasAny: (...keys: UIConfigKey[]) => boolean;
  hasAll: (...keys: UIConfigKey[]) => boolean;
  refresh: () => Promise<void>;
}

const EMPTY_CONFIG: UIConfigMap = {};

const UIConfigContext = createContext<UIConfigContextType>({
  config: EMPTY_CONFIG,
  isLoading: true,
  isVisible: () => false,
  getGroup: () => ({}),
  hasAny: () => false,
  hasAll: () => false,
  refresh: async () => {},
});

/**
 * Loads the backend-evaluated UI permission map from GET /api/config once auth state settles.
 */
export function UIConfigProvider({ children }: { children: ReactNode }) {
  const { user, isLoading: isAuthLoading } = useAuth();

  const {
    data: config = EMPTY_CONFIG,
    isLoading: isConfigLoading,
    refetch,
  } = useQuery({
    queryKey: ["ui-config", user?.id ?? null, user?.role ?? null],
    queryFn: ({ signal }) => fetchUIConfig(signal),
    enabled: !isAuthLoading,
  });

  const isLoading = isAuthLoading || isConfigLoading;

  const refresh = useCallback(async () => {
    await refetch();
  }, [refetch]);

  const isVisible = useCallback(
    (componentKey: UIConfigKey) => {
      if (!componentKey) return false;
      if (typeof config[componentKey] === "boolean") {
        return config[componentKey];
      }
      const camel = componentKey.replace(/_([a-z0-9])/g, (_, char: string) =>
        char.toUpperCase(),
      );
      if (typeof config[camel] === "boolean") {
        return config[camel];
      }
      const snake = componentKey.replace(
        /[A-Z]/g,
        (letter) => `_${letter.toLowerCase()}`,
      );
      if (typeof config[snake] === "boolean") {
        return config[snake];
      }
      return false;
    },
    [config],
  );

  const getGroup = useCallback(
    (groupName: string) => {
      const prefix = `${groupName}_`;
      const result: Record<string, boolean> = {};
      for (const [k, v] of Object.entries(config)) {
        if (k.startsWith(prefix)) {
          result[k.slice(prefix.length)] = v;
        }
      }
      return result;
    },
    [config],
  );

  const hasAny = useCallback(
    (...keys: UIConfigKey[]) => keys.some((k) => isVisible(k)),
    [isVisible],
  );

  const hasAll = useCallback(
    (...keys: UIConfigKey[]) => keys.every((k) => isVisible(k)),
    [isVisible],
  );

  const contextValue = useMemo(
    () => ({
      config,
      isLoading,
      isVisible,
      getGroup,
      hasAny,
      hasAll,
      refresh,
    }),
    [config, isLoading, isVisible, getGroup, hasAny, hasAll, refresh],
  );

  return (
    <UIConfigContext.Provider value={contextValue}>
      {children}
    </UIConfigContext.Provider>
  );
}

/**
 * Access backend-driven UI permission flags.
 */
export function useUIConfig(componentKey?: UIConfigKey) {
  const context = useContext(UIConfigContext);
  return {
    ...context,
    isAllowed: componentKey ? context.isVisible(componentKey) : false,
  };
}
