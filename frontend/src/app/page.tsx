import { AlertCircle, LogIn, ShieldCheck } from "lucide-react";
import { DASHBOARD_PAGE_ROUTE, getKeycloakLoginUrl } from "@/routes";

type LandingPageProps = {
  searchParams: Promise<{ [key: string]: string | string[] | undefined }>;
};

export default async function LandingPage({ searchParams }: LandingPageProps) {
  const params = await searchParams;
  const rawError = params.error_description || params.error;
  const error = Array.isArray(rawError) ? rawError[0] : rawError;
  const loginUrl = getKeycloakLoginUrl(DASHBOARD_PAGE_ROUTE);

  return (
    <div className="min-h-screen flex flex-col bg-background text-foreground">
      <header className="border-b border-border">
        <div className="mx-auto flex h-14 max-w-4xl items-center justify-between px-4 sm:px-6">
          <div className="flex items-center gap-2 font-semibold text-sm">
            <ShieldCheck className="size-4 text-primary" aria-hidden="true" />
            <span>Auth Shell</span>
          </div>
          {loginUrl ? (
            <a
              href={loginUrl}
              className="inline-flex min-h-9 items-center gap-1.5 rounded-md bg-primary px-3.5 py-1.5 text-xs font-medium text-primary-foreground transition-opacity hover:opacity-90"
            >
              <LogIn className="size-3.5" aria-hidden="true" />
              <span>Sign in</span>
            </a>
          ) : null}
        </div>
      </header>

      <main className="flex flex-1 items-center justify-center px-4 py-12">
        <div className="w-full max-w-md space-y-6 rounded-lg border border-border bg-card p-6 shadow-xs">
          <div className="space-y-2">
            <p className="text-xs font-medium uppercase tracking-wider text-muted-foreground">
              Starter AuthN / AuthZ Shell
            </p>
            <h1 className="text-2xl font-semibold tracking-tight">Sign in to continue</h1>
            <p className="text-sm text-muted-foreground">
              Authenticates via Keycloak OAuth2 + PKCE using backend-managed HttpOnly cookies and
              dynamic <code className="font-mono text-xs">/api/config</code> UI permissions.
            </p>
          </div>

          {error ? (
            <div
              role="alert"
              className="flex items-start gap-2.5 rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive"
            >
              <AlertCircle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
              <div className="space-y-0.5">
                <p className="font-medium">Authentication error</p>
                <p className="text-xs opacity-90">{error}</p>
              </div>
            </div>
          ) : null}

          {!loginUrl ? (
            <div
              role="alert"
              className="flex items-start gap-2.5 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300"
            >
              <AlertCircle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
              <div className="space-y-1">
                <p className="font-medium">Keycloak realm not configured</p>
                <p>
                  Set <code className="font-mono">NEXT_PUBLIC_REALM_NAME</code> in{" "}
                  <code className="font-mono">frontend/.env.local</code> to enable sign-in.
                </p>
              </div>
            </div>
          ) : null}

          {loginUrl ? (
            <a
              href={loginUrl}
              className="inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-md bg-primary px-4 py-2.5 text-sm font-medium text-primary-foreground transition-opacity hover:opacity-90"
            >
              <LogIn className="size-4" aria-hidden="true" />
              <span>Sign in with Keycloak</span>
            </a>
          ) : (
            <button
              type="button"
              disabled
              className="inline-flex min-h-11 w-full cursor-not-allowed items-center justify-center gap-2 rounded-md bg-muted px-4 py-2.5 text-sm font-medium text-muted-foreground"
            >
              <LogIn className="size-4" aria-hidden="true" />
              <span>Sign in unavailable</span>
            </button>
          )}
        </div>
      </main>
    </div>
  );
}
