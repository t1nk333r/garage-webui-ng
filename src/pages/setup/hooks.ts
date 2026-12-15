import { useMutation, UseMutationOptions, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { setupSchema } from "./schema";
import api from "@/lib/api";
import { toast } from "sonner";

type SetupBody = z.infer<typeof setupSchema>;

// Creating the first administrator also signs it in, so invalidating the auth
// query is what moves the UI from the wizard into the app.
export const useSetup = (
  options?: Omit<UseMutationOptions<unknown, Error, SetupBody>, "mutationFn">
) => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (body: SetupBody) => {
      return api.post("/setup", { body });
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
