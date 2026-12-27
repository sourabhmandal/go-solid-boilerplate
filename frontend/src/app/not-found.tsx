import Link from "next/link";
import { LANDING_PAGE_ROUTE } from "@/routes";

export default function NotFound() {
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-4 px-4 text-center">
      <p className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">404</p>
      <h1 className="text-2xl font-semibold tracking-tight">Page not found</h1>
      <p className="max-w-sm text-sm text-muted-foreground">
        The route you requested does not exist in this AuthN/AuthZ starter shell.
      </p>
      <Link
        href={LANDING_PAGE_ROUTE}
        className="inline-flex min-h-10 items-center rounded-md border border-border px-4 py-2 text-sm font-medium hover:bg-accent"
      >
        Back to home
      </Link>
    </main>
  );
}
