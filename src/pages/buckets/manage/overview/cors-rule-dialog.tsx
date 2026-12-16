import { useEffect } from "react";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { Modal } from "react-daisyui";
import Button from "@/components/ui/button";
import { CheckboxField } from "@/components/ui/checkbox";
import FormControl from "@/components/ui/form-control";
import { InputField } from "@/components/ui/input";
import { CORS_METHODS, CorsRule } from "../../types";
import { CorsFormSchema, corsFormSchema } from "../schema";
import {
  CORS_PRESETS,
  CorsPreset,
  allowsAnySiteToWrite,
  corsFormToRule,
  corsRuleToForm,
  originsOf,
} from "./cors";

type Props = {
  isOpen: boolean;
  /** The rule being edited, or a blank one when adding. */
  rule: CorsRule;
  isNew: boolean;
  onCancel: () => void;
  onSubmit: (rule: CorsRule) => void;
};

const CorsRuleDialog = ({ isOpen, rule, isNew, onCancel, onSubmit }: Props) => {
  const form = useForm<CorsFormSchema>({
    resolver: zodResolver(corsFormSchema),
    defaultValues: corsRuleToForm(rule),
  });
  const origins = useWatch({ control: form.control, name: "origins" });
  const methods = useWatch({ control: form.control, name: "methods" });

  useEffect(() => {
    if (isOpen) form.reset(corsRuleToForm(rule));
  }, [isOpen, rule, form]);

  const applyPreset = (preset: CorsPreset) => {
    if (preset.origins !== null) form.setValue("origins", preset.origins);
    for (const m of CORS_METHODS) {
      form.setValue(`methods.${m}`, preset.methods.includes(m));
    }
    form.setValue("allowedHeaders", preset.allowedHeaders);
    form.setValue("exposeHeaders", preset.exposeHeaders);
    form.setValue("maxAge", preset.maxAge);
    form.clearErrors();
  };

  const submit = form.handleSubmit((values) => {
    onSubmit(corsFormToRule(values, rule.id));
  });

  const warn = allowsAnySiteToWrite(
    originsOf(origins ?? ""),
    CORS_METHODS.filter((m) => methods?.[m])
  );

  return (
    <Modal open={isOpen} backdrop className="max-w-xl">
      <form onSubmit={submit} noValidate>
        <Modal.Header className="mb-1">
          {isNew ? "Add CORS rule" : "Edit CORS rule"}
        </Modal.Header>
        <Modal.Body className="flex flex-col gap-2">
          <div className="flex flex-row flex-wrap items-center gap-2">
            <span className="text-sm text-base-content/60">Start from</span>
            {CORS_PRESETS.map((preset) => (
              <Button
                key={preset.name}
                type="button"
                size="sm"
                color="ghost"
                className="border border-base-300"
                onClick={() => applyPreset(preset)}
              >
                {preset.name}
              </Button>
            ))}
          </div>

          <FormControl
            form={form}
            name="origins"
            title="Allowed origins (one per line)"
            render={(field) => (
              <textarea
                {...field}
                value={String(field.value)}
                aria-label="Allowed origins (one per line)"
                className="textarea textarea-bordered font-mono"
                rows={3}
                placeholder="https://app.example.com"
              />
            )}
          />

          <div className="form-control">
            <label className="label label-text">Allowed methods</label>
            <div className="flex flex-row flex-wrap gap-x-4">
              {CORS_METHODS.map((m) => (
                <CheckboxField
                  key={m}
                  form={form}
                  name={`methods.${m}`}
                  label={m}
                />
              ))}
            </div>
            {form.formState.errors.methods?.message ? (
              <label className="label label-text text-error">
                {form.formState.errors.methods.message}
              </label>
            ) : null}
          </div>

          <FormControl
            form={form}
            name="allowedHeaders"
            title="Allowed headers (one per line)"
            render={(field) => (
              <textarea
                {...field}
                value={String(field.value)}
                aria-label="Allowed headers (one per line)"
                className="textarea textarea-bordered font-mono"
                rows={2}
              />
            )}
          />
          <FormControl
            form={form}
            name="exposeHeaders"
            title="Headers the page may read (one per line)"
            render={(field) => (
              <textarea
                {...field}
                value={String(field.value)}
                aria-label="Headers the page may read (one per line)"
                className="textarea textarea-bordered font-mono"
                rows={2}
              />
            )}
          />
          <InputField
            form={form}
            name="maxAge"
            title="Cache the answer for (seconds)"
            aria-label="Cache the answer for (seconds)"
            type="number"
            min={0}
            placeholder="Optional"
          />

          {warn && (
            <div role="alert" className="alert alert-warning text-sm">
              Any website can send these requests. They still need valid
              credentials or a presigned URL, but consider listing your
              app&apos;s origin instead.
            </div>
          )}
        </Modal.Body>
        <Modal.Actions>
          <Button type="button" color="ghost" onClick={onCancel}>
            Cancel
          </Button>
          <Button type="submit" color="primary">
            {isNew ? "Add rule" : "Save rule"}
          </Button>
        </Modal.Actions>
      </form>
    </Modal>
  );
};

export default CorsRuleDialog;
