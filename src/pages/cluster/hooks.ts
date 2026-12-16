import api from "@/lib/api";
import {
  ApplyLayoutResult,
  AssignNodeBody,
  GetClusterLayoutResult,
  GetNodeInfoResult,
  GetStatusResult,
} from "./types";
import {
  useMutation,
  UseMutationOptions,
  useQuery,
} from "@tanstack/react-query";

/** Caller options for a mutation; the hook supplies mutationFn itself. */
type MutationOptions<TData, TVariables> = Omit<
  UseMutationOptions<TData, Error, TVariables>,
  "mutationFn"
>;

/** One entry per node in ConnectClusterNodes' answer. */
type ConnectNodeResult = { success: boolean; error?: string | null };

export const useNodeInfo = () => {
  return useQuery({
    queryKey: ["node-info"],
    queryFn: () =>
      api.get<GetNodeInfoResult>("/v2/GetNodeInfo", {
        params: { node: "self" },
      }),
    select: (data) => Object.values(data?.success || {})?.[0],
  });
};

export const useClusterStatus = () => {
  return useQuery({
    queryKey: ["status"],
    queryFn: () => api.get<GetStatusResult>("/v2/GetClusterStatus"),
  });
};

export const useClusterLayout = () => {
  return useQuery({
    queryKey: ["layout"],
    queryFn: () => api.get<GetClusterLayoutResult>("/v2/GetClusterLayout"),
  });
};

export const useConnectNode = (
  options?: MutationOptions<ConnectNodeResult, string>
) => {
  return useMutation<ConnectNodeResult, Error, string>({
    mutationFn: async (nodeId) => {
      const [res] = await api.post<ConnectNodeResult[]>(
        "/v2/ConnectClusterNodes",
        { body: [nodeId] }
      );
      if (!res.success) {
        throw new Error(res.error || "Unknown error");
      }
      return res;
    },
    ...options,
  });
};

export const useAssignNode = (
  options?: MutationOptions<GetClusterLayoutResult, AssignNodeBody>
) => {
  return useMutation<GetClusterLayoutResult, Error, AssignNodeBody>({
    mutationFn: (data) =>
      api.post<GetClusterLayoutResult>("/v2/UpdateClusterLayout", {
        body: { parameters: null, roles: [data] },
      }),
    ...options,
  });
};

export const useUnassignNode = (
  options?: MutationOptions<GetClusterLayoutResult, string>
) => {
  return useMutation<GetClusterLayoutResult, Error, string>({
    mutationFn: (nodeId) =>
      api.post<GetClusterLayoutResult>("/v2/UpdateClusterLayout", {
        body: { parameters: null, roles: [{ id: nodeId, remove: true }] },
      }),
    ...options,
  });
};

export const useRevertChanges = (
  options?: MutationOptions<GetClusterLayoutResult, number>
) => {
  return useMutation<GetClusterLayoutResult, Error, number>({
    mutationFn: () =>
      api.post<GetClusterLayoutResult>("/v2/RevertClusterLayout"),
    ...options,
  });
};

export const useApplyChanges = (
  options?: MutationOptions<ApplyLayoutResult, number>
) => {
  return useMutation<ApplyLayoutResult, Error, number>({
    mutationFn: (version) =>
      api.post<ApplyLayoutResult>("/v2/ApplyClusterLayout", {
        body: { version },
      }),
    ...options,
  });
};
