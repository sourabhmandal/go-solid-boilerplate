"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSkeleton,
} from "@/components/ui/sidebar";
import { useUIConfig } from "@/hooks/use-ui-config";
import type { UIConfigKey } from "@/types";

export interface NavMainItem {
  title: string;
  url: string;
  icon: React.ReactNode;
  configKey: UIConfigKey;
}

export function NavMain({ items }: { items: NavMainItem[] }) {
  const pathname = usePathname();
  const { isVisible, isLoading } = useUIConfig();

  if (isLoading) {
    return (
      <SidebarMenu aria-busy="true" aria-label="Loading navigation">
        {items.map((item) => (
          <SidebarMenuItem key={item.title}>
            <SidebarMenuSkeleton showIcon />
          </SidebarMenuItem>
        ))}
      </SidebarMenu>
    );
  }

  const visibleItems = items.filter((item) => isVisible(item.configKey));

  return (
    <SidebarMenu>
      {visibleItems.map((item) => (
        <SidebarMenuItem key={item.title}>
          <SidebarMenuButton asChild isActive={pathname === item.url}>
            <Link href={item.url}>
              {item.icon}
              <span>{item.title}</span>
            </Link>
          </SidebarMenuButton>
        </SidebarMenuItem>
      ))}
    </SidebarMenu>
  );
}
