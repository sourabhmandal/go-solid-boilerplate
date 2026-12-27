"use client";

import { useEffect, type ComponentProps } from "react";
import { ThemeProvider as NextThemesProvider, useTheme } from "next-themes";

function ColorSchemeMetaSync() {
  const { theme } = useTheme();

  useEffect(() => {
    const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]');
    if (!meta) return;

    if (theme === "dark" || theme === "light") {
      meta.content = theme;
    } else {
      meta.content = "light dark";
    }
  }, [theme]);

  return null;
}

export function ThemeProvider({
  children,
  ...props
}: ComponentProps<typeof NextThemesProvider>) {
  return (
    <NextThemesProvider {...props}>
      <ColorSchemeMetaSync />
      {children}
    </NextThemesProvider>
  );
}
