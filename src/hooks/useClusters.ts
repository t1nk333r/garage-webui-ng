import api from "@/lib/api";
import { useQuery } from "@tanstack/react-query";

export type ClusterInfo = {
  id: string;
  name: string;
  /** The cluster requests go to without a /c/<id> prefix. */
  primary: boolean;
};

export const useClusters = () =>
  useQuery<ClusterInfo[]>({
    queryKey: ["clusters"],
    queryFn: () => api.get("/clusters"),
    staleTime: 5 * 60 * 1000,
  });
