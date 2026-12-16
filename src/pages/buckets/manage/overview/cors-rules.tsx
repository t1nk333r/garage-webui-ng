import { useState } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { Card } from "react-daisyui";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import Button from "@/components/ui/button";
import { useAuth } from "@/hooks/useAuth";
import { handleError } from "@/lib/utils";
import { CorsRule, CorsStatus } from "../../types";
import { useBucketContext } from "../context";
import { useCors, useUpdateCors } from "../hooks";
import { corsRulesSchema } from "../schema";
import CorsRuleDialog from "./cors-rule-dialog";
import { emptyCorsRule } from "./cors";

/** The rule form is open on this rule; `index` is null for a new one. */
type Editor = { index: number | null; rule: CorsRule };

/**
 * CORS rules: which other sites may use this bucket from the browser. They are
 * for web apps that upload with a presigned URL or fetch objects directly; the
 * console never needs one, because its own requests go through its server.
 * Every save replaces the whole set (that is how S3 stores it).
 */
const CorsRulesSection = () => {
  const { canWrite } = useAuth();
  const { browseName } = useBucketContext();
  const queryClient = useQueryClient();
  const query = useCors(browseName);

  const [editor, setEditor] = useState<Editor | null>(null);
  // The form's last values, kept so a refused save can reopen it.
  const [draft, setDraft] = useState<Editor | null>(null);

  const update = useUpdateCors(browseName, {
    onSuccess: ({ rules }) => {
      queryClient.setQueryData<CorsStatus>(["cors", browseName], {
        available: true,
        reason: "",
        rules,
      });
      setDraft(null);
      toast.success("CORS rules saved");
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

  const save = (next: CorsRule[]) => {
    const parsed = corsRulesSchema.safeParse(next);
    if (!parsed.success) {
      toast.error(parsed.error.issues[0]?.message ?? "These rules are not valid");
      setEditor(draft);
      return;
    }
    update.mutate(next);
  };

  const onSubmitRule = (rule: CorsRule) => {
    if (!editor) return;
    const next = [...rules];
    if (editor.index === null) next.push(rule);
    else next[editor.index] = rule;
    setDraft({ index: editor.index, rule });
    setEditor(null);
    save(next);
  };

  // A removal does not come from the rule form, so a refused save must not
  // reopen an older form left in `draft`.
  const onRemove = (index: number) => {
    setDraft(null);
    save(rules.filter((_, i) => i !== index));
  };

  const body = () => {
    if (query.error) {
      return (
        <p className="text-sm text-error">
          Cannot read the CORS rules: {query.error.message}
        </p>
      );
    }
    if (!status?.available) {
      return (
        <p className="text-sm">
          {status?.reason || "CORS rules are not available for this bucket."}{" "}
          <Link className="link" to="?tab=permissions">
            Open Permissions
          </Link>
        </p>
      );
    }
    if (rules.length === 0) {
      return <p className="text-sm text-base-content/60">No CORS rules.</p>;
    }
    return (
      <div className="overflow-x-auto">
        <table className="table">
          <thead>
            <tr>
              <th>Origins</th>
              <th>Methods</th>
              {canWrite && <th className="w-24" />}
            </tr>
          </thead>
          <tbody>
            {rules.map((rule, i) => (
              <tr key={`${rule.id}-${i}`}>
                <td>
                  {rule.allowedOrigins.map((origin) => (
                    <div key={origin} className="font-mono text-sm break-all">
                      {origin}
                    </div>
                  ))}
                </td>
                <td>
                  <div className="flex flex-row flex-wrap gap-1">
                    {rule.allowedMethods.map((m) => (
                      <span key={m} className="badge badge-ghost">
                        {m}
                      </span>
                    ))}
                  </div>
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
        <Card.Title className="flex-1">CORS</Card.Title>
        {canWrite && status?.available && (
          <Button
            size="sm"
            color="primary"
            icon={Plus}
            onClick={() => setEditor({ index: null, rule: emptyCorsRule() })}
          >
            Add rule
          </Button>
        )}
      </div>
      <p className="text-sm text-base-content/60">
        Lets web pages on other sites read or upload to this bucket from the
        browser. The console itself doesn&apos;t need this.
      </p>

      {body()}

      <CorsRuleDialog
        isOpen={editor !== null}
        rule={editor?.rule ?? emptyCorsRule()}
        isNew={editor?.index === null}
        onCancel={() => setEditor(null)}
        onSubmit={onSubmitRule}
      />
    </Card>
  );
};

export default CorsRulesSection;
