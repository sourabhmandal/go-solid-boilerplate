"use client";

import { useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { Home, ShieldCheck, Users } from "lucide-react";
import { AccountSettingsDialog } from "@/components/account-settings-dialog";
import { useAuth } from "@/hooks/auth";
import { useUIConfig } from "@/hooks/use-ui-config";
import { cn, getInitials } from "@/lib/utils";
import { DASHBOARD_PAGE_ROUTE, USERS_PAGE_ROUTE } from "@/routes";
import type { UIConfigKey } from "@/types";

interface NavItem {
  title: string;
  href: string;
  icon: typeof Home;
  configKey: UIConfigKey;
}

/**
 * Navigation items are gated strictly by backend GET /api/config flags.
 * Add new application routes here with their matching backend UIConfig key.
 */
const NAV_ITEMS: NavItem[] = [
  {
    title: "Home",
    href: DASHBOARD_PAGE_ROUTE,
    icon: Home,
    configKey: "sidebar_nav_home",
  },
  {
    title: "Users",
    href: USERS_PAGE_ROUTE,
    icon: Users,
    configKey: "sidebar_nav_users",
  },
];

export function SidebarNav() {
  const pathname = usePathname();
  const { user, isLoading: isAuthLoading } = useAuth();
  const { isVisible, isLoading: isConfigLoading } = useUIConfig();
  const [settingsOpen, setSettingsOpen] = useState(false);

  return (
    <aside className="flex w-full shrink-0 flex-col border-b border-sidebar-border bg-sidebar text-sidebar-foreground md:w-60 md:border-b-0 md:border-r">
      <div className="flex items-center gap-2 border-b border-sidebar-border px-4 py-3.5">
        <ShieldCheck className="size-4 text-primary" aria-hidden="true" />
        <span className="text-sm font-semibold tracking-tight">Auth Shell</span>
      </div>

      <nav aria-label="Primary" className="flex-1 p-3">
        {isConfigLoading ? (
          <div className="space-y-2" aria-busy="true" aria-label="Loading navigation">
            <div className="h-9 animate-pulse rounded-md bg-sidebar-accent" />
            <div className="h-9 animate-pulse rounded-md bg-sidebar-accent" />
          </div>
        ) : (
          <ul className="space-y-1">
            {NAV_ITEMS.map((item) => {
              if (!isVisible(item.configKey)) {
                return null;
              }
              const isActive = pathname === item.href;
              const Icon = item.icon;
              return (
                <li key={item.href}>
                  <Link
                    href={item.href}
                    aria-current={isActive ? "page" : undefined}
                    className={cn(
                      "flex min-h-9 items-center gap-2.5 rounded-md px-3 py-2 text-sm transition-colors",
                      isActive
                        ? "bg-primary/15 font-medium text-primary"
                        : "text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground",
                    )}
                  >
                    <Icon className="size-4 shrink-0" aria-hidden="true" />
                    <span>{item.title}</span>
                  </Link>
                </li>
              );
            })}
          </ul>
        )}
      </nav>

      <div className="border-t border-sidebar-border p-3">
        {isAuthLoading ? (
          <div className="flex items-center gap-2.5 px-2 py-1.5" aria-busy="true">
            <div className="size-8 animate-pulse rounded-full bg-sidebar-accent" />
            <div className="flex-1 space-y-1.5">
              <div className="h-3 w-24 animate-pulse rounded bg-sidebar-accent" />
              <div className="h-2.5 w-32 animate-pulse rounded bg-sidebar-accent" />
            </div>
          </div>
        ) : (
          <button
            type="button"
            onClick={() => setSettingsOpen(true)}
            className="flex min-h-11 w-full items-center gap-2.5 rounded-md px-2.5 py-2 text-left transition-colors hover:bg-sidebar-accent"
          >
            <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-primary/15 text-xs font-semibold text-primary">
              {getInitials(user?.name)}
            </span>
            <span className="min-w-0 flex-1">
              <span className="block truncate text-xs font-medium">
                {user?.name || "Account"}
              </span>
              <span className="block truncate text-[11px] text-muted-foreground">
                {user?.email || "Settings & sign out"}
              </span>
            </span>
          </button>
        )}
      </div>

      <AccountSettingsDialog open={settingsOpen} onOpenChange={setSettingsOpen} />
    </aside>
  );
}
