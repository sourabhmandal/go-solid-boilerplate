import { apiGet } from "@/api/fetch";
import { snakeToCamel } from "@/lib/transformers";
import { API_CONFIG_ROUTE } from "@/routes";
import type { UIConfigMap } from "@/types";

/**
 * Fetches the centralized dynamic UI permission map from GET /api/config.
 * Preserves exact raw backend keys (including digits/acronyms) alongside camelCase aliases,
 * and fails closed to {} on network or server errors.
 */
export async function fetchUIConfig(signal?: AbortSignal): Promise<UIConfigMap> {
  try {
    const rawData = await apiGet<Record<string, boolean>>(
      API_CONFIG_ROUTE,
      {},
      {},
      { signal },
      { skipKeyTransform: true },
    );
    if (!rawData || typeof rawData !== "object") {
      return {};
    }

    const normalized: UIConfigMap = {};
    for (const [key, val] of Object.entries(rawData)) {
      const boolVal = Boolean(val);
      normalized[key] = boolVal;
      const camelKey = snakeToCamel(key);
      if (camelKey !== key && !(camelKey in rawData)) {
        normalized[camelKey] = boolVal;
      }
    }

    return normalized;
  } catch {
    return {};
  }
}
