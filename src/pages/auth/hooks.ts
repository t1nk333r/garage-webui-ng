import { useMutation, UseMutationOptions, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { loginSchema } from "./schema";
import api from "@/lib/api";
import { toast } from "sonner";

type LoginBody = z.infer<typeof loginSchema>;

export const useLogin = (
  options?: Omit<UseMutationOptions<unknown, Error, LoginBody>, "mutationFn">
) => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (body: LoginBody) => {
      return api.post("/auth/login", { body });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["auth"] });
    },
    onError: (err) => {
      toast.error(err?.message || "Unknown error");
    },
    ...options,
  });
};
