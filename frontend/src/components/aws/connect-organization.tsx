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

interface ConnectOrganizationProps {
  onboarding: AwsOnboarding;
}

export function ConnectOrganization({ onboarding }: ConnectOrganizationProps) {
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
        kind: "organization",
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
          <CardTitle className="text-base">
            Step 1: Launch the stack in the management account
          </CardTitle>
          <CardDescription>
            Deploy the read-only {onboarding.roleName} IAM role in your AWS
            Organization management account.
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
            Step 2: Deploy the StackSet to member accounts
          </CardTitle>
          <CardDescription>
            Replace &lt;root-ou-id&gt; with your organization root ID (r-xxxx).
            Run in the management account.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          {onboarding.stackSetCommands.map((cmd, idx) => (
            <CopyField key={idx} value={cmd} />
          ))}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">
            Step 3: Enter your Management Account ID
          </CardTitle>
          <CardDescription>
            Once the stack and StackSet deployments finish, enter the 12-digit
            management account ID below.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSubmit} className="flex flex-col gap-3 sm:flex-row">
            <Input
              placeholder="1234-5678-9012"
              value={accountIdInput}
              onChange={(e) => setAccountIdInput(e.target.value)}
              className="font-mono sm:max-w-xs"
              aria-label="Management Account ID"
            />
            <Button
              type="submit"
              disabled={!normalizedAccountId || createConnection.isPending}
            >
              {createConnection.isPending
                ? "Connecting..."
                : "Connect organization"}
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
