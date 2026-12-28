/**
 * Strips whitespace and dashes from an AWS account ID and returns the 12-digit string,
 * or null if the input is not a valid 12-digit AWS account ID.
 */
export function normalizeAccountId(raw: string): string | null {
  const cleaned = raw.replace(/[\s-]+/g, "");
  return /^\d{12}$/.test(cleaned) ? cleaned : null;
}

/**
 * Returns true if any account in the list is currently in the "checking" verdict state.
 */
export function isAnyChecking(accounts: { verdict: string }[]): boolean {
  return accounts.some((account) => account.verdict === "checking");
}
