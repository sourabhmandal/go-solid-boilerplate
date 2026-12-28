"use client";

import type { PermissionResult } from "@/types";
import { fixHint } from "@/lib/aws-accounts";
import { Badge } from "@/components/ui/badge";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";

interface CostServicesStripProps {
  services: PermissionResult[];
}

function serviceBadgeClass(status: string): string {
  if (status === "ok") {
    return "border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950 dark:text-emerald-300";
  }
  if (status === "not_enrolled" || status === "missing" || status === "error") {
    return "border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-800 dark:bg-amber-950 dark:text-amber-300";
  }
  return "border-muted bg-muted text-muted-foreground";
}

export function CostServicesStrip({ services }: CostServicesStripProps) {
  if (services.length === 0) {
    return null;
  }

  return (
    <TooltipProvider>
      <div className="flex flex-wrap items-center gap-1.5">
        {services.map((service) => {
          const hint = fixHint(service.status) ?? service.message;
          const badge = (
            <Badge
              variant="outline"
              className={`text-xs font-normal ${serviceBadgeClass(service.status)}`}
            >
              {service.key}: {service.status}
            </Badge>
          );

          if (!hint) {
            return <span key={service.key}>{badge}</span>;
          }

          return (
            <Tooltip key={service.key}>
              <TooltipTrigger asChild>
                <span className="cursor-help">{badge}</span>
              </TooltipTrigger>
              <TooltipContent className="max-w-xs">{hint}</TooltipContent>
            </Tooltip>
          );
        })}
      </div>
    </TooltipProvider>
  );
}
