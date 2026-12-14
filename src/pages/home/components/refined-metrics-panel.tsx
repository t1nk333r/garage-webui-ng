import SectionCard from "@/components/modern/section-card";
import { cn, readableBytes } from "@/lib/utils";
import { useEffect, useId, useState } from "react";
import { Area, AreaChart, ResponsiveContainer, Tooltip, YAxis } from "recharts";
import { useClusterMetrics } from "../hooks";
import {
  ActivityPoint,
  counterActivity,
  formatMetricLabel,
  formatMetricValue,
  HistoryEntry,
  isBytesMetric,
  MAX_HISTORY,
  orderMetricKeys,
} from "../metrics";

// Each metric takes one of the theme's colors; the chart draws in
// currentColor, so the class is all it needs.
const metricTone: Record<string, string> = {
  api_s3_request_counter: "text-primary",
  api_s3_error_counter: "text-error",
  block_bytes_read: "text-info",
  block_bytes_written: "text-success",
};

const formatAmount = (key: string, value: number) =>
  isBytesMetric(key) ? readableBytes(value) : value.toLocaleString();

const formatSpan = (ms: number) => {
  const seconds = Math.round(ms / 1000);
  if (seconds < 90) return `${seconds} s`;
  return `${Math.round(seconds / 60)} min`;
};

/**
 * The refined design's live metrics: one tile per counter with its running
 * total and a chart of what it did between polls. The original panel charts
 * the totals themselves, which stay flat between polls and draw as a dot.
 */
const RefinedMetricsPanel = () => {
  const { data, error, isLoading, dataUpdatedAt } = useClusterMetrics();
  const [history, setHistory] = useState<HistoryEntry[]>([]);

  // Keyed on dataUpdatedAt, not data: TanStack Query hands back the same
  // object when a poll returns unchanged numbers, and an idle poll is a
  // sample too.
  useEffect(() => {
    if (!data || !dataUpdatedAt) return;
    setHistory((prev) => {
      if (prev.length > 0 && prev[prev.length - 1].t === dataUpdatedAt) {
        return prev;
      }
      const next = [...prev, { ...data, t: dataUpdatedAt }];
      return next.length > MAX_HISTORY
        ? next.slice(next.length - MAX_HISTORY)
        : next;
    });
  }, [data, dataUpdatedAt]);

  const keys = orderMetricKeys(Object.keys(data ?? {}));
  const span =
    history.length > 1 ? history[history.length - 1].t - history[0].t : 0;
  const live = error == null && data != null;

  return (
    <SectionCard
      title="Cluster activity"
      description="Garage's counters, sampled every 5 seconds while this page is open"
      bodyClassName="p-0"
      action={
        live ? (
          <span className="mt-0.5 inline-flex shrink-0 items-center gap-1.5 rounded-full border border-base-300 px-2 py-0.5 text-xs font-medium text-base-content/70">
            <span aria-hidden="true" className="size-1.5 rounded-full bg-success" />
            Live
          </span>
        ) : undefined
      }
    >
      {error != null ? (
        <p className="px-5 py-8 text-center text-sm text-base-content/60">
          Metrics unavailable. Set <code>metrics_token</code> in the{" "}
          <code>[admin]</code> section of garage.toml.
        </p>
      ) : isLoading || data == null ? (
        <p className="px-5 py-8 text-center text-sm text-base-content/60">
          Loading…
        </p>
      ) : (
        <ul className="grid grid-cols-1 gap-px overflow-hidden rounded-b-box bg-base-300 sm:grid-cols-2 xl:grid-cols-4">
          {keys.map((key) => (
            <MetricTile
              key={key}
              metricKey={key}
              total={data[key]}
              activity={counterActivity(history, key)}
              span={span}
            />
          ))}
        </ul>
      )}
    </SectionCard>
  );
};

type MetricTileProps = {
  metricKey: string;
  total: number;
  activity: ActivityPoint[];
  span: number;
};

const MetricTile = ({ metricKey, total, activity, span }: MetricTileProps) => {
  const gradientId = useId();
  const recent = activity.reduce((sum, point) => sum + point.value, 0);
  const peak = activity.reduce((max, point) => Math.max(max, point.value), 0);
  const collecting = activity.length === 0;

  return (
    <li className="flex min-w-0 flex-col bg-base-100 px-5 pb-3 pt-4">
      <p className="truncate text-[0.8125rem] font-medium text-base-content/70">
        {formatMetricLabel(metricKey)}
      </p>
      <p
        className="mt-1.5 truncate text-2xl font-semibold tabular-nums tracking-[-0.02em]"
        title={total.toLocaleString()}
      >
        {formatMetricValue(metricKey, total)}
      </p>
      <p className="mt-0.5 truncate text-xs tabular-nums text-base-content/60">
        {collecting
          ? "Collecting samples…"
          : recent > 0
            ? `+${formatAmount(metricKey, recent)} in the last ${formatSpan(span)}`
            : `No change in the last ${formatSpan(span)}`}
      </p>

      {/* The text above carries the numbers, so the drawing is hidden from
          screen readers. */}
      <div
        aria-hidden="true"
        className={cn("relative mt-3 h-12", metricTone[metricKey] ?? "text-secondary")}
      >
        {collecting ? (
          <div className="absolute inset-x-0 bottom-1 border-t border-dashed border-current opacity-40" />
        ) : (
          <ResponsiveContainer width="100%" height="100%">
            <AreaChart data={activity} margin={{ top: 4, right: 0, bottom: 4, left: 0 }}>
              <defs>
                <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="currentColor" stopOpacity={0.35} />
                  <stop offset="100%" stopColor="currentColor" stopOpacity={0} />
                </linearGradient>
              </defs>
              {/* Zero sits on the bottom edge, so an idle counter is a flat
                  line along the floor rather than one in mid-air. */}
              <YAxis hide domain={[0, Math.max(peak, 1)]} />
              <Tooltip
                cursor={{ stroke: "currentColor", strokeOpacity: 0.3 }}
                content={({ active, payload }) =>
                  active && payload?.length ? (
                    <span className="rounded-md border border-base-300 bg-base-100 px-2 py-1 text-xs tabular-nums text-base-content shadow">
                      +{formatAmount(metricKey, Number(payload[0].value))}
                    </span>
                  ) : null
                }
              />
              <Area
                type="monotone"
                dataKey="value"
                stroke="currentColor"
                strokeWidth={1.75}
                fill={`url(#${gradientId})`}
                dot={false}
                activeDot={{ r: 3, strokeWidth: 0, fill: "currentColor" }}
                isAnimationActive={false}
              />
            </AreaChart>
          </ResponsiveContainer>
        )}
      </div>
    </li>
  );
};

export default RefinedMetricsPanel;
