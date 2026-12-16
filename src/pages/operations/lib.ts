import { MultiNode, Worker, WorkerState } from "./types";

/** A short label for a node: its hostname, else the start of its ID. */
export const nodeLabel = (
  id: string,
  hostnames: Record<string, string | undefined>
) => hostnames[id] || id.slice(0, 16);

/** Flattens a per-node answer into rows tagged with their node ID. */
export const perNodeRows = <T>(res: MultiNode<T[]> | undefined) =>
  Object.entries(res?.success ?? {}).flatMap(([node, items]) =>
    (items ?? []).map((item) => ({ node, item }))
  );

/**
 * The nodes that failed, as one line for a toast, or null when none did.
 * Garage answers 200 even when some nodes fail, so this must be checked.
 */
export const nodeErrors = (
  res: MultiNode<unknown> | undefined,
  hostnames: Record<string, string | undefined>
) => {
  const errors = Object.entries(res?.error ?? {});
  if (!errors.length) return null;
  return errors
    .map(([node, message]) => `${nodeLabel(node, hostnames)}: ${message}`)
    .join("; ");
};

export const workerStateLabel = (state: WorkerState) =>
  typeof state === "string"
    ? state
    : state.throttled.durationSecs < 0.1
      ? "throttled"
      : `throttled ${Math.round(state.throttled.durationSecs * 10) / 10}s`;

/** Busy workers first, then the ones with errors, then by name. */
export const compareWorkers = (a: Worker, b: Worker) => {
  const rank = (w: Worker) =>
    w.state === "busy" || typeof w.state === "object"
      ? 0
      : w.consecutiveErrors > 0
        ? 1
        : 2;
  return rank(a) - rank(b) || a.name.localeCompare(b.name);
};

/** "3 s", "4 min", "2 h", "5 d". */
export const formatSecs = (secs: number) => {
  if (secs < 60) return `${secs} s`;
  if (secs < 3600) return `${Math.round(secs / 60)} min`;
  if (secs < 86400) return `${Math.round(secs / 3600)} h`;
  return `${Math.round(secs / 86400)} d`;
};

/** Groups block hashes by the node that reported them. */
export const hashesByNode = (rows: { node: string; hash: string }[]) => {
  const map = new Map<string, string[]>();
  for (const { node, hash } of rows) {
    map.set(node, [...(map.get(node) ?? []), hash]);
  }
  return map;
};

/**
 * Purge acts on the whole cluster: one node deletes the objects that use a
 * block and the deletion spreads. So each block goes to one node only, the
 * first that reported it, however many nodes list it as an error.
 */
export const purgePlan = (rows: { node: string; hash: string }[]) => {
  const seen = new Set<string>();
  return hashesByNode(
    rows.filter(({ hash }) => (seen.has(hash) ? false : seen.add(hash)))
  );
};

/**
 * Node labels for a set of nodes: the hostname, with the start of the ID added
 * when two nodes share a hostname (several nodes on one machine, or
 * containers that all call themselves the same thing).
 */
export const nodeLabels = (nodes: { id: string; hostname?: string | null }[]) => {
  const counts = new Map<string, number>();
  for (const n of nodes) {
    if (n.hostname) counts.set(n.hostname, (counts.get(n.hostname) ?? 0) + 1);
  }
  return Object.fromEntries(
    nodes.map((n) => [
      n.id,
      n.hostname
        ? (counts.get(n.hostname) ?? 0) > 1
          ? `${n.hostname} (${n.id.slice(0, 8)})`
          : n.hostname
        : undefined,
    ])
  ) as Record<string, string | undefined>;
};

/** Worker variables an administrator may change; the rest are status. */
export const SETTABLE_VARIABLES: Record<string, string> = {
  "resync-worker-count":
    "How many workers resync missing blocks in parallel (1 to 8).",
  "resync-tranquility":
    "How long resync rests between blocks, as a multiple of the time the last one took. Higher is gentler on the disks.",
  "scrub-tranquility":
    "The same for scrub, which reads every block to check it.",
};
