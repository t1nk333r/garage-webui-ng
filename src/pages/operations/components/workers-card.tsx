import SectionCard from "@/components/modern/section-card";
import { useMemo, useState } from "react";
import { Alert, Badge } from "react-daisyui";
import { useWorkers } from "../hooks";
import {
  compareWorkers,
  formatSecs,
  nodeErrors,
  nodeLabel,
  perNodeRows,
  workerStateLabel,
} from "../lib";
import { NodeScope, WorkerState } from "../types";
import Checkbox from "@/components/ui/checkbox";

type Props = {
  node: NodeScope;
  hostnames: Record<string, string | undefined>;
};

const stateColor = (state: WorkerState) =>
  state === "busy" ? "info" : typeof state === "object" ? "warning" : "ghost";

/** Garage's background workers on the chosen nodes, refreshed every 5 s. */
const WorkersCard = ({ node, hostnames }: Props) => {
  const { data, error, isLoading } = useWorkers(node);
  const [activeOnly, setActiveOnly] = useState(true);
  const failed = nodeErrors(data, hostnames);
  const showNode = node === "*";

  const rows = useMemo(
    () =>
      perNodeRows(data)
        .filter(
          ({ item }) =>
            !activeOnly ||
            item.state === "busy" ||
            typeof item.state === "object" ||
            item.consecutiveErrors > 0 ||
            (item.queueLength ?? 0) > 0
        )
        .sort((a, b) => compareWorkers(a.item, b.item)),
    [data, activeOnly]
  );

  return (
    <SectionCard
      title="Workers"
      description="Background tasks such as block resync, scrub and repairs."
      action={
        <Checkbox
          label="Only active or failing"
          checked={activeOnly}
          onChange={(e) => setActiveOnly(e.target.checked)}
          className="p-0"
        />
      }
    >
      {error ? <Alert status="error">{error.message}</Alert> : null}
      {failed ? (
        <Alert status="warning" className="mb-3 text-sm">
          Some nodes did not answer: {failed}
        </Alert>
      ) : null}
      {isLoading ? (
        <p className="text-sm text-base-content/60">Loading…</p>
      ) : rows.length === 0 ? (
        <p className="text-sm text-base-content/60">
          {activeOnly
            ? "No worker is busy or failing."
            : "No workers reported."}
        </p>
      ) : (
        <div className="w-full overflow-x-auto">
          <table className="table table-sm">
            <thead>
              <tr>
                {showNode ? <th>Node</th> : null}
                <th>Worker</th>
                <th>State</th>
                <th>Progress</th>
                <th>Queue</th>
                <th>Errors</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(({ node: id, item }) => (
                <tr key={`${id}-${item.id}`}>
                  {showNode ? <td>{nodeLabel(id, hostnames)}</td> : null}
                  <td className="whitespace-nowrap">{item.name}</td>
                  <td>
                    <Badge size="sm" color={stateColor(item.state)}>
                      {workerStateLabel(item.state)}
                    </Badge>
                  </td>
                  <td className="text-base-content/80">{item.progress ?? "–"}</td>
                  <td className="tabular-nums">{item.queueLength ?? "–"}</td>
                  <td>
                    {item.errors > 0 ? (
                      <>
                        <span
                          className={
                            item.consecutiveErrors > 0 ? "text-error" : undefined
                          }
                        >
                          {item.consecutiveErrors > 0
                            ? `${item.consecutiveErrors} in a row`
                            : `${item.errors} total`}
                        </span>
                        {item.lastError && item.consecutiveErrors > 0 ? (
                          <span className="block text-xs text-base-content/60 max-w-xs whitespace-normal">
                            {item.lastError.message} ·{" "}
                            {formatSecs(item.lastError.secsAgo)} ago
                          </span>
                        ) : null}
                      </>
                    ) : (
                      <span className="text-base-content/60">0</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </SectionCard>
  );
};

export default WorkersCard;
