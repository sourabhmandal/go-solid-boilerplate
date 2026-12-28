"use client";

import * as React from "react";
import { CloudIcon, HomeIcon, UsersIcon } from "lucide-react";
import { NavMain, type NavMainItem } from "@/components/nav-main";
import { NavUser } from "@/components/nav-user";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarRail,
} from "@/components/ui/sidebar";
import {
  AWS_ACCOUNTS_PAGE_ROUTE,
  HOME_PAGE_ROUTE,
  USERS_PAGE_ROUTE,
} from "@/routes";

/**
 * Navigation items gated strictly by backend GET /api/config flags.
 * Add new application routes here with their matching backend UIConfig key.
 */
const NAV_MAIN_ITEMS: NavMainItem[] = [
  {
    title: "Home",
    url: HOME_PAGE_ROUTE,
    icon: <HomeIcon />,
    configKey: "sidebar_nav_home",
  },
  {
    title: "Users",
    url: USERS_PAGE_ROUTE,
    icon: <UsersIcon />,
    configKey: "sidebar_nav_users",
  },
  {
    title: "AWS Accounts",
    url: AWS_ACCOUNTS_PAGE_ROUTE,
    icon: <CloudIcon />,
    configKey: "sidebar_nav_aws_accounts",
  },
];

export function AppSidebar({ ...props }: React.ComponentProps<typeof Sidebar>) {
  return (
    <Sidebar className="border-r-0" {...props}>
      <SidebarHeader>
        <NavMain items={NAV_MAIN_ITEMS} />
      </SidebarHeader>
      <SidebarContent />
      <SidebarFooter>
        <NavUser />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  );
}
