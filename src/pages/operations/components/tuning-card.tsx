import SectionCard from "@/components/modern/section-card";
import Button from "@/components/ui/button";
import Input from "@/components/ui/input";
import { useAuth } from "@/hooks/useAuth";
import { handleError } from "@/lib/utils";
import { useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { Alert } from "react-daisyui";
import { toast } from "sonner";
import { useSetWorkerVariable, useWorkerVariables } from "../hooks";
import { nodeErrors, nodeLabel, SETTABLE_VARIABLES } from "../lib";
import { NodeScope } from "../types";

type Props = {
  node: NodeScope;
  scopeLabel: string;
  hostnames: Record<string, string | undefined>;
};

/**
 * Worker variables: three tuning knobs an administrator may change, and the
 * read-only status values (last scrub, next scrub, and so on) beside them.
 */
const TuningCard = ({ node, scopeLabel, hostnames }: Props) => {
  const { canWrite } = useAuth();
  const queryClient = useQueryClient();
  const { data, error, isLoading } = useWorkerVariables(node);
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const failed = nodeErrors(data, hostnames);

  const nodes = useMemo(() => Object.keys(data?.success ?? {}).sort(), [data]);
  const variables = useMemo(() => {
    const names = new Set<string>();
    for (const vars of Object.values(data?.success ?? {})) {
      Object.keys(vars).forEach((v) => names.add(v));
    }
    return [...names].sort(
      (a, b) =>
        Number(!(a in SETTABLE_VARIABLES)) - Number(!(b in SETTABLE_VARIABLES)) ||
        a.localeCompare(b)
    );
  }, [data]);

  const setVariable = useSetWorkerVariable({
    onSuccess: (res, vars) => {
      const ok = Object.keys(res.success ?? {}).length;
      const fail = nodeErrors(res, hostnames);
      if (ok) toast.success(`${vars.variable} set on ${ok} node${ok === 1 ? "" : "s"}`);
      if (fail) toast.error(fail);
      setDrafts((d) => {
        const next = { ...d };
        delete next[vars.variable];
        return next;
      });
      queryClient.invalidateQueries({ queryKey: ["operations", "variables"] });
    },
    onError: handleError,
  });

  return (
    <SectionCard
      title="Tuning"
      description={`Worker variables. A change applies to ${scopeLabel}.`}
    >
      {error ? <Alert status="error">{error.message}</Alert> : null}
      {failed ? (
        <Alert status="warning" className="mb-3 text-sm">
          Some nodes did not answer: {failed}
        </Alert>
      ) : null}
      {isLoading ? (
        <p className="text-sm text-base-content/60">Loading…</p>
      ) : (
        <div className="w-full overflow-x-auto">
          <table className="table table-sm">
            <thead>
              <tr>
                <th>Variable</th>
                {nodes.map((n) => (
                  <th key={n}>{nodeLabel(n, hostnames)}</th>
                ))}
                {canWrite ? <th>Set to</th> : null}
              </tr>
            </thead>
            <tbody>
              {variables.map((v) => {
                const settable = v in SETTABLE_VARIABLES;
                return (
                  <tr key={v}>
                    <td>
                      <span className="font-mono">{v}</span>
                      {settable ? (
                        <span className="block text-xs text-base-content/60 max-w-xs whitespace-normal">
                          {SETTABLE_VARIABLES[v]}
                        </span>
                      ) : null}
                    </td>
                    {nodes.map((n) => (
                      <td key={n} className="font-mono">
                        {data?.success[n]?.[v] ?? "–"}
                      </td>
                    ))}
                    {canWrite ? (
                      <td>
                        {settable ? (
                          <form
                            className="flex gap-2"
                            onSubmit={(e) => {
                              e.preventDefault();
                              const value = (drafts[v] ?? "").trim();
                              if (!value) return;
                              setVariable.mutate({ node, variable: v, value });
                            }}
                          >
                            <Input
                              size="sm"
                              className="w-20"
                              inputMode="numeric"
                              aria-label={`New value for ${v}`}
                              value={drafts[v] ?? ""}
                              onChange={(e) =>
                                setDrafts((d) => ({ ...d, [v]: e.target.value }))
                              }
                            />
                            <Button
                              size="sm"
                              type="submit"
                              disabled={!drafts[v]?.trim() || setVariable.isPending}
                            >
                              Set
                            </Button>
                          </form>
                        ) : null}
                      </td>
                    ) : null}
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </SectionCard>
  );
};

export default TuningCard;
