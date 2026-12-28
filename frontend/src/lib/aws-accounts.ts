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

/**
 * Summarizes region probe statuses into ok, enabled, scpBlocked, and failing counts.
 */
export function summarizeRegions(regions: { status: string }[]): {
  ok: number;
  enabled: number;
  scpBlocked: number;
  failing: number;
} {
  let ok = 0;
  let scpBlocked = 0;
  let failing = 0;

  for (const region of regions) {
    if (region.status === "ok") {
      ok += 1;
    } else if (region.status === "denied_by_scp") {
      scpBlocked += 1;
    } else {
      failing += 1;
    }
  }

  return {
    ok,
    enabled: regions.length,
    scpBlocked,
    failing,
  };
}

const FIX_HINTS: Record<string, string> = {
  not_deployed_or_untrusted:
    "Deploy or redeploy the KumoLensReadOnly stack with this workspace's external ID.",
  denied_by_scp:
    "Blocked by a service control policy — expected if intentional.",
  denied: "The role cannot read this region. Redeploy the latest stack.",
  missing: "Redeploy the latest stack to add this permission.",
  not_enrolled: "Enable this service in the management account.",
  error: "Unexpected AWS error. Recheck; contact support if it persists.",
};

/**
 * Returns a human-readable fix hint for a non-ok probe status, or null.
 */
export function fixHint(status: string): string | null {
  return FIX_HINTS[status] ?? null;
}
