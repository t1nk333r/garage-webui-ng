import api from "@/lib/api";
import {
  useMutation,
  UseMutationOptions,
  useQuery,
} from "@tanstack/react-query";
import {
  BlockError,
  BlockInfo,
  MultiNode,
  NodeScope,
  PurgeResult,
  RepairType,
  Worker,
} from "./types";

type Options<TData, TVariables> = Omit<
  UseMutationOptions<TData, Error, TVariables>,
  "mutationFn"
>;

/** How often the live tables refresh while the page is open. */
const REFRESH_MS = 5000;

export const useWorkers = (node: NodeScope) =>
  useQuery({
    queryKey: ["operations", "workers", node],
    queryFn: () =>
      api.post<MultiNode<Worker[]>>("/v2/ListWorkers", {
        params: { node },
        body: {},
      }),
    refetchInterval: REFRESH_MS,
  });

export const useBlockErrors = (node: NodeScope) =>
  useQuery({
    queryKey: ["operations", "block-errors", node],
    queryFn: () =>
      api.get<MultiNode<BlockError[]>>("/v2/ListBlockErrors", {
        params: { node },
      }),
    refetchInterval: REFRESH_MS,
  });

export const useWorkerVariables = (node: NodeScope) =>
  useQuery({
    queryKey: ["operations", "variables", node],
    queryFn: () =>
      api.post<MultiNode<Record<string, string>>>("/v2/GetWorkerVariable", {
        params: { node },
        body: { variable: null },
      }),
  });

export const useBlockInfo = (node?: string | null, hash?: string | null) =>
  useQuery({
    queryKey: ["operations", "block", node, hash],
    queryFn: () =>
      api.post<MultiNode<BlockInfo>>("/v2/GetBlockInfo", {
        params: { node },
        body: { blockHash: hash },
      }),
    enabled: !!node && !!hash,
  });

export const useLaunchRepair = (
  options?: Options<MultiNode<unknown>, { node: NodeScope; repairType: RepairType }>
) =>
  useMutation({
    mutationFn: ({ node, repairType }) =>
      api.post<MultiNode<unknown>>("/v2/LaunchRepairOperation", {
        params: { node },
        body: { repairType },
      }),
    ...options,
  });

export const useCreateSnapshot = (
  options?: Options<MultiNode<unknown>, NodeScope>
) =>
  useMutation({
    mutationFn: (node) =>
      api.post<MultiNode<unknown>>("/v2/CreateMetadataSnapshot", {
        params: { node },
      }),
    ...options,
  });

export const useSetWorkerVariable = (
  options?: Options<
    MultiNode<{ variable: string; value: string }>,
    { node: NodeScope; variable: string; value: string }
  >
) =>
  useMutation({
    mutationFn: ({ node, variable, value }) =>
      api.post<MultiNode<{ variable: string; value: string }>>(
        "/v2/SetWorkerVariable",
        { params: { node }, body: { variable, value } }
      ),
    ...options,
  });

/** Retries the given blocks, each on the node that reported it. */
export const useRetryBlocks = (
  options?: Options<MultiNode<{ count: number }>[], Map<string, string[]>>
) =>
  useMutation({
    mutationFn: (byNode) =>
      Promise.all(
        [...byNode].map(([node, blockHashes]) =>
          api.post<MultiNode<{ count: number }>>("/v2/RetryBlockResync", {
            params: { node },
            body: { blockHashes },
          })
        )
      ),
    ...options,
  });

/**
 * Purges the given blocks, each on the node that reported it. This deletes
 * every object and upload that uses them, for good.
 */
export const usePurgeBlocks = (
  options?: Options<MultiNode<PurgeResult>[], Map<string, string[]>>
) =>
  useMutation({
    mutationFn: (byNode) =>
      Promise.all(
        [...byNode].map(([node, hashes]) =>
          api.post<MultiNode<PurgeResult>>("/v2/PurgeBlocks", {
            params: { node },
            body: hashes,
          })
        )
      ),
    ...options,
  });
