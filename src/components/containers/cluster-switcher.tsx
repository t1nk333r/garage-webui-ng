import { useClusters } from "@/hooks/useClusters";
import { cn } from "@/lib/utils";
import clusterStore from "@/stores/cluster-store";
import { ChevronsUpDown, Server } from "lucide-react";
import { useEffect, useId } from "react";
import { useNavigate } from "react-router-dom";
import { useStore } from "zustand";

type Props = {
  className?: string;
};

/**
 * Picks the Garage cluster every page talks to. It renders nothing unless the
 * server manages more than one (CLUSTERS_FILE), so a single-cluster install
 * looks exactly as before.
 *
 * It is mounted in both sidebars whatever the count, because it also forgets
 * a stored cluster the server no longer lists, which would otherwise send
 * every request to a 404.
 */
const ClusterSwitcher = ({ className }: Props) => {
  const { data: clusters } = useClusters();
  const selected = useStore(clusterStore, (s) => s.id);
  const navigate = useNavigate();
  const labelId = useId();

  useEffect(() => {
    if (!clusters || selected === null) return;
    if (!clusters.some((c) => c.id === selected && !c.primary)) {
      clusterStore.setCluster(null);
    }
  }, [clusters, selected]);

  if (!clusters || clusters.length < 2) return null;

  const primary = clusters.find((c) => c.primary) ?? clusters[0];
  const value = selected ?? primary.id;

  const onChange = (id: string) => {
    if (id === value) return;
    // Pages name buckets, keys and nodes of the cluster they were opened on;
    // none of them exist on another, so the switch starts at the dashboard.
    navigate("/");
    clusterStore.setCluster(id === primary.id ? null : id);
  };

  return (
    <div className={cn("relative", className)}>
      <span id={labelId} className="sr-only">
        Cluster
      </span>
      <Server
        size={15}
        aria-hidden="true"
        className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 opacity-60"
      />
      <select
        aria-labelledby={labelId}
        className="h-9 w-full cursor-pointer appearance-none truncate rounded-btn border border-base-300 bg-base-100 pl-9 pr-8 text-sm font-medium transition-colors hover:border-base-content/25 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        value={value}
        onChange={(e) => onChange(e.target.value)}
      >
        {clusters.map((c) => (
          <option key={c.id} value={c.id}>
            {c.name}
          </option>
        ))}
      </select>
      <ChevronsUpDown
        size={14}
        aria-hidden="true"
        className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 opacity-50"
      />
    </div>
  );
};

export default ClusterSwitcher;
