import { useState } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { Card } from "react-daisyui";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import Button from "@/components/ui/button";
import Toggle from "@/components/ui/toggle";
import { useAuth } from "@/hooks/useAuth";
import { handleError } from "@/lib/utils";
import { LifecycleRule, LifecycleStatus } from "../../types";
import { useBucketContext } from "../context";
import { useLifecycle, useUpdateLifecycle } from "../hooks";
import { lifecycleRulesSchema } from "../schema";
import LifecycleConfirm from "./lifecycle-confirm";
import LifecycleRuleDialog from "./lifecycle-rule-dialog";
import {
  describeActions,
  describeScope,
  emptyRule,
  newDeletingRules,
} from "./lifecycle";

/** The rule form is open on this rule; `index` is null for a new one. */
type Editor = { index: number | null; rule: LifecycleRule };

/**
 * Lifecycle rules: delete objects after N days or on a date, and abort
 * unfinished multipart uploads. Garage runs them once a day and keeps no
 * versions, so a rule that deletes is confirmed before it is saved. Every save
 * replaces the whole set (that is how S3 stores it).
 */
const LifecycleRulesSection = () => {
  const { canWrite } = useAuth();
  const { browseName } = useBucketContext();
  const queryClient = useQueryClient();
  const query = useLifecycle(browseName);

  const [editor, setEditor] = useState<Editor | null>(null);
  // The form's last values, kept so a refused or declined save can reopen it.
  const [draft, setDraft] = useState<Editor | null>(null);
  const [confirm, setConfirm] = useState<LifecycleRule[] | null>(null);

  const update = useUpdateLifecycle(browseName, {
    onSuccess: ({ rules }) => {
      queryClient.setQueryData<LifecycleStatus>(["lifecycle", browseName], {
        available: true,
        reason: "",
        rules,
      });
      setDraft(null);
      toast.success("Lifecycle rules saved");
    },
    onError: (err) => {
      handleError(err);
      setEditor(draft);
    },
  });

  const status = query.data;
  const rules = status?.rules ?? [];

  if (query.isLoading) {
    return null;
  }

  const save = (next: LifecycleRule[]) => {
    const parsed = lifecycleRulesSchema.safeParse(next);
    if (!parsed.success) {
      toast.error(parsed.error.issues[0]?.message ?? "These rules are not valid");
      setEditor(draft);
      return;
    }
    if (newDeletingRules(next, rules).length > 0) {
      setConfirm(next);
      return;
    }
    update.mutate(next);
  };

  const onSubmitRule = (rule: LifecycleRule) => {
    if (!editor) return;
    const next = [...rules];
    if (editor.index === null) next.push(rule);
    else next[editor.index] = rule;
    setDraft({ index: editor.index, rule });
    setEditor(null);
    save(next);
  };

  // Neither comes from the rule form, so a refused save must not reopen an
  // older form left in `draft`.
  const onToggle = (index: number) => {
    setDraft(null);
    save(rules.map((r, i) => (i === index ? { ...r, enabled: !r.enabled } : r)));
  };

  const onRemove = (index: number) => {
    setDraft(null);
    save(rules.filter((_, i) => i !== index));
  };

  const body = () => {
    if (query.error) {
      return (
        <p className="text-sm text-error">
          Cannot read the lifecycle rules: {query.error.message}
        </p>
      );
    }
    if (!status?.available) {
      return (
        <p className="text-sm">
          {status?.reason || "Lifecycle rules are not available for this bucket."}{" "}
          <Link className="link" to="?tab=permissions">
            Open Permissions
          </Link>
        </p>
      );
    }
    if (rules.length === 0) {
      return <p className="text-sm text-base-content/60">No lifecycle rules.</p>;
    }
    return (
      <div className="overflow-x-auto">
        <table className="table">
          <thead>
            <tr>
              <th>Rule</th>
              <th>Status</th>
              <th>Applies to</th>
              <th>Then</th>
              {canWrite && <th className="w-24" />}
            </tr>
          </thead>
          <tbody>
            {rules.map((rule, i) => (
              <tr key={`${rule.id}-${i}`}>
                <td className="font-medium">{rule.id}</td>
                <td>
                  {canWrite ? (
                    <Toggle
                      size="sm"
                      color={rule.enabled ? "primary" : undefined}
                      checked={rule.enabled}
                      disabled={update.isPending}
                      onChange={() => onToggle(i)}
                      aria-label={`Enable ${rule.id}`}
                      label={rule.enabled ? "Enabled" : "Disabled"}
                    />
                  ) : (
                    <span
                      className={`badge ${rule.enabled ? "badge-primary" : "badge-ghost"}`}
                    >
                      {rule.enabled ? "Enabled" : "Disabled"}
                    </span>
                  )}
                </td>
                <td>{describeScope(rule)}</td>
                <td>
                  {describeActions(rule).map((line) => (
                    <div key={line}>{line}</div>
                  ))}
                </td>
                {canWrite && (
                  <td className="whitespace-nowrap text-right">
                    <Button
                      size="sm"
                      color="ghost"
                      icon={Pencil}
                      aria-label={`Edit ${rule.id}`}
                      disabled={update.isPending}
                      onClick={() => setEditor({ index: i, rule })}
                    />
                    <Button
                      size="sm"
                      color="ghost"
                      icon={Trash2}
                      aria-label={`Remove ${rule.id}`}
                      disabled={update.isPending}
                      onClick={() => onRemove(i)}
                    />
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  };

  return (
    <Card className="card-body gap-2">
      <div className="flex flex-row items-center gap-2">
        <Card.Title className="flex-1">Lifecycle rules</Card.Title>
        {canWrite && status?.available && (
          <Button
            size="sm"
            color="primary"
            icon={Plus}
            onClick={() => setEditor({ index: null, rule: emptyRule() })}
          >
            Add rule
          </Button>
        )}
      </div>
      <p className="text-sm text-base-content/60">
        Garage runs these rules once a day at midnight. Deleted objects cannot be
        recovered.
      </p>

      {body()}

      <LifecycleRuleDialog
        isOpen={editor !== null}
        rule={editor?.rule ?? emptyRule()}
        isNew={editor?.index === null}
        otherIds={rules
          .filter((_, i) => i !== editor?.index)
          .map((r) => r.id)}
        onCancel={() => setEditor(null)}
        onSubmit={onSubmitRule}
      />
      <LifecycleConfirm
        isOpen={confirm !== null}
        rules={newDeletingRules(confirm ?? [], rules)}
        onCancel={() => {
          setConfirm(null);
          setEditor(draft);
        }}
        onConfirm={() => {
          if (confirm) update.mutate(confirm);
          setConfirm(null);
        }}
      />
    </Card>
  );
};

export default LifecycleRulesSection;
