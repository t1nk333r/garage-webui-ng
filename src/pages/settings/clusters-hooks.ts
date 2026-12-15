import api from "@/lib/api";
import {
  useMutation,
  UseMutationOptions,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { ManagedCluster, ProbeResult } from "./clusters-schema";

export const managedClustersKey = ["admin-clusters"];

export const useManagedClusters = (enabled = true) =>
  useQuery({
    queryKey: managedClustersKey,
    queryFn: () => api.get<ManagedCluster[]>("/admin/clusters"),
    enabled,
  });

/**
 * The status dot of one row: probes a configured cluster by ID with what the
 * server already holds, so no token is sent from the browser.
 */
export const useClusterStatus = (id: string, enabled = true) =>
  useQuery({
    queryKey: ["cluster-probe", id],
    queryFn: () => api.post<ProbeResult>("/admin/clusters/test", { body: { id } }),
    enabled,
    staleTime: 60 * 1000,
    retry: false,
  });

export type ClusterPayload = {
  id?: string;
  name?: string;
  adminUrl?: string;
  adminToken?: string;
  s3Url?: string;
  s3Region?: string;
  s3PublicUrl?: string;
  webPublicUrl?: string;
};

export const useTestCluster = (
  options?: UseMutationOptions<ProbeResult, Error, ClusterPayload>
) =>
  useMutation<ProbeResult, Error, ClusterPayload>({
    mutationFn: (body) => api.post<ProbeResult>("/admin/clusters/test", { body }),
    ...options,
  });

/**
 * Every change refreshes this tab, the switcher's list and the row statuses.
 * The caller's options are spread first and onSuccess composed on top, as in
 * users-hooks.ts, so a dialog's own onSuccess cannot drop the refresh.
 */
const useRefreshing = <TData, TVars>(
  mutationFn: (vars: TVars) => Promise<TData>,
  options?: UseMutationOptions<TData, Error, TVars>
) => {
  const queryClient = useQueryClient();
  return useMutation<TData, Error, TVars>({
    ...options,
    mutationFn,
    onSuccess: (data, vars, context) => {
      queryClient.invalidateQueries({ queryKey: managedClustersKey });
      queryClient.invalidateQueries({ queryKey: ["clusters"] });
      queryClient.invalidateQueries({ queryKey: ["cluster-probe"] });
      options?.onSuccess?.(data, vars, context);
    },
  });
};

export const useCreateCluster = (
  options?: UseMutationOptions<ManagedCluster, Error, ClusterPayload>
) => useRefreshing((body) => api.post<ManagedCluster>("/admin/clusters", { body }), options);

export const useUpdateCluster = (
  options?: UseMutationOptions<ManagedCluster, Error, ClusterPayload & { id: string }>
) =>
  useRefreshing(
    ({ id, ...body }) =>
      api.fetch<ManagedCluster>(`/admin/clusters/${encodeURIComponent(id)}`, {
        method: "PATCH",
        body,
      }),
    options
  );

export const useDeleteCluster = (options?: UseMutationOptions<boolean, Error, string>) =>
  useRefreshing(
    (id) => api.delete<boolean>(`/admin/clusters/${encodeURIComponent(id)}`),
    options
  );
