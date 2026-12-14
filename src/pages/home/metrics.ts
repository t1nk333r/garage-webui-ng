import { readableBytes } from "@/lib/utils";
import { ClusterMetrics } from "./types";

// One in-memory history point: the poll timestamp plus every curated metric
// value at that poll. This is the chart source — it lives only in browser
// memory for as long as the page is open (the backend is stateless and keeps
// no history of its own), and resets on unmount by design.
export type HistoryEntry = { t: number } & ClusterMetrics;

export const MAX_HISTORY = 30;

// Friendlier labels for the backend's curated metric families (see
// curatedMetrics in backend/router/metrics.go). If that list ever changes,
// an unrecognized key still renders with a mechanically formatted label
// instead of being dropped. The order here is the order the refined panel
// shows them in.
export const METRIC_LABELS: Record<string, string> = {
  api_s3_request_counter: "S3 requests",
  api_s3_error_counter: "S3 errors",
  block_bytes_read: "Block bytes read",
  block_bytes_written: "Block bytes written",
};

export const isBytesMetric = (key: string) => key.startsWith("block_bytes_");

export const formatMetricLabel = (key: string) =>
  METRIC_LABELS[key] ??
  key.replace(/_/g, " ").replace(/^\w/, (c) => c.toUpperCase());

export const formatMetricValue = (key: string, value: number) =>
  isBytesMetric(key) ? readableBytes(value) : value.toLocaleString();

/** Known metrics in METRIC_LABELS order, then any others alphabetically. */
export const orderMetricKeys = (keys: string[]) => {
  const known = Object.keys(METRIC_LABELS);
  return [
    ...known.filter((key) => keys.includes(key)),
    ...keys.filter((key) => !known.includes(key)).sort(),
  ];
};

export type ActivityPoint = { t: number; value: number };

/**
 * What a counter did between consecutive samples. Garage's metrics are
 * running totals, so a chart of the totals is a flat line; the difference
 * per poll shows the activity. A total that went down means Garage
 * restarted and its counters began again, which counts as no activity.
 */
export const counterActivity = (
  history: HistoryEntry[],
  key: string
): ActivityPoint[] =>
  history.slice(1).map((entry, index) => {
    const before = history[index][key];
    const now = entry[key];
    const delta =
      typeof before === "number" && typeof now === "number" ? now - before : 0;
    return { t: entry.t, value: Math.max(0, delta) };
  });
