"use client";

import * as React from "react";
import {
  LogOutIcon,
  MoreHorizontalIcon,
  RefreshCwIcon,
  Settings2Icon,
} from "lucide-react";
import { authAPI } from "@/api/auth";
import { AccountSettingsDialog } from "@/components/account-settings-dialog";
import { Button } from "@/components/ui/button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  Sidebar,
  SidebarContent,
  SidebarGroup,
  SidebarGroupContent,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar";
import { useAuth } from "@/hooks/auth";
import { useUIConfig } from "@/hooks/use-ui-config";

export function NavActions() {
  const { user } = useAuth();
  const { refresh } = useUIConfig();
  const [isOpen, setIsOpen] = React.useState(false);
  const [settingsOpen, setSettingsOpen] = React.useState(false);
  const [isRefreshing, setIsRefreshing] = React.useState(false);
  const [isLoggingOut, setIsLoggingOut] = React.useState(false);

  const handleRefresh = async () => {
    setIsRefreshing(true);
    try {
      await refresh();
    } finally {
      setIsRefreshing(false);
      setIsOpen(false);
    }
  };

  const handleLogout = async () => {
    if (isLoggingOut) return;
    setIsLoggingOut(true);
    const result = await authAPI.logout();
    if (!result.success) {
      setIsLoggingOut(false);
    }
  };

  return (
    <>
      <div className="flex items-center gap-2 text-sm">
        {user?.role ? (
          <span className="hidden rounded bg-secondary px-2 py-0.5 font-mono text-xs text-muted-foreground md:inline-block">
            {user.role}
          </span>
        ) : null}
        <Popover open={isOpen} onOpenChange={setIsOpen}>
          <PopoverTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              aria-label="Workspace actions"
              className="h-7 w-7 data-[state=open]:bg-accent"
            >
              <MoreHorizontalIcon />
            </Button>
          </PopoverTrigger>
          <PopoverContent
            className="w-56 overflow-hidden rounded-lg p-0"
            align="end"
          >
            <Sidebar collapsible="none" className="bg-transparent">
              <SidebarContent>
                <SidebarGroup className="border-b last:border-none">
                  <SidebarGroupContent className="gap-0">
                    <SidebarMenu>
                      <SidebarMenuItem>
                        <SidebarMenuButton
                          onClick={() => {
                            setIsOpen(false);
                            setSettingsOpen(true);
                          }}
                        >
                          <Settings2Icon />
                          <span>Account settings</span>
                        </SidebarMenuButton>
                      </SidebarMenuItem>
                      <SidebarMenuItem>
                        <SidebarMenuButton
                          disabled={isRefreshing}
                          onClick={handleRefresh}
                        >
                          <RefreshCwIcon
                            className={isRefreshing ? "animate-spin" : undefined}
                          />
                          <span>Refresh permissions</span>
                        </SidebarMenuButton>
                      </SidebarMenuItem>
                    </SidebarMenu>
                  </SidebarGroupContent>
                </SidebarGroup>
                <SidebarGroup className="border-b last:border-none">
                  <SidebarGroupContent className="gap-0">
                    <SidebarMenu>
                      <SidebarMenuItem>
                        <SidebarMenuButton
                          disabled={isLoggingOut}
                          onClick={handleLogout}
                          className="text-destructive hover:text-destructive"
                        >
                          <LogOutIcon />
                          <span>{isLoggingOut ? "Signing out..." : "Sign out"}</span>
                        </SidebarMenuButton>
                      </SidebarMenuItem>
                    </SidebarMenu>
                  </SidebarGroupContent>
                </SidebarGroup>
              </SidebarContent>
            </Sidebar>
          </PopoverContent>
        </Popover>
      </div>

      <AccountSettingsDialog open={settingsOpen} onOpenChange={setSettingsOpen} />
    </>
  );
}
