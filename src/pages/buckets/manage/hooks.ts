import api, { APIError, encodeObjectPath } from "@/lib/api";
import {
  MutationOptions,
  useMutation,
  UseMutationOptions,
  useQuery,
} from "@tanstack/react-query";
import {
  Bucket,
  DirectoryListingStatus,
  DirectoryListingSync,
  DirectoryListingTheme,
  CorsRule,
  CorsStatus,
  LifecycleRule,
  LifecycleStatus,
  Permissions,
  Quotas,
} from "../types";
import { handleError } from "@/lib/utils";

export const useMultipartUploads = (browseName: string) => {
  return useQuery({
    queryKey: ["multipart", browseName],
    queryFn: () =>
      api.get<{ uploads: { key: string; uploadId: string; initiated: string }[] }>(
        `/multipart/${browseName}`
      ),
    enabled: !!browseName,
  });
};

export const useAbortMultipart = (
  browseName: string,
  options?: MutationOptions<
    unknown,
    Error,
    { key: string; uploadId: string } | { all: true }
  >
) => {
  return useMutation({
    mutationFn: (v) =>
      api.delete(`/multipart/${browseName}`, {
        params: "all" in v ? { all: true } : { key: v.key, uploadId: v.uploadId },
      }),
    ...options,
  });
};

export const useBucket = (id?: string | null) => {
  return useQuery({
    queryKey: ["bucket", id],
    queryFn: () => api.get<Bucket>("/v2/GetBucketInfo", { params: { id } }),
    enabled: !!id,
  });
};

/** The UpdateBucket body: each part is optional and left alone if absent. */
export type UpdateBucketBody = {
  websiteAccess?: {
    enabled: boolean;
    indexDocument?: string | null;
    errorDocument?: string | null;
  };
  quotas?: Partial<Quotas>;
};

export const useUpdateBucket = (
  id?: string | null,
  options?: UseMutationOptions<Bucket, Error, UpdateBucketBody>
) => {
  return useMutation({
    mutationFn: (values: UpdateBucketBody) => {
      return api.post<Bucket>("/v2/UpdateBucket", {
        params: { id },
        body: values,
      });
    },
    // These forms auto-save on change with no Save button, so a rejected
    // request has nothing to report it. Without this default the mutation
    // rejects silently and the form keeps showing a value the server never
    // accepted. `...options` is spread last so a caller can still override.
    onError: handleError,
    ...options,
  });
};

/** What we can say about a configured document after probing for it. */
export type ObjectPresence = "present" | "missing" | "unknown";

/**
 * Classifies the outcome of a HEAD probe.
 *
 * Only a 404 proves absence. Every other failure — most importantly the 500 a
 * bucket with no read+write key produces — means we could not tell, and the UI
 * must stay silent rather than accuse the user of a missing file.
 */
export const classifyObjectProbe = (
  isSuccess: boolean,
  error: unknown
): ObjectPresence => {
  if (isSuccess) return "present";
  if (error && (error as APIError).status === 404) return "missing";
  return "unknown";
};

/**
 * Probes whether `key` exists in the bucket. A GET to /browse/{bucket}/{key}
 * with no view/dl/thumb parameter performs a HeadObject server-side.
 *
 * `browseName` is what every data-plane route takes as {bucket}: the global
 * alias, or the bucket's id when it has none (see `browseName` in
 * manage/context.ts).
 */
export const useObjectExists = (browseName: string, key?: string | null) => {
  const query = useQuery({
    queryKey: ["object-exists", browseName, key],
    queryFn: () => api.get(`/browse/${browseName}/${encodeObjectPath(key!)}`),
    enabled: !!browseName && !!key,
    // A 404 is the answer, not a transient failure worth retrying.
    retry: false,
  });

  return {
    presence: query.isLoading
      ? ("unknown" as ObjectPresence)
      : classifyObjectProbe(query.isSuccess, query.error),
    isLoading: query.isLoading,
  };
};

/**
 * Whether `bucketName` serves generated directory-listing pages. Polls while
 * a refresh is queued or running, so the status line catches up on its own.
 */
export const useDirectoryListing = (bucketName: string, enabled = true) => {
  return useQuery({
    queryKey: ["listing", bucketName],
    queryFn: () => api.get<DirectoryListingStatus>(`/listing/${bucketName}`),
    enabled: !!bucketName && enabled,
    refetchInterval: (query) => (query.state.data?.pending ? 2000 : false),
  });
};

/**
 * Generates the listing pages now: enables listing, or refreshes it. With a
 * theme the pages take its colors; without one they keep theirs.
 */
export const useEnableDirectoryListing = (
  bucketName: string,
  options?: UseMutationOptions<
    DirectoryListingSync,
    Error,
    DirectoryListingTheme | void
  >
) => {
  return useMutation({
    mutationFn: (theme) =>
      api.put<DirectoryListingSync>(
        `/listing/${bucketName}`,
        theme ? { body: { theme } } : undefined
      ),
    ...options,
  });
};

/** Removes every generated listing page; website access is left as it is. */
export const useDisableDirectoryListing = (
  bucketName: string,
  options?: UseMutationOptions<{ deleted: number }, Error, void>
) => {
  return useMutation({
    mutationFn: () => api.delete<{ deleted: number }>(`/listing/${bucketName}`),
    ...options,
  });
};

export const useAddAlias = (
  bucketId?: string | null,
  options?: UseMutationOptions<Bucket, Error, string>
) => {
  return useMutation({
    mutationFn: (alias: string) => {
      return api.post<Bucket>("/v2/AddBucketAlias", {
        body: { bucketId, globalAlias: alias },
      });
    },
    ...options,
  });
};

export const useRemoveAlias = (
  bucketId?: string | null,
  options?: UseMutationOptions<Bucket, Error, string>
) => {
  return useMutation({
    mutationFn: (alias: string) => {
      return api.post<Bucket>("/v2/RemoveBucketAlias", {
        body: { bucketId, globalAlias: alias },
      });
    },
    ...options,
  });
};

export const useAllowKey = (
  bucketId?: string | null,
  options?: MutationOptions<
    Bucket[],
    Error,
    { keyId: string; permissions: Permissions }[]
  >
) => {
  return useMutation({
    mutationFn: async (payload) => {
      const promises = payload.map(async (key) => {
        return api.post<Bucket>("/v2/AllowBucketKey", {
          body: {
            bucketId,
            accessKeyId: key.keyId,
            permissions: key.permissions,
          },
        });
      });
      const result = await Promise.all(promises);
      return result;
    },
    ...options,
  });
};

export const useDenyKey = (
  bucketId?: string | null,
  options?: MutationOptions<
    Bucket,
    Error,
    { keyId: string; permissions: Permissions }
  >
) => {
  return useMutation({
    mutationFn: (payload) => {
      return api.post<Bucket>("/v2/DenyBucketKey", {
        body: {
          bucketId,
          accessKeyId: payload.keyId,
          permissions: payload.permissions,
        },
      });
    },
    ...options,
  });
};

export const useRemoveBucket = (
  options?: MutationOptions<unknown, Error, string>
) => {
  return useMutation({
    mutationFn: (id) => api.post("/v2/DeleteBucket", { params: { id } }),
    ...options,
  });
};

/**
 * The bucket's lifecycle rules. `browseName` is what every data-plane route
 * takes as {bucket}: lifecycle works on a bucket with no global alias.
 */
export const useLifecycle = (browseName: string) => {
  return useQuery({
    queryKey: ["lifecycle", browseName],
    queryFn: () => api.get<LifecycleStatus>(`/lifecycle/${browseName}`),
    enabled: !!browseName,
  });
};

/**
 * Replaces the bucket's whole rule set; an empty list removes every rule. The
 * answer is what Garage stored.
 */
export const useUpdateLifecycle = (
  browseName: string,
  options?: UseMutationOptions<{ rules: LifecycleRule[] }, Error, LifecycleRule[]>
) => {
  return useMutation({
    mutationFn: (rules: LifecycleRule[]) =>
      api.put<{ rules: LifecycleRule[] }>(`/lifecycle/${browseName}`, {
        body: { rules },
      }),
    ...options,
  });
};

/**
 * The bucket's CORS rules, which let web pages on other sites use the bucket
 * from the browser. `browseName` is what every data-plane route takes as
 * {bucket}.
 */
export const useCors = (browseName: string) => {
  return useQuery({
    queryKey: ["cors", browseName],
    queryFn: () => api.get<CorsStatus>(`/cors/${browseName}`),
    enabled: !!browseName,
  });
};

/**
 * Replaces the bucket's whole rule set; an empty list removes every rule. The
 * answer is what Garage stored.
 */
export const useUpdateCors = (
  browseName: string,
  options?: UseMutationOptions<{ rules: CorsRule[] }, Error, CorsRule[]>
) => {
  return useMutation({
    mutationFn: (rules: CorsRule[]) =>
      api.put<{ rules: CorsRule[] }>(`/cors/${browseName}`, {
        body: { rules },
      }),
    ...options,
  });
};
