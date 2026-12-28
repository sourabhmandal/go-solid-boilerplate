"use client";

import { Fragment, useState } from "react";
import { ChevronDown, ChevronRight, Loader2, RefreshCw } from "lucide-react";
import type { AwsAccount, AwsVerdict } from "@/types";
import { summarizeRegions } from "@/lib/aws-accounts";
import { CoverageDetail } from "@/components/aws/coverage-detail";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";

interface CoverageTableProps {
  accounts: AwsAccount[];
  canManage: boolean;
  onRecheckAccount: (accountId: string) => void;
  isRechecking: boolean;
}

function formatRelativeTime(iso: string | null): string {
  if (!iso) return "Never";
  const diffMs = Date.now() - new Date(iso).getTime();
  if (Number.isNaN(diffMs) || diffMs < 0) return "Just now";
  const seconds = Math.floor(diffMs / 1000);
  if (seconds < 60) return `${seconds}s ago`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  return `${days}d ago`;
}

function verdictBadgeClass(verdict: AwsVerdict): string {
  switch (verdict) {
    case "ready":
      return "border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950 dark:text-emerald-300";
    case "partial":
      return "border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-800 dark:bg-amber-950 dark:text-amber-300";
    case "not_connected":
      return "border-red-200 bg-red-50 text-red-700 dark:border-red-800 dark:bg-red-950 dark:text-red-300";
    case "checking":
      return "border-blue-200 bg-blue-50 text-blue-700 dark:border-blue-800 dark:bg-blue-950 dark:text-blue-300";
    case "suspended":
    case "unknown":
    default:
      return "border-muted bg-muted text-muted-foreground";
  }
}

export function CoverageTable({
  accounts,
  canManage,
  onRecheckAccount,
  isRechecking,
}: CoverageTableProps) {
  const [expandedIds, setExpandedIds] = useState<Set<string>>(new Set());

  const toggleExpanded = (id: string) => {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  };

  return (
    <div className="rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-8" />
            <TableHead>Account</TableHead>
            <TableHead>Role</TableHead>
            <TableHead>Regions</TableHead>
            <TableHead>Permissions</TableHead>
            <TableHead>Status</TableHead>
            <TableHead>Last checked</TableHead>
            {canManage && <TableHead className="text-right">Actions</TableHead>}
          </TableRow>
        </TableHeader>
        <TableBody>
          {accounts.map((account) => {
            const isExpanded = expandedIds.has(account.id);
            const coverage = account.coverage;
            const regionSummary = coverage
              ? summarizeRegions(coverage.regions)
              : null;
            const missingPerms = coverage
              ? coverage.permissions.filter((p) => p.status !== "ok")
              : [];

            return (
              <Fragment key={account.id}>
                <TableRow
                  className="cursor-pointer"
                  onClick={() => toggleExpanded(account.id)}
                >
                  <TableCell>
                    {isExpanded ? (
                      <ChevronDown className="size-4 text-muted-foreground" />
                    ) : (
                      <ChevronRight className="size-4 text-muted-foreground" />
                    )}
                  </TableCell>
                  <TableCell>
                    <div className="font-medium">
                      {account.accountName || account.accountId}
                    </div>
                    <div className="font-mono text-xs text-muted-foreground">
                      {account.accountId}
                    </div>
                  </TableCell>
                  <TableCell className="text-sm">
                    {coverage ? coverage.role.status : "—"}
                  </TableCell>
                  <TableCell className="text-sm">
                    {regionSummary && regionSummary.enabled > 0 ? (
                      <div className="space-y-0.5">
                        <div>
                          {regionSummary.ok}/{regionSummary.enabled}
                        </div>
                        {regionSummary.scpBlocked > 0 && (
                          <div className="text-xs text-muted-foreground">
                            {regionSummary.scpBlocked} blocked by SCP
                          </div>
                        )}
                        {regionSummary.failing > 0 && (
                          <div className="text-xs text-amber-600 dark:text-amber-400">
                            {regionSummary.failing} failing
                          </div>
                        )}
                      </div>
                    ) : (
                      "—"
                    )}
                  </TableCell>
                  <TableCell className="text-sm">
                    {!coverage || coverage.permissions.length === 0 ? (
                      "—"
                    ) : missingPerms.length === 0 ? (
                      <span className="text-emerald-600 dark:text-emerald-400">
                        ✓
                      </span>
                    ) : (
                      <span className="text-amber-600 dark:text-amber-400">
                        ⚠ {missingPerms.length} missing:{" "}
                        <span className="font-mono text-xs">
                          {missingPerms[0].action}
                        </span>
                      </span>
                    )}
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-1.5">
                      <Badge
                        variant="outline"
                        className={verdictBadgeClass(account.verdict)}
                      >
                        {account.verdict === "checking" && (
                          <Loader2 className="mr-1 size-3 animate-spin" />
                        )}
                        {account.verdict}
                      </Badge>
                      {account.interrupted && (
                        <span className="text-xs text-muted-foreground">
                          interrupted
                        </span>
                      )}
                    </div>
                  </TableCell>
                  <TableCell className="text-sm text-muted-foreground">
                    {formatRelativeTime(account.lastCheckedAt)}
                  </TableCell>
                  {canManage && (
                    <TableCell
                      className="text-right"
                      onClick={(e) => e.stopPropagation()}
                    >
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={
                          isRechecking || account.verdict === "checking"
                        }
                        onClick={() => onRecheckAccount(account.accountId)}
                      >
                        <RefreshCw className="mr-1.5 size-3.5" />
                        Recheck
                      </Button>
                    </TableCell>
                  )}
                </TableRow>
                {isExpanded && (
                  <TableRow className="bg-muted/30 hover:bg-muted/30">
                    <TableCell colSpan={canManage ? 8 : 7} className="p-4">
                      <CoverageDetail coverage={coverage} />
                    </TableCell>
                  </TableRow>
                )}
              </Fragment>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}
