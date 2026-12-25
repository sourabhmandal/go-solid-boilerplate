import type { ReactNode } from "react";
import { SidebarNav } from "@/components/sidebar-nav";

export default function ProtectedLayout({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-h-screen flex-col bg-background text-foreground md:flex-row">
      <a
        href="#main-content"
        className="visually-hidden fixed left-3 top-3 z-50 rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground"
      >
        Skip to main content
      </a>
      <SidebarNav />
      <main id="main-content" tabIndex={-1} className="flex-1 p-5 sm:p-8">
        <div className="mx-auto max-w-4xl">{children}</div>
      </main>
    </div>
  );
}
