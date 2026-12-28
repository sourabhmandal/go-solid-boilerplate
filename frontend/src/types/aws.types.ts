import { z } from "zod";

export const awsOnboardingSchema = z.object({
  externalId: z.string(),
  templateUrl: z.string(),
  quickCreateUrl: z.string(),
  scannerPrincipalArn: z.string(),
  roleName: z.string(),
  stackSetCommands: z.array(z.string()),
});
export type AwsOnboarding = z.infer<typeof awsOnboardingSchema>;

export const probeResultSchema = z.object({
  status: z.string(),
  message: z.string().optional(),
});
export type ProbeResult = z.infer<typeof probeResultSchema>;

export const regionResultSchema = probeResultSchema.extend({
  region: z.string(),
});
export type RegionResult = z.infer<typeof regionResultSchema>;

export const permissionResultSchema = probeResultSchema.extend({
  key: z.string(),
  action: z.string(),
});
export type PermissionResult = z.infer<typeof permissionResultSchema>;

export const awsVerdictSchema = z.enum([
  "ready",
  "partial",
  "not_connected",
  "suspended",
  "unknown",
  "checking",
]);
export type AwsVerdict = z.infer<typeof awsVerdictSchema>;

export const accountCoverageSchema = z.object({
  role: probeResultSchema,
  regions: z.array(regionResultSchema),
  permissions: z.array(permissionResultSchema),
  verdict: awsVerdictSchema,
});
export type AccountCoverage = z.infer<typeof accountCoverageSchema>;

export const awsConnectionKindSchema = z.enum(["single", "organization"]);
export type AwsConnectionKind = z.infer<typeof awsConnectionKindSchema>;

export const awsConnectionSchema = z.object({
  id: z.string(),
  kind: awsConnectionKindSchema,
  rootAccountId: z.string(),
  checking: z.boolean(),
  role: probeResultSchema.optional(),
  costServices: z.array(permissionResultSchema),
  createdAt: z.string(),
});
export type AwsConnection = z.infer<typeof awsConnectionSchema>;

export const awsAccountSchema = z.object({
  id: z.string(),
  connectionId: z.string(),
  accountId: z.string(),
  accountName: z.string().nullable(),
  orgStatus: z.string().nullable(),
  verdict: awsVerdictSchema,
  lastCheckedAt: z.string().nullable(),
  interrupted: z.boolean(),
  coverage: accountCoverageSchema.nullable(),
});
export type AwsAccount = z.infer<typeof awsAccountSchema>;

export const awsAccountsResponseSchema = z.object({
  connections: z.array(awsConnectionSchema),
  accounts: z.array(awsAccountSchema),
});
export type AwsAccountsResponse = z.infer<typeof awsAccountsResponseSchema>;

export const createAwsConnectionPayloadSchema = z.object({
  kind: awsConnectionKindSchema,
  rootAccountId: z.string(),
});
export type CreateAwsConnectionPayload = z.infer<
  typeof createAwsConnectionPayloadSchema
>;

export const recheckAwsPayloadSchema = z.object({
  accountId: z.string().optional(),
});
export type RecheckAwsPayload = z.infer<typeof recheckAwsPayloadSchema>;

export const recheckAwsAcceptedSchema = z.object({
  status: z.string(),
});
export type RecheckAwsAccepted = z.infer<typeof recheckAwsAcceptedSchema>;
