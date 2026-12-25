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
  return str
    .replace(/([a-z0-9])([A-Z])/g, "$1_$2")
    .replace(/([A-Z]+)([A-Z][a-z])/g, "$1_$2")
    .toLowerCase();
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return (
    value !== null &&
    typeof value === "object" &&
    !(value instanceof Date) &&
    !(value instanceof RegExp) &&
    !(typeof Blob !== "undefined" && value instanceof Blob) &&
    !(typeof FormData !== "undefined" && value instanceof FormData) &&
    !(typeof URLSearchParams !== "undefined" && value instanceof URLSearchParams)
  );
}

/**
 * Recursively transform object and array keys from snake_case to camelCase.
 */
export function snakeToCamelKeys<T = unknown>(obj: unknown): T {
  if (Array.isArray(obj)) {
    return obj.map((item) => snakeToCamelKeys(item)) as unknown as T;
  }

  if (isPlainObject(obj)) {
    const result: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(obj)) {
      result[snakeToCamel(key)] = snakeToCamelKeys(value);
    }
    return result as T;
  }

  return obj as T;
}

/**
 * Recursively transform object and array keys from camelCase to snake_case.
 */
export function camelToSnakeKeys<T = unknown>(obj: unknown): T {
  if (Array.isArray(obj)) {
    return obj.map((item) => camelToSnakeKeys(item)) as unknown as T;
  }

  if (isPlainObject(obj)) {
    const result: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(obj)) {
      result[camelToSnake(key)] = camelToSnakeKeys(value);
    }
    return result as T;
  }

  return obj as T;
}
