import SectionCard from "@/components/modern/section-card";
import Button from "@/components/ui/button";
import { useAuth } from "@/hooks/useAuth";
import { copyToClipboard, handleError } from "@/lib/utils";
import { useQueryClient } from "@tanstack/react-query";
import { Copy, RotateCw, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { Alert } from "react-daisyui";
import { toast } from "sonner";
import { useBlockErrors, usePurgeBlocks, useRetryBlocks } from "../hooks";
import {
  formatSecs,
  hashesByNode,
  nodeErrors,
  nodeLabel,
  perNodeRows,
  purgePlan,
} from "../lib";
import { MultiNode, NodeScope } from "../types";
import BlockInfoDialog from "./block-info-dialog";
import ConfirmDialog from "./confirm-dialog";

type Props = {
  node: NodeScope;
  hostnames: Record<string, string | undefined>;
};

const rowId = (node: string, hash: string) => `${node}:${hash}`;

/**
 * Data blocks a node could not fetch. Retry asks the node to try again now;
 * purge gives up on them, deleting every object that uses them.
 */
const BlockErrorsCard = ({ node, hostnames }: Props) => {
  const { canWrite } = useAuth();
  const queryClient = useQueryClient();
  const { data, error, isLoading } = useBlockErrors(node);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [details, setDetails] = useState<{ node: string; hash: string } | null>(
    null
  );
  const [confirmPurge, setConfirmPurge] = useState(false);
  const failed = nodeErrors(data, hostnames);
  const showNode = node === "*";

  const rows = useMemo(() => perNodeRows(data), [data]);
  const chosen = rows.filter(({ node: n, item }) =>
    selected.has(rowId(n, item.blockHash))
  );
  const targets = (chosen.length ? chosen : rows).map(({ node: n, item }) => ({
    node: n,
    hash: item.blockHash,
  }));

  const refresh = () => {
    setSelected(new Set());
    queryClient.invalidateQueries({ queryKey: ["operations"] });
  };

  const reportFailures = (results: MultiNode<unknown>[]) => {
    const messages = results
      .map((r) => nodeErrors(r, hostnames))
      .filter(Boolean);
    if (messages.length) toast.error(messages.join("; "));
  };

  const uniqueBlocks = new Set(targets.map((t) => t.hash)).size;
  const retry = useRetryBlocks({
    onSuccess: (results) => {
      const nodes = results.reduce(
        (sum, r) => sum + Object.keys(r.success).length,
        0
      );
      toast.success(
        `Asked ${nodes} node${nodes === 1 ? "" : "s"} to retry ` +
          `${uniqueBlocks} block${uniqueBlocks === 1 ? "" : "s"}`
      );
      reportFailures(results);
      refresh();
    },
    onError: handleError,
  });

  const purge = usePurgeBlocks({
    onSuccess: (results) => {
      const total = { objects: 0, uploads: 0, blocks: 0 };
      for (const r of results) {
        for (const v of Object.values(r.success)) {
          total.objects += v.objectsDeleted;
          total.uploads += v.uploadsDeleted;
          total.blocks += v.blocksPurged;
        }
      }
      toast.success(
        `Purged ${total.blocks} block${total.blocks === 1 ? "" : "s"}: ` +
          `${total.objects} object${total.objects === 1 ? "" : "s"} and ` +
          `${total.uploads} upload${total.uploads === 1 ? "" : "s"} deleted`
      );
      reportFailures(results);
      setConfirmPurge(false);
      refresh();
    },
    onError: handleError,
  });

  const toggle = (id: string) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const scopeText = chosen.length
    ? `${chosen.length} selected`
    : `all ${rows.length}`;

  return (
    <SectionCard
      title="Block errors"
      description="Data blocks a node could not fetch from the others. Garage retries them on its own, with growing delays."
      action={
        canWrite && rows.length ? (
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              icon={RotateCw}
              disabled={retry.isPending}
              onClick={() => retry.mutate(hashesByNode(targets))}
            >
              Retry {scopeText}
            </Button>
            <Button
              size="sm"
              color="error"
              icon={Trash2}
              onClick={() => setConfirmPurge(true)}
            >
              Purge {scopeText}
            </Button>
          </div>
        ) : null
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
          No block errors. Every node has all the blocks it should.
        </p>
      ) : (
        <div className="w-full overflow-x-auto">
          <table className="table table-sm">
            <thead>
              <tr>
                {canWrite ? <th /> : null}
                {showNode ? <th>Node</th> : null}
                <th>Block</th>
                <th>Used by</th>
                <th>Failures</th>
                <th>Last try</th>
                <th>Next try</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(({ node: id, item }) => {
                const key = rowId(id, item.blockHash);
                return (
                  <tr key={key}>
                    {canWrite ? (
                      <td>
                        <input
                          type="checkbox"
                          className="checkbox checkbox-sm checkbox-primary"
                          aria-label={`Select block ${item.blockHash.slice(0, 12)}`}
                          checked={selected.has(key)}
                          onChange={() => toggle(key)}
                        />
                      </td>
                    ) : null}
                    {showNode ? <td>{nodeLabel(id, hostnames)}</td> : null}
                    <td>
                      <span className="flex items-center gap-1">
                        <button
                          type="button"
                          className="link link-hover font-mono"
                          title={item.blockHash}
                          onClick={() =>
                            setDetails({ node: id, hash: item.blockHash })
                          }
                        >
                          {item.blockHash.slice(0, 16)}…
                        </button>
                        <Button
                          size="xs"
                          color="ghost"
                          icon={Copy}
                          aria-label="Copy block hash"
                          onClick={() => copyToClipboard(item.blockHash)}
                        />
                      </span>
                    </td>
                    <td className="tabular-nums">
                      {item.refcount} version{item.refcount === 1 ? "" : "s"}
                    </td>
                    <td className="tabular-nums">{item.errorCount}</td>
                    <td>{formatSecs(item.lastTrySecsAgo)} ago</td>
                    <td>in {formatSecs(item.nextTryInSecs)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <BlockInfoDialog
        node={details?.node ?? null}
        hash={details?.hash ?? null}
        hostnames={hostnames}
        onClose={() => setDetails(null)}
      />

      <ConfirmDialog
        isOpen={confirmPurge}
        title={`Purge ${uniqueBlocks} block${uniqueBlocks === 1 ? "" : "s"}?`}
        confirmLabel="Purge and delete objects"
        color="error"
        phrase="purge"
        busy={purge.isPending}
        onCancel={() => setConfirmPurge(false)}
        onConfirm={() => purge.mutate(purgePlan(targets))}
      >
        <p>
          Garage gives up on these blocks and{" "}
          <strong>permanently deletes every object and unfinished upload</strong>{" "}
          that uses them, in every bucket. This cannot be undone.
        </p>
        <p>
          Purge only blocks that are lost for good, for example after a node
          died with the only copy. Open a block to see which objects use it.
        </p>
      </ConfirmDialog>
    </SectionCard>
  );
};

export default BlockErrorsCard;
