"use client";

import { Suspense, useEffect, useRef, type ReactNode } from "react";
import { usePathname, useSearchParams } from "next/navigation";
import { QueryClientProvider } from "@tanstack/react-query";
import { Toaster, toast } from "sonner";
import { queryClient } from "@/api/main";
import { ThemeProvider } from "@/components/theme-provider";
import { TooltipProvider } from "@/components/ui/tooltip";
import { AuthProvider } from "@/hooks/auth";
import { UIConfigProvider } from "@/hooks/use-ui-config";

function ErrorToastFromSearchParams() {
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const searchParamsString = searchParams.toString();
  const errorParam = searchParams.get("error");
  const lastShownKeyRef = useRef<string>("");

  useEffect(() => {
    if (!errorParam) {
      return;
    }

    const uniqueKey = `${pathname}?${searchParamsString}`;
    if (lastShownKeyRef.current === uniqueKey) {
      return;
    }

    lastShownKeyRef.current = uniqueKey;
    toast.error(errorParam, {
      position: "top-center",
      closeButton: true,
    });
  }, [errorParam, pathname, searchParamsString]);

  return null;
}

export function AppProviders({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={queryClient}>
      <AuthProvider>
        <UIConfigProvider>
          <ThemeProvider attribute="class" defaultTheme="system" enableSystem>
            <TooltipProvider>
              <Suspense fallback={null}>
                <ErrorToastFromSearchParams />
              </Suspense>
              {children}
              <Toaster />
            </TooltipProvider>
          </ThemeProvider>
        </UIConfigProvider>
      </AuthProvider>
    </QueryClientProvider>
  );
}
