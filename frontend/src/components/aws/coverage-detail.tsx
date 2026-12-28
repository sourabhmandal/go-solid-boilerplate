"use client";

import type { AccountCoverage } from "@/types";
import { fixHint } from "@/lib/aws-accounts";
import { Badge } from "@/components/ui/badge";

interface CoverageDetailProps {
  coverage: AccountCoverage | null;
}

function statusBadgeVariant(
  status: string,
): "default" | "secondary" | "destructive" | "outline" {
  if (status === "ok") return "secondary";
  if (status === "denied_by_scp" || status === "unknown") return "outline";
  return "destructive";
}

export function CoverageDetail({ coverage }: CoverageDetailProps) {
  if (!coverage) {
    return (
      <p className="text-sm text-muted-foreground">
        No coverage details recorded yet.
      </p>
    );
  }

  const roleHint = fixHint(coverage.role.status);

  return (
    <div className="space-y-4">
      {coverage.role.status !== "ok" && (
        <div className="rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm">
          <div className="font-medium">Role: {coverage.role.status}</div>
          {coverage.role.message && (
            <div className="text-muted-foreground">{coverage.role.message}</div>
          )}
          {roleHint && <div className="mt-1 text-xs">{roleHint}</div>}
        </div>
      )}

      <div className="grid gap-4 md:grid-cols-2">
        <div className="space-y-2">
          <h4 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            Regions ({coverage.regions.length})
          </h4>
          {coverage.regions.length === 0 ? (
            <p className="text-sm text-muted-foreground">No regions probed.</p>
          ) : (
            <ul className="space-y-1.5">
              {coverage.regions.map((region) => {
                const hint = fixHint(region.status);
                return (
                  <li
                    key={region.region}
                    className="flex items-start justify-between gap-2 rounded border bg-background px-2.5 py-1.5 text-xs"
                  >
                    <div>
                      <div className="font-mono font-medium">
                        {region.region}
                      </div>
                      {hint && (
                        <div className="text-muted-foreground">{hint}</div>
                      )}
                    </div>
                    <Badge variant={statusBadgeVariant(region.status)}>
                      {region.status}
                    </Badge>
                  </li>
                );
              })}
            </ul>
          )}
        </div>

        <div className="space-y-2">
          <h4 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            Permissions ({coverage.permissions.length})
          </h4>
          {coverage.permissions.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              No permissions probed.
            </p>
          ) : (
            <ul className="space-y-1.5">
              {coverage.permissions.map((perm) => {
                const hint = fixHint(perm.status);
                return (
                  <li
                    key={perm.key}
                    className="flex items-start justify-between gap-2 rounded border bg-background px-2.5 py-1.5 text-xs"
                  >
                    <div>
                      <div className="font-mono font-medium">{perm.action}</div>
                      {hint && (
                        <div className="text-muted-foreground">{hint}</div>
                      )}
                    </div>
                    <Badge variant={statusBadgeVariant(perm.status)}>
                      {perm.status}
                    </Badge>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </div>
    </div>
  );
}
