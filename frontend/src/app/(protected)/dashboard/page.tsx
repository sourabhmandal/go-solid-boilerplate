"use client";

import { useState } from "react";
import Link from "next/link";
import { LogOut, RefreshCw, Shield, SlidersHorizontal } from "lucide-react";
import { authAPI } from "@/api/auth";
import { AccountSettingsDialog } from "@/components/account-settings-dialog";
import { ConfigGuard } from "@/components/config-guard";
import { useAuth } from "@/hooks/auth";
import { useUIConfig } from "@/hooks/use-ui-config";
import { USERS_PAGE_ROUTE } from "@/routes";

export default function DashboardPage() {
  const { user, isLoading: isAuthLoading } = useAuth();
  const { config, isLoading: isConfigLoading, refresh } = useUIConfig();
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [isLoggingOut, setIsLoggingOut] = useState(false);

  const handleSignOut = async () => {
    if (isLoggingOut) return;
    setIsLoggingOut(true);
    const result = await authAPI.logout();
    if (!result.success) {
      setIsLoggingOut(false);
    }
  };

  // Deduplicate snake_case keys from the normalized map (which also contains camelCase aliases).
  const permissionEntries = Object.entries(config)
    .filter(([key]) => key.includes("_") || !/[A-Z]/.test(key))
    .sort(([a], [b]) => a.localeCompare(b));

  const handleRefreshConfig = async () => {
    setIsRefreshing(true);
    try {
      await refresh();
    } finally {
      setIsRefreshing(false);
    }
  };

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-border pb-4">
        <div>
          <p className="text-xs font-medium uppercase tracking-wider text-muted-foreground">
            Protected Workspace
          </p>
          <h1 className="text-2xl font-semibold tracking-tight">AuthN / AuthZ Overview</h1>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setSettingsOpen(true)}
            className="inline-flex min-h-9 items-center gap-1.5 rounded-md border border-border px-3 py-1.5 text-xs font-medium hover:bg-accent"
          >
            <SlidersHorizontal className="size-3.5" aria-hidden="true" />
            <span>Account settings</span>
          </button>
          <button
            type="button"
            disabled={isLoggingOut}
            onClick={handleSignOut}
            className="inline-flex min-h-9 items-center gap-1.5 rounded-md border border-border px-3 py-1.5 text-xs font-medium text-destructive hover:bg-destructive/10 disabled:opacity-50"
          >
            <LogOut className="size-3.5" aria-hidden="true" />
            <span>{isLoggingOut ? "Signing out..." : "Sign out"}</span>
          </button>
        </div>
      </header>

      {/* Authenticated Principal Card */}
      <section className="rounded-lg border border-border bg-card p-5 space-y-3">
        <div className="flex items-center gap-2">
          <Shield className="size-4 text-primary" aria-hidden="true" />
          <h2 className="text-sm font-semibold">Authenticated Session (GET /api/auth/me)</h2>
        </div>

        {isAuthLoading ? (
          <div className="h-16 animate-pulse rounded-md bg-muted" aria-busy="true" />
        ) : user ? (
          <dl className="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
            <div>
              <dt className="text-xs text-muted-foreground">Name</dt>
              <dd className="font-medium">{user.name}</dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">Email</dt>
              <dd className="font-medium">{user.email}</dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">Role</dt>
              <dd className="font-mono text-xs">{user.role}</dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">Status / Verification</dt>
              <dd className="font-mono text-xs">
                {user.status} &bull; {user.emailVerified ? "verified" : "unverified"}
              </dd>
            </div>
          </dl>
        ) : (
          <p className="text-sm text-muted-foreground">No active session loaded.</p>
        )}
      </section>

      {/* Backend UI Config Permissions Card */}
      <section className="rounded-lg border border-border bg-card p-5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold">
            Evaluated UI Permissions (GET /api/config)
          </h2>
          <button
            type="button"
            onClick={handleRefreshConfig}
            disabled={isRefreshing || isConfigLoading}
            className="inline-flex min-h-8 items-center gap-1.5 rounded-md border border-border px-2.5 py-1 text-xs font-medium hover:bg-accent disabled:opacity-50"
          >
            <RefreshCw
              className={`size-3.5 ${isRefreshing ? "animate-spin" : ""}`}
              aria-hidden="true"
            />
            <span>Refresh</span>
          </button>
        </div>

        {isConfigLoading ? (
          <div className="h-20 animate-pulse rounded-md bg-muted" aria-busy="true" />
        ) : permissionEntries.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            No UI permission flags returned (failing closed).
          </p>
        ) : (
          <ul className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {permissionEntries.map(([key, allowed]) => (
              <li
                key={key}
                className="flex items-center justify-between rounded-md border border-border px-3 py-2 text-xs"
              >
                <code className="font-mono">{key}</code>
                <span
                  className={
                    allowed
                      ? "rounded bg-emerald-500/15 px-2 py-0.5 font-medium text-emerald-700 dark:text-emerald-300"
                      : "rounded bg-muted px-2 py-0.5 font-medium text-muted-foreground"
                  }
                >
                  {allowed ? "allowed" : "denied"}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>

      {/* Shell Extension Slot & ConfigGuard Example */}
      <section className="rounded-lg border border-dashed border-border bg-card/60 p-5 space-y-3">
        <h2 className="text-sm font-semibold">Starter Shell Extension Point</h2>
        <p className="text-xs text-muted-foreground leading-relaxed">
          Build your application pages under{" "}
          <code className="font-mono">frontend/src/app/(protected)/</code>, wrap gated UI in{" "}
          <code className="font-mono">&lt;ConfigGuard&gt;</code>, and register new API hooks with{" "}
          <code className="font-mono">frontend/src/api/hoc.ts</code>. See{" "}
          <code className="font-mono">frontend/AGENTS.md</code> for the full extension guide.
        </p>

        <ConfigGuard
          componentKey="sidebar_nav_users"
          fallback={
            <p className="rounded-md bg-muted px-3 py-2 text-xs text-muted-foreground">
              <code className="font-mono">sidebar_nav_users</code> is denied for your current
              session — admin user management is hidden via{" "}
              <code className="font-mono">&lt;ConfigGuard&gt;</code>.
            </p>
          }
        >
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-primary/30 bg-primary/5 px-3 py-2.5 text-xs">
            <span>
              <code className="font-mono">sidebar_nav_users</code> is granted — Keycloak UMA user
              management is enabled.
            </span>
            <Link
              href={USERS_PAGE_ROUTE}
              className="font-medium text-primary underline-offset-4 hover:underline"
            >
              Open Users &rarr;
            </Link>
          </div>
        </ConfigGuard>
      </section>

      <AccountSettingsDialog open={settingsOpen} onOpenChange={setSettingsOpen} />
    </div>
  );
}
