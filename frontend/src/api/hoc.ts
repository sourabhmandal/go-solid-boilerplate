import {
  useQuery,
  useMutation,
  useInfiniteQuery,
  useQueryClient,
  type UseQueryOptions,
  type UseMutationOptions,
  type QueryKey,
} from "@tanstack/react-query";
import { toast } from "sonner";
import {
  apiDelete,
  apiGet,
  apiPost,
  apiPut,
  type QueryParamValue,
} from "@/api/fetch";

export type HttpMethod = "GET" | "POST" | "PUT" | "DELETE";

/**
 * Factory for creating typed React Query `useQuery` hooks backed by `apiGet`.
 */
export function createApiQueryHook<TData, TParams = Record<string, QueryParamValue>>(
  baseQueryKey: QueryKey,
  getUrl: string | ((params: TParams) => string),
  headers?: Record<string, string>,
) {
  return function useGeneratedQuery(
    params?: TParams,
    options?: Omit<UseQueryOptions<TData, Error, TData, QueryKey>, "queryKey" | "queryFn">,
  ) {
    const computedUrl = typeof getUrl === "function" ? getUrl(params as TParams) : getUrl;
    const computedQueryKey = params !== undefined ? [...baseQueryKey, params] : baseQueryKey;

    return useQuery<TData, Error>({
      queryKey: computedQueryKey,
      queryFn: async ({ signal }) => {
        const queryParams =
          typeof getUrl === "function"
            ? {}
            : ((params as Record<string | number, QueryParamValue>) ?? {});
        return await apiGet<TData>(computedUrl, headers, queryParams, { signal });
      },
      ...options,
    });
  };
}

/**
 * Factory for creating offset-paginated React Query `useInfiniteQuery` hooks.
 */
export function createApiInfiniteQueryHook<
  TData,
  TParams extends Record<string, QueryParamValue> = Record<string, QueryParamValue>,
>(
  baseQueryKey: QueryKey,
  url: string,
  getOffsetParam: (lastPage: TData) => number | undefined,
) {
  return function useGeneratedInfiniteQuery(
    params?: TParams,
    options?: { enabled?: boolean },
  ) {
    const baseFilters = params ?? ({} as TParams);

    return useInfiniteQuery({
      queryKey: [...baseQueryKey, baseFilters],
      queryFn: async ({ pageParam = 0, signal }: { pageParam?: number; signal: AbortSignal }) => {
        const queryParams: Record<string | number, QueryParamValue> = {
          ...baseFilters,
          offset: pageParam,
        };
        return await apiGet<TData>(url, {}, queryParams, { signal });
      },
      initialPageParam: typeof baseFilters.offset === "number" ? baseFilters.offset : 0,
      getNextPageParam: (lastPage: TData) => getOffsetParam(lastPage),
      ...options,
    });
  };
}

/**
 * Factory for creating typed React Query `useMutation` hooks with automatic cache invalidation.
 */
export function createApiMutationHook<TData, TVariables = void, TContext = unknown>(config: {
  method: HttpMethod;
  url: string | ((variables: TVariables) => string);
  transformBody?: (variables: TVariables) => unknown;
  invalidateQueryKeys?: QueryKey[];
  successMessage?: string | ((data: TData, variables: TVariables) => string);
  onSuccessRedirect?: string | ((data: TData) => string);
}) {
  return function useGeneratedMutation(
    options?: Omit<UseMutationOptions<TData, Error, TVariables, TContext>, "mutationFn">,
  ) {
    const queryClient = useQueryClient();
    const { onSuccess: userOnSuccess, ...restOptions } = options ?? {};

    return useMutation<TData, Error, TVariables, TContext>({
      ...restOptions,
      mutationFn: async (variables: TVariables) => {
        const targetUrl = typeof config.url === "function" ? config.url(variables) : config.url;
        const body = config.transformBody ? config.transformBody(variables) : variables;

        switch (config.method) {
          case "POST":
            return await apiPost<TData>(targetUrl, body);
          case "PUT":
            return await apiPut<TData>(targetUrl, body);
          case "DELETE":
            return await apiDelete<TData>(targetUrl);
          case "GET":
          default:
            return await apiGet<TData>(targetUrl);
        }
      },
      onSuccess: (data, variables, context, mutation) => {
        if (config.invalidateQueryKeys) {
          config.invalidateQueryKeys.forEach((key) => {
            queryClient.invalidateQueries({ queryKey: key });
          });
        }

        if (config.successMessage) {
          const msg =
            typeof config.successMessage === "function"
              ? config.successMessage(data, variables)
              : config.successMessage;
          toast.success(msg, { position: "top-center", closeButton: true });
        }

        if (config.onSuccessRedirect && typeof window !== "undefined") {
          const redirectUrl =
            typeof config.onSuccessRedirect === "function"
              ? config.onSuccessRedirect(data)
              : config.onSuccessRedirect;
          window.location.href = redirectUrl;
        }

        userOnSuccess?.(data, variables, context, mutation);
      },
    });
  };
}
