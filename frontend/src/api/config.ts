import { apiGet } from "@/api/fetch";
import { snakeToCamel, camelToSnake } from "@/lib/transformers";
import { API_CONFIG_ROUTE } from "@/routes";
import type { UIConfigMap } from "@/types";

/**
 * Fetches the centralized dynamic UI permission map from GET /api/config.
 * Preserves exact snake_case keys (e.g. "sidebar_nav_users") alongside camelCase aliases,
 * and fails closed to {} on network or server errors.
 */
export async function fetchUIConfig(signal?: AbortSignal): Promise<UIConfigMap> {
  try {
    const rawData = await apiGet<Record<string, boolean>>(API_CONFIG_ROUTE, {}, {}, { signal });
    if (!rawData || typeof rawData !== "object") {
      return {};
    }

    const normalized: UIConfigMap = {};
    for (const [key, val] of Object.entries(rawData)) {
      const boolVal = Boolean(val);
      normalized[key] = boolVal;
      normalized[snakeToCamel(key)] = boolVal;
      normalized[camelToSnake(key)] = boolVal;
    }

    return normalized;
  } catch {
    return {};
  }
}
