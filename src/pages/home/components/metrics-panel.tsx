import { useEffect, useState } from "react";
import { Card, Loading } from "react-daisyui";
import {
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import { cn } from "@/lib/utils";
import { useClusterMetrics } from "../hooks";
import {
  formatMetricLabel,
  formatMetricValue,
  HistoryEntry,
  MAX_HISTORY,
} from "../metrics";

const MetricsPanel = ({ className }: { className?: string }) => {
  const { data, error, isLoading } = useClusterMetrics();
  const [history, setHistory] = useState<HistoryEntry[]>([]);

  useEffect(() => {
    if (!data) return;

    setHistory((prev) => {
      const next = [...prev, { t: Date.now(), ...data }];
      return next.length > MAX_HISTORY
        ? next.slice(next.length - MAX_HISTORY)
        : next;
    });
  }, [data]);

  const metricKeys = Object.keys(data ?? {});

  return (
    <Card className={cn("card-body mt-4 md:mt-8", className)}>
      <Card.Title>Cluster metrics (live)</Card.Title>

      {error != null && (
        <p className="text-sm text-base-content/60">
          Metrics unavailable. Set <code>metrics_token</code> in the{" "}
          <code>[admin]</code> section of garage.toml.
        </p>
      )}

      {error == null && isLoading && (
        <div className="py-4 flex justify-center">
          <Loading size="sm" />
        </div>
      )}

      {error == null && !isLoading && data != null && (
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4 md:gap-6 mt-2">
          {metricKeys.map((key) => (
            <div key={key} className="bg-base-100 rounded-box p-4">
              <p className="text-sm truncate">{formatMetricLabel(key)}</p>
              <p className="text-2xl font-bold mt-1 truncate">
                {formatMetricValue(key, data[key])}
              </p>

              <div className="h-12 mt-2 text-primary">
                <ResponsiveContainer width="100%" height="100%">
                  <LineChart data={history}>
                    <XAxis dataKey="t" hide />
                    <YAxis hide domain={["auto", "auto"]} />
                    <Tooltip />
                    <Line
                      type="monotone"
                      dataKey={key}
                      stroke="currentColor"
                      strokeWidth={2}
                      dot={false}
                      isAnimationActive={false}
                    />
                  </LineChart>
                </ResponsiveContainer>
              </div>
            </div>
          ))}
        </div>
      )}
    </Card>
  );
};

export default MetricsPanel;
