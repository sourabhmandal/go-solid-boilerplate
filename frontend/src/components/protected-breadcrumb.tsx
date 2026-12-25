"use client";

import { usePathname } from "next/navigation";
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbList,
  BreadcrumbPage,
} from "@/components/ui/breadcrumb";
import { HOME_PAGE_ROUTE, USERS_PAGE_ROUTE } from "@/routes";

const ROUTE_LABELS: Record<string, string> = {
  [HOME_PAGE_ROUTE]: "Home",
  [USERS_PAGE_ROUTE]: "Users",
};

function getPageLabel(pathname: string): string {
  if (ROUTE_LABELS[pathname]) {
    return ROUTE_LABELS[pathname];
  }
  const lastSegment = pathname.split("/").filter(Boolean).pop() ?? "Home";
  return lastSegment
    .replace(/[-_]+/g, " ")
    .replace(/\b\w/g, (ch) => ch.toUpperCase());
}

export function ProtectedBreadcrumb() {
  const pathname = usePathname();
  const pageLabel = getPageLabel(pathname);

  return (
    <Breadcrumb>
      <BreadcrumbList>
        <BreadcrumbItem>
          <BreadcrumbPage className="line-clamp-1">{pageLabel}</BreadcrumbPage>
        </BreadcrumbItem>
      </BreadcrumbList>
    </Breadcrumb>
  );
}
