import type {
  ApiSuccessResponse,
  AwsAccountsResponse,
  AwsConnection,
  AwsOnboarding,
  CreateAwsConnectionPayload,
  RecheckAwsAccepted,
  RecheckAwsPayload,
} from "@/types";
import {
  API_AWS_ACCOUNTS_ROUTE,
  API_AWS_CHECKS_ROUTE,
  API_AWS_CONNECTION_BY_ID_ROUTE,
  API_AWS_CONNECTIONS_ROUTE,
  API_AWS_ONBOARDING_ROUTE,
} from "@/routes";
import { createApiMutationHook, createApiQueryHook } from "@/api/hoc";

export const useGetAwsOnboarding = createApiQueryHook<AwsOnboarding>(
  ["aws-onboarding"],
  API_AWS_ONBOARDING_ROUTE,
);

export const useGetAwsAccounts = createApiQueryHook<AwsAccountsResponse>(
  ["aws-accounts"],
  API_AWS_ACCOUNTS_ROUTE,
);

export const useCreateAwsConnection = createApiMutationHook<
  AwsConnection,
  CreateAwsConnectionPayload
>({
  method: "POST",
  url: API_AWS_CONNECTIONS_ROUTE,
  invalidateQueryKeys: [["aws-accounts"]],
  successMessage: "AWS connection created. Verification started.",
});

export const useRecheckAws = createApiMutationHook<
  RecheckAwsAccepted,
  RecheckAwsPayload | void
>({
  method: "POST",
  url: API_AWS_CHECKS_ROUTE,
  invalidateQueryKeys: [["aws-accounts"]],
  successMessage: "Verification recheck started.",
});

export const useDeleteAwsConnection = createApiMutationHook<
  ApiSuccessResponse,
  string
>({
  method: "DELETE",
  url: (id) => API_AWS_CONNECTION_BY_ID_ROUTE(id),
  invalidateQueryKeys: [["aws-accounts"]],
  successMessage: "AWS connection deleted.",
});
