import api from "@/lib/api";
import {
  useMutation,
  UseMutationOptions,
  useQuery,
} from "@tanstack/react-query";
import { Key, KeyInfo, UpdateKeyBody } from "./types";
import { CreateKeySchema } from "./schema";

export const useKeys = () => {
  return useQuery({
    queryKey: ["keys"],
    queryFn: () => api.get<Key[]>("/v2/ListKeys"),
  });
};

export const useCreateKey = (
  options?: UseMutationOptions<KeyInfo, Error, CreateKeySchema>
) => {
  return useMutation({
    mutationFn: async (body) => {
      if (body.isImport) {
        return api.post<KeyInfo>("/v2/ImportKey", { body });
      }
      return api.post<KeyInfo>("/v2/CreateKey", { body });
    },
    ...options,
  });
};

export const useRemoveKey = (
  options?: UseMutationOptions<unknown, Error, string>
) => {
  return useMutation({
    mutationFn: (id) => api.post("/v2/DeleteKey", { params: { id } }),
    ...options,
  });
};

/** One key's details, without its secret. */
export const useKeyInfo = (id?: string | null) => {
  return useQuery({
    queryKey: ["key", id],
    queryFn: () => api.get<KeyInfo>("/v2/GetKeyInfo", { params: { id } }),
    enabled: !!id,
  });
};

export const useUpdateKey = (
  id?: string | null,
  options?: UseMutationOptions<KeyInfo, Error, UpdateKeyBody>
) => {
  return useMutation({
    mutationFn: (body) =>
      api.post<KeyInfo>("/v2/UpdateKey", { params: { id }, body }),
    ...options,
  });
};
