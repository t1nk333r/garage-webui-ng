import SectionCard from "@/components/modern/section-card";
import Button from "@/components/ui/button";
import { useAuth } from "@/hooks/useAuth";
import { handleError } from "@/lib/utils";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { useCreateSnapshot, useLaunchRepair } from "../hooks";
import { nodeErrors } from "../lib";
import { MultiNode, NodeScope, RepairType, ScrubCommand } from "../types";
import ConfirmDialog from "./confirm-dialog";

type Props = {
  node: NodeScope;
  scopeLabel: string;
  hostnames: Record<string, string | undefined>;
};

type Repair = {
  type: Exclude<RepairType, { scrub: ScrubCommand }>;
  title: string;
  description: string;
  warning?: string;
};

// Garage's own descriptions (garage repair --help), in plainer words.
const REPAIRS: Repair[] = [
  {
    type: "tables",
    title: "Sync metadata tables",
    description: "Fully syncs every metadata table with the other nodes.",
  },
  {
    type: "blocks",
    title: "Repair blocks",
    description:
      "Checks that this node has every data block it should, fetches missing ones and drops ones it should not keep.",
  },
  {
    type: "versions",
    title: "Repair versions",
    description: "Passes object deletions on to the version table again.",
  },
  {
    type: "multipartUploads",
    title: "Repair multipart uploads",
    description:
      "Passes object deletions on to the multipart upload table again.",
  },
  {
    type: "blockRefs",
    title: "Repair block references",
    description: "Passes version deletions on to the block reference table again.",
  },
  {
    type: "blockRc",
    title: "Recount block references",
    description: "Recalculates how many versions use each data block.",
  },
  {
    type: "rebalance",
    title: "Rebalance disks",
    description:
      "Moves data blocks between the data directories of a node with several disks.",
  },
  {
    type: "aliases",
    title: "Repair bucket aliases",
    description: "Fixes inconsistent bucket aliases.",
    warning: "Garage marks this repair as experimental.",
  },
  {
    type: "clearResyncQueue",
    title: "Clear the resync queue",
    description:
      "Empties the queue of blocks waiting to be resynced, and the list of block errors with it.",
    warning: "Run Repair blocks right after, or missing blocks stay missing.",
  },
];

const SCRUB: { command: ScrubCommand; label: string }[] = [
  { command: "start", label: "Start" },
  { command: "pause", label: "Pause" },
  { command: "resume", label: "Resume" },
  { command: "cancel", label: "Cancel" },
];

type Pending =
  | { kind: "repair"; repair: Repair }
  | { kind: "scrub"; command: ScrubCommand }
  | { kind: "snapshot" };

/** Repairs, scrub and metadata snapshots, run on the chosen nodes. */
const MaintenanceCard = ({ node, scopeLabel, hostnames }: Props) => {
  const { canWrite } = useAuth();
  const queryClient = useQueryClient();
  const [pending, setPending] = useState<Pending | null>(null);

  const report = (what: string) => (res: MultiNode<unknown>) => {
    const ok = Object.keys(res.success ?? {}).length;
    const failed = nodeErrors(res, hostnames);
    if (ok) toast.success(`${what} on ${ok} node${ok === 1 ? "" : "s"}`);
    if (failed) toast.error(failed);
    setPending(null);
    queryClient.invalidateQueries({ queryKey: ["operations", "workers"] });
  };

  const repair = useLaunchRepair({ onError: handleError });
  const snapshot = useCreateSnapshot({ onError: handleError });
  const busy = repair.isPending || snapshot.isPending;

  const confirm = () => {
    if (!pending) return;
    if (pending.kind === "snapshot") {
      snapshot.mutate(node, { onSuccess: report("Snapshot started") });
    } else if (pending.kind === "scrub") {
      repair.mutate(
        { node, repairType: { scrub: pending.command } },
        { onSuccess: report(`Scrub ${pending.command} sent`) }
      );
    } else {
      repair.mutate(
        { node, repairType: pending.repair.type },
        { onSuccess: report(`${pending.repair.title} started`) }
      );
    }
  };

  const title =
    pending?.kind === "snapshot"
      ? "Take a metadata snapshot?"
      : pending?.kind === "scrub"
        ? `${SCRUB.find((s) => s.command === pending.command)?.label} scrub?`
        : pending
          ? `${pending.repair.title}?`
          : "";

  return (
    <SectionCard
      title="Maintenance"
      description={`Runs on ${scopeLabel}. Progress shows under Workers.`}
    >
      {!canWrite ? (
        <p className="mb-3 text-sm text-base-content/60">
          Only administrators can run these.
        </p>
      ) : null}

      <div className="grid gap-4 md:grid-cols-2">
        <div className="rounded-box border border-base-300 p-4">
          <h3 className="font-medium">Metadata snapshot</h3>
          <p className="mt-1 text-sm text-base-content/70">
            Copies each node&apos;s metadata database into its snapshots
            directory, a consistent copy to back up.
          </p>
          {canWrite ? (
            <Button
              size="sm"
              className="mt-3"
              onClick={() => setPending({ kind: "snapshot" })}
            >
              Take snapshot
            </Button>
          ) : null}
        </div>

        <div className="rounded-box border border-base-300 p-4">
          <h3 className="font-medium">Scrub</h3>
          <p className="mt-1 text-sm text-base-content/70">
            Reads every data block on disk and checks it against its hash.
            Garage also runs it on its own about once a month.
          </p>
          {canWrite ? (
            <div className="mt-3 flex flex-wrap gap-2">
              {SCRUB.map((s) => (
                <Button
                  key={s.command}
                  size="sm"
                  onClick={() => setPending({ kind: "scrub", command: s.command })}
                >
                  {s.label}
                </Button>
              ))}
            </div>
          ) : null}
        </div>
      </div>

      <h3 className="mt-6 font-medium">Repairs</h3>
      <ul className="mt-2 divide-y divide-base-300">
        {REPAIRS.map((r) => (
          <li
            key={r.type}
            className="flex flex-col gap-2 py-3 sm:flex-row sm:items-center sm:justify-between"
          >
            <div className="min-w-0">
              <p className="text-sm font-medium">{r.title}</p>
              <p className="text-sm text-base-content/70">{r.description}</p>
              {r.warning ? (
                <p className="text-xs text-warning mt-0.5">{r.warning}</p>
              ) : null}
            </div>
            {canWrite ? (
              <Button
                size="sm"
                className="shrink-0 self-start sm:self-center"
                onClick={() => setPending({ kind: "repair", repair: r })}
              >
                Run
              </Button>
            ) : null}
          </li>
        ))}
      </ul>

      <ConfirmDialog
        isOpen={!!pending}
        title={title}
        confirmLabel="Run"
        color={
          pending?.kind === "repair" && pending.repair.warning
            ? "warning"
            : "primary"
        }
        busy={busy}
        onCancel={() => setPending(null)}
        onConfirm={confirm}
      >
        <p>
          This runs on <strong>{scopeLabel}</strong>. Repairs read the whole
          dataset and can slow the cluster down while they run.
        </p>
        {pending?.kind === "repair" && pending.repair.warning ? (
          <p className="text-warning">{pending.repair.warning}</p>
        ) : null}
      </ConfirmDialog>
    </SectionCard>
  );
};

export default MaintenanceCard;
