import Page from "@/context/page-context";
import { useClusterStatus } from "@/pages/cluster/hooks";
import { useMemo, useState } from "react";
import { Select } from "react-daisyui";
import BlockErrorsCard from "./components/block-errors-card";
import MaintenanceCard from "./components/maintenance-card";
import TuningCard from "./components/tuning-card";
import WorkersCard from "./components/workers-card";
import { nodeLabels } from "./lib";

/**
 * Cluster maintenance: what Garage's background workers are doing, blocks a
 * node could not fetch, repairs, scrub, metadata snapshots and worker tuning.
 * Everything acts on all nodes or on the one picked at the top.
 */
const OperationsPage = () => {
  const { data: status } = useClusterStatus();
  const [node, setNode] = useState("*");

  const nodes = useMemo(
    () => status?.nodes ?? status?.knownNodes ?? [],
    [status]
  );
  const hostnames = useMemo(() => nodeLabels(nodes), [nodes]);
  const scopeLabel =
    node === "*"
      ? "every node"
      : hostnames[node] || `node ${node.slice(0, 16)}`;

  return (
    <div className="container flex flex-col gap-4 md:gap-6">
      <Page
        title="Operations"
        subtitle="Workers, block errors, repairs and snapshots"
        actions={
          <Select
            size="sm"
            aria-label="Nodes"
            value={node}
            onChange={(e) => setNode(e.target.value)}
          >
            <option value="*">All nodes</option>
            {nodes.map((n) => (
              <option key={n.id} value={n.id}>
                {hostnames[n.id] || n.id.slice(0, 16)}
                {n.isUp ? "" : " (down)"}
              </option>
            ))}
          </Select>
        }
      />

      <WorkersCard node={node} hostnames={hostnames} />
      <BlockErrorsCard node={node} hostnames={hostnames} />
      <MaintenanceCard node={node} scopeLabel={scopeLabel} hostnames={hostnames} />
      <TuningCard node={node} scopeLabel={scopeLabel} hostnames={hostnames} />
    </div>
  );
};

export default OperationsPage;
