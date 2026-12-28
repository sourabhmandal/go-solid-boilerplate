"use client";

import { useState } from "react";
import Link from "next/link";
import { Plus, RefreshCw, Trash2 } from "lucide-react";
import { AWS_CONNECT_PAGE_ROUTE } from "@/routes";
import {
  useDeleteAwsConnection,
  useGetAwsAccounts,
  useRecheckAws,
} from "@/api/aws";
import { isAnyChecking } from "@/lib/aws-accounts";
import { useUIConfig } from "@/hooks/use-ui-config";
import { ConfigGuard } from "@/components/config-guard";
import { CostServicesStrip } from "@/components/aws/cost-services-strip";
import { fixHint } from "@/lib/aws-accounts";
import { CoverageTable } from "@/components/aws/coverage-table";
import { Button } from "@/components/ui/button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";

function AwsAccountsContent() {
  const { isAllowed: canManage } = useUIConfig("aws_manage_accounts");
  const { data, isLoading, error } = useGetAwsAccounts(undefined, {
    refetchInterval: (q) =>
      isAnyChecking(q.state.data?.accounts ?? []) ||
      (q.state.data?.connections ?? []).some((c) => c.checking)
        ? 3000
        : false,
  });
  const recheckMutation = useRecheckAws();
  const deleteMutation = useDeleteAwsConnection();
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);

  const connections = data?.connections ?? [];
  const accounts = data?.accounts ?? [];

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">
            AWS Accounts
          </h1>
          <p className="text-sm text-muted-foreground">
            Verified read-only coverage across connected AWS accounts.
          </p>
        </div>

        <div className="flex items-center gap-2">
          {canManage && connections.length > 0 && (
            <Button
              variant="outline"
              disabled={recheckMutation.isPending}
              onClick={() => recheckMutation.mutate(undefined)}
            >
              <RefreshCw className="mr-2 size-4" />
              Recheck all
            </Button>
          )}
          {canManage && (
            <Button asChild>
              <Link href={AWS_CONNECT_PAGE_ROUTE}>
                <Plus className="mr-2 size-4" />
                Connect AWS
              </Link>
            </Button>
          )}
        </div>
      </div>

      {isLoading ? (
        <div className="space-y-4">
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-48 w-full" />
        </div>
      ) : error ? (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 p-4 text-sm text-destructive">
          Failed to load AWS accounts: {error.message}
        </div>
      ) : connections.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-lg border border-dashed p-10 text-center">
          <p className="text-sm text-muted-foreground">
            No AWS accounts connected yet.
          </p>
          {canManage && (
            <Button asChild className="mt-4">
              <Link href={AWS_CONNECT_PAGE_ROUTE}>Connect AWS</Link>
            </Button>
          )}
        </div>
      ) : (
        <div className="space-y-8">
          {connections.map((conn) => {
            const connAccounts = accounts.filter(
              (acc) => acc.connectionId === conn.id,
            );
            return (
              <section key={conn.id} className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex flex-wrap items-center gap-3">
                    <h2 className="text-base font-semibold capitalize">
                      {conn.kind} —{" "}
                      <span className="font-mono">{conn.rootAccountId}</span>
                    </h2>
                    <CostServicesStrip services={conn.costServices} />
                  </div>

                  {canManage && (
                    <Popover
                      open={confirmDeleteId === conn.id}
                      onOpenChange={(open) =>
                        setConfirmDeleteId(open ? conn.id : null)
                      }
                    >
                      <PopoverTrigger asChild>
                        <Button variant="ghost" size="sm">
                          <Trash2 className="mr-1.5 size-4" />
                          Remove connection
                        </Button>
                      </PopoverTrigger>
                      <PopoverContent align="end" className="w-64 space-y-3">
                        <p className="text-sm">
                          Remove this AWS connection and its coverage history?
                        </p>
                        <div className="flex justify-end gap-2">
                          <Button
                            variant="outline"
                            size="sm"
                            onClick={() => setConfirmDeleteId(null)}
                          >
                            Cancel
                          </Button>
                          <Button
                            variant="destructive"
                            size="sm"
                            disabled={deleteMutation.isPending}
                            onClick={() => {
                              deleteMutation.mutate(conn.id, {
                                onSuccess: () => setConfirmDeleteId(null),
                              });
                            }}
                          >
                            Confirm
                          </Button>
                        </div>
                      </PopoverContent>
                    </Popover>
                  )}
                </div>

                {conn.role && conn.role.status !== "ok" && (
                  <div
                    role="alert"
                    className="rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-900 dark:border-red-900/50 dark:bg-red-950/40 dark:text-red-200"
                  >
                    {conn.role.message && (
                      <p className="font-medium">{conn.role.message}</p>
                    )}
                    {fixHint(conn.role.status) && (
                      <p className="mt-1 text-xs opacity-90">
                        {fixHint(conn.role.status)}
                      </p>
                    )}
                  </div>
                )}

                <CoverageTable
                  accounts={connAccounts}
                  canManage={canManage}
                  isRechecking={recheckMutation.isPending}
                  onRecheckAccount={(accountId) =>
                    recheckMutation.mutate({ accountId })
                  }
                />
              </section>
            );
          })}
        </div>
      )}
    </div>
  );
}

export default function AwsAccountsPage() {
  return (
    <ConfigGuard componentKey="aws_view_accounts">
      <AwsAccountsContent />
    </ConfigGuard>
  );
}
