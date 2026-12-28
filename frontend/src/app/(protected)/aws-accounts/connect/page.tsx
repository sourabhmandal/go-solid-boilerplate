"use client";

import Link from "next/link";
import { ArrowLeftIcon } from "lucide-react";
import { useGetAwsOnboarding } from "@/api/aws";
import { ConfigGuard } from "@/components/config-guard";
import { ConnectOrganization } from "@/components/aws/connect-organization";
import { ConnectSingle } from "@/components/aws/connect-single";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { AWS_ACCOUNTS_PAGE_ROUTE } from "@/routes";

export default function ConnectAwsPage() {
  const { data: onboarding, isLoading, error } = useGetAwsOnboarding();

  return (
    <ConfigGuard componentKey="aws_manage_accounts">
      <div className="mx-auto max-w-3xl space-y-6 p-6">
        <div className="flex items-center justify-between gap-4">
          <div>
            <h1 className="text-2xl font-semibold tracking-tight">
              Connect AWS Account
            </h1>
            <p className="text-sm text-muted-foreground">
              Grant KumoLens read-only access to discover resources and verify
              coverage.
            </p>
          </div>
          <Button variant="ghost" size="sm" asChild>
            <Link href={AWS_ACCOUNTS_PAGE_ROUTE}>
              <ArrowLeftIcon className="mr-2 h-4 w-4" />
              Back to accounts
            </Link>
          </Button>
        </div>

        {isLoading ? (
          <div className="rounded-lg border p-6 text-sm text-muted-foreground">
            Loading onboarding details...
          </div>
        ) : error || !onboarding ? (
          <div className="rounded-lg border border-destructive/50 p-6 text-sm text-destructive">
            Failed to load AWS onboarding details. Please try again.
          </div>
        ) : (
          <>
            <Tabs defaultValue="single" className="space-y-4">
              <TabsList>
                <TabsTrigger value="single">Single account</TabsTrigger>
                <TabsTrigger value="organization">Organization</TabsTrigger>
              </TabsList>
              <TabsContent value="single">
                <ConnectSingle onboarding={onboarding} />
              </TabsContent>
              <TabsContent value="organization">
                <ConnectOrganization onboarding={onboarding} />
              </TabsContent>
            </Tabs>

            <p className="text-xs text-muted-foreground">
              This role trusts{" "}
              <code className="rounded bg-muted px-1 py-0.5 font-mono">
                {onboarding.scannerPrincipalArn}
              </code>{" "}
              only.
            </p>
          </>
        )}
      </div>
    </ConfigGuard>
  );
}
