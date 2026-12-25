"use client";

import { useEffect, useId, useRef, useState } from "react";
import { useTheme } from "next-themes";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  AlertCircle,
  Check,
  Laptop,
  LogOut,
  Moon,
  Save,
  Sun,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { authAPI, useGetMe, useUpdateMe } from "@/api/auth";
import { cn, getInitials } from "@/lib/utils";

const profileFormSchema = z.object({
  name: z.string().trim().min(1, "Display name is required"),
  phone: z
    .string()
    .trim()
    .refine(
      (val) => val === "" || /^[+\d][\d\s()-]{6,19}$/.test(val),
      "Enter a valid phone number or leave blank",
    ),
});

type ProfileFormValues = z.infer<typeof profileFormSchema>;

const THEME_OPTIONS = [
  { key: "light", label: "Light", icon: Sun },
  { key: "dark", label: "Dark", icon: Moon },
  { key: "system", label: "System", icon: Laptop },
] as const;

export interface AccountSettingsDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/**
 * Native <dialog> modal for viewing/editing the authenticated user's profile
 * (GET/PUT /api/auth/me), selecting color theme, and signing out (POST /api/auth/logout).
 */
export function AccountSettingsDialog({ open, onOpenChange }: AccountSettingsDialogProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const wasOpenRef = useRef(false);
  const titleId = useId();
  const nameInputId = useId();
  const phoneInputId = useId();
  const nameErrorId = useId();
  const phoneErrorId = useId();

  const { data: user, isLoading: isFetchingUser } = useGetMe({ enabled: open });
  const updateMe = useUpdateMe();
  const { theme, resolvedTheme, setTheme } = useTheme();
  const [isLoggingOut, setIsLoggingOut] = useState(false);

  const {
    register,
    handleSubmit,
    reset,
    formState: { errors, isDirty, dirtyFields },
  } = useForm<ProfileFormValues>({
    resolver: zodResolver(profileFormSchema),
    mode: "onBlur",
    reValidateMode: "onChange",
    defaultValues: {
      name: user?.name ?? "",
      phone: user?.phone ?? "",
    },
  });

  useEffect(() => {
    const justOpened = open && !wasOpenRef.current;
    wasOpenRef.current = open;

    if (justOpened || (open && user && !isDirty)) {
      reset({
        name: user?.name ?? "",
        phone: user?.phone ?? "",
      });
    }
  }, [open, user, isDirty, reset]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;

    if (open && !dialog.open) {
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  // Fallback light-dismiss for browsers without native <dialog closedby="any">
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog || typeof HTMLDialogElement === "undefined") return;
    if ("closedBy" in HTMLDialogElement.prototype) return;

    const isOutside = (e: PointerEvent) => {
      const rect = dialog.getBoundingClientRect();
      return (
        e.clientX < rect.left ||
        e.clientX > rect.right ||
        e.clientY < rect.top ||
        e.clientY > rect.bottom
      );
    };

    let pressedOutside = false;
    const onPointerDown = (e: PointerEvent) => {
      pressedOutside = isOutside(e);
    };
    const onPointerUp = (e: PointerEvent) => {
      if (pressedOutside && isOutside(e)) {
        dialog.close();
      }
      pressedOutside = false;
    };

    dialog.addEventListener("pointerdown", onPointerDown);
    dialog.addEventListener("pointerup", onPointerUp);
    return () => {
      dialog.removeEventListener("pointerdown", onPointerDown);
      dialog.removeEventListener("pointerup", onPointerUp);
    };
  }, []);

  const handleClose = () => {
    const dialog = dialogRef.current;
    if (dialog) {
      dialog.returnValue = "";
    }
    onOpenChange(false);
  };

  const handleSignOut = async () => {
    if (isLoggingOut) return;
    setIsLoggingOut(true);
    const result = await authAPI.logout();
    if (!result.success) {
      setIsLoggingOut(false);
    }
  };

  const onSubmit = (data: ProfileFormValues) => {
    if (!isDirty) {
      toast.info("No profile changes to save.", { position: "top-center", closeButton: true });
      return;
    }

    const payload: { name?: string; phone?: string } = {};
    if (dirtyFields.name) payload.name = data.name.trim();
    if (dirtyFields.phone) payload.phone = data.phone.trim();

    updateMe.mutate(payload, {
      onSuccess: (updatedUser) => {
        reset({
          name: updatedUser?.name ?? data.name.trim(),
          phone: updatedUser?.phone ?? data.phone.trim(),
        });
      },
    });
  };

  const initials = getInitials(user?.name);
  const dialogExtraProps = { closedby: "any" } as Record<string, string>;

  return (
    <dialog
      ref={dialogRef}
      aria-labelledby={titleId}
      onClose={handleClose}
      {...dialogExtraProps}
      className="m-auto w-[min(94vw,36rem)] max-h-[88vh] rounded-lg border border-border bg-card p-0 text-card-foreground shadow-xl backdrop:bg-black/50 open:flex open:flex-col"
    >
      <div className="flex items-center justify-between border-b border-border px-5 py-3.5">
        <div className="min-w-0">
          <h1 id={titleId} className="text-base font-semibold tracking-tight">
            Account Settings
          </h1>
          <p className="truncate text-xs text-muted-foreground">
            {user?.email || "Manage your profile and appearance"}
          </p>
        </div>
        <button
          type="button"
          onClick={() => dialogRef.current?.close()}
          disabled={isLoggingOut}
          aria-label="Close account settings"
          className="inline-flex size-8 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
        >
          <X className="size-4" aria-hidden="true" />
        </button>
      </div>

      {isFetchingUser && !user ? (
        <div className="space-y-4 p-5" aria-busy="true">
          <div className="h-10 animate-pulse rounded-md bg-muted" />
          <div className="h-10 animate-pulse rounded-md bg-muted" />
          <div className="h-10 animate-pulse rounded-md bg-muted" />
        </div>
      ) : (
        <form
          onSubmit={handleSubmit(onSubmit)}
          noValidate
          className="flex min-h-0 flex-1 flex-col"
        >
          <div className="flex-1 space-y-5 overflow-y-auto p-5">
            {/* Appearance / Color Scheme */}
            <fieldset className="space-y-2">
              <legend className="text-xs font-medium text-muted-foreground">
                Appearance
              </legend>
              <div className="grid grid-cols-3 gap-2">
                {THEME_OPTIONS.map(({ key, label, icon: Icon }) => {
                  const isSelected = (theme ?? "system") === key;
                  const systemHint =
                    key === "system" && resolvedTheme ? ` (${resolvedTheme})` : "";
                  return (
                    <button
                      key={key}
                      type="button"
                      aria-pressed={isSelected}
                      onClick={() => setTheme(key)}
                      className={cn(
                        "inline-flex min-h-10 items-center justify-center gap-1.5 rounded-md border px-2.5 py-1.5 text-xs font-medium transition-colors",
                        isSelected
                          ? "border-primary bg-primary/10 text-primary"
                          : "border-border bg-background text-muted-foreground hover:bg-accent hover:text-foreground",
                      )}
                    >
                      <Icon className="size-3.5 shrink-0" aria-hidden="true" />
                      <span className="truncate">
                        {label}
                        {systemHint}
                      </span>
                    </button>
                  );
                })}
              </div>
            </fieldset>

            {/* Read-only Keycloak Identity Claims */}
            <div className="flex items-center gap-3.5 rounded-md border border-border bg-muted/40 p-3.5">
              <div className="relative flex size-11 shrink-0 items-center justify-center rounded-full bg-primary/15 text-sm font-semibold text-primary">
                <span>{initials}</span>
                <span
                  title={user?.emailVerified ? "Email verified" : "Email unverified"}
                  className={cn(
                    "absolute -bottom-0.5 -right-0.5 flex size-4 items-center justify-center rounded-full border-2 border-card text-white",
                    user?.emailVerified ? "bg-emerald-600" : "bg-amber-500",
                  )}
                >
                  {user?.emailVerified ? (
                    <Check className="size-2.5" aria-hidden="true" />
                  ) : (
                    <AlertCircle className="size-2.5" aria-hidden="true" />
                  )}
                </span>
              </div>
              <div className="min-w-0 flex-1 space-y-0.5 text-xs">
                <p className="truncate font-medium text-foreground">{user?.name}</p>
                <p className="truncate text-muted-foreground">{user?.email}</p>
                <div className="flex flex-wrap gap-1.5 pt-1">
                  <span className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[11px] font-medium text-secondary-foreground">
                    {user?.role ?? "GUEST"}
                  </span>
                  <span className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[11px] text-secondary-foreground">
                    {user?.status ?? "ACTIVE"}
                  </span>
                  {user?.realm ? (
                    <span className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[11px] text-secondary-foreground">
                      realm:{user.realm}
                    </span>
                  ) : null}
                </div>
              </div>
            </div>

            {/* Editable Self-Profile Fields (PUT /api/auth/me) */}
            <div className="space-y-4">
              <div className="space-y-1.5">
                <label htmlFor={nameInputId} className="block text-xs font-medium">
                  Full name <span aria-hidden="true">*</span>
                </label>
                <input
                  id={nameInputId}
                  type="text"
                  autoComplete="name"
                  required
                  aria-invalid={Boolean(errors.name)}
                  aria-describedby={errors.name ? nameErrorId : undefined}
                  {...register("name")}
                  className="min-h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
                />
                {errors.name ? (
                  <p id={nameErrorId} role="alert" className="text-xs text-destructive">
                    {errors.name.message}
                  </p>
                ) : null}
              </div>

              <div className="space-y-1.5">
                <label htmlFor={phoneInputId} className="block text-xs font-medium">
                  Phone number
                </label>
                <input
                  id={phoneInputId}
                  type="tel"
                  autoComplete="tel"
                  placeholder="+1 555 010 0199"
                  aria-invalid={Boolean(errors.phone)}
                  aria-describedby={errors.phone ? phoneErrorId : undefined}
                  {...register("phone")}
                  className="min-h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
                />
                {errors.phone ? (
                  <p id={phoneErrorId} role="alert" className="text-xs text-destructive">
                    {errors.phone.message}
                  </p>
                ) : null}
              </div>
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-muted/30 px-5 py-3">
            <button
              type="button"
              onClick={handleSignOut}
              disabled={isLoggingOut || updateMe.isPending}
              className="inline-flex min-h-9 items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium text-destructive hover:bg-destructive/10 disabled:opacity-50"
            >
              <LogOut className="size-3.5" aria-hidden="true" />
              <span>{isLoggingOut ? "Signing out..." : "Sign out"}</span>
            </button>

            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => dialogRef.current?.close()}
                disabled={isLoggingOut || updateMe.isPending}
                className="inline-flex min-h-9 items-center rounded-md border border-border px-3 py-1.5 text-xs font-medium hover:bg-accent"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={isLoggingOut || updateMe.isPending}
                className="inline-flex min-h-9 items-center gap-1.5 rounded-md bg-primary px-3.5 py-1.5 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50"
              >
                <Save className="size-3.5" aria-hidden="true" />
                <span>{updateMe.isPending ? "Saving..." : "Save changes"}</span>
              </button>
            </div>
          </div>
        </form>
      )}
    </dialog>
  );
}
