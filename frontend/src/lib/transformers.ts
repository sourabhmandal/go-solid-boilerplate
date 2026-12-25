/**
 * Convert a snake_case string to camelCase.
 */
export function snakeToCamel(str: string): string {
  return str.replace(/_([a-z0-9])/g, (_, char: string) => char.toUpperCase());
}

/**
 * Convert a camelCase string to snake_case.
 */
export function camelToSnake(str: string): string {
  return str.replace(/[A-Z]/g, (letter) => `_${letter.toLowerCase()}`);
}

/**
 * Recursively transform object and array keys from snake_case to camelCase.
 */
export function snakeToCamelKeys<T = unknown>(obj: unknown): T {
  if (Array.isArray(obj)) {
    return obj.map((item) => snakeToCamelKeys(item)) as unknown as T;
  }

  if (
    obj !== null &&
    typeof obj === "object" &&
    !(obj instanceof Date) &&
    !(obj instanceof RegExp) &&
    !(typeof Blob !== "undefined" && obj instanceof Blob)
  ) {
    const result: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(obj as Record<string, unknown>)) {
      result[snakeToCamel(key)] = snakeToCamelKeys(value);
    }
    return result as T;
  }

  return obj as T;
}
