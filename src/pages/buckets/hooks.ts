import api from "@/lib/api";
import {
  useMutation,
  UseMutationOptions,
  useQuery,
} from "@tanstack/react-query";
import { Bucket, GetBucketRes } from "./types";
import { CreateBucketSchema } from "./schema";

export const useBuckets = () => {
  return useQuery({
    queryKey: ["buckets"],
    queryFn: () => api.get<GetBucketRes>("/buckets"),
  });
};

export const useCreateBucket = (
  options?: UseMutationOptions<Bucket, Error, CreateBucketSchema>
) => {
  return useMutation({
    mutationFn: (body) => api.post<Bucket>("/v2/CreateBucket", { body }),
    ...options,
  });
};
