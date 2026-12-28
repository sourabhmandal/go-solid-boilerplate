"use client";

import * as React from "react";
import { useRouter } from "next/navigation";
import { ExternalLinkIcon } from "lucide-react";
import type { AwsOnboarding } from "@/types";
import { useCreateAwsConnection } from "@/api/aws";
import { normalizeAccountId } from "@/lib/aws-accounts";
import { AWS_ACCOUNTS_PAGE_ROUTE } from "@/routes";
import { CopyField } from "@/components/aws/copy-field";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";

interface ConnectSingleProps {
  onboarding: AwsOnboarding;
}

export function ConnectSingle({ onboarding }: ConnectSingleProps) {
  const router = useRouter();
  const [accountIdInput, setAccountIdInput] = React.useState("");
  const createConnection = useCreateAwsConnection();

  const normalizedAccountId = normalizeAccountId(accountIdInput);

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!normalizedAccountId) {
      return;
    }
    createConnection.mutate(
      {
        kind: "single",
        rootAccountId: normalizedAccountId,
      },
      {
        onSuccess: () => {
          router.push(AWS_ACCOUNTS_PAGE_ROUTE);
        },
      },
    );
  };

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Step 1: Launch the stack</CardTitle>
          <CardDescription>
            Deploy the read-only {onboarding.roleName} IAM role in your AWS account.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div>
            <Button asChild>
              <a
                href={onboarding.quickCreateUrl}
                target="_blank"
                rel="noopener noreferrer"
              >
                Launch stack in AWS
                <ExternalLinkIcon className="ml-2 h-4 w-4" />
              </a>
            </Button>
          </div>
          <CopyField label="External ID" value={onboarding.externalId} />
          <p className="text-sm text-muted-foreground">
            Tick &apos;I acknowledge that AWS CloudFormation might create IAM
            resources with custom names&apos; before creating.
          </p>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">
            Step 2: Enter your AWS Account ID
          </CardTitle>
          <CardDescription>
            Once the CloudFormation stack status is CREATE_COMPLETE, enter the
            12-digit AWS account ID below.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSubmit} className="flex flex-col gap-3 sm:flex-row">
            <Input
              placeholder="1234-5678-9012"
              value={accountIdInput}
              onChange={(e) => setAccountIdInput(e.target.value)}
              className="font-mono sm:max-w-xs"
              aria-label="AWS Account ID"
            />
            <Button
              type="submit"
              disabled={!normalizedAccountId || createConnection.isPending}
            >
              {createConnection.isPending ? "Connecting..." : "Connect account"}
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
