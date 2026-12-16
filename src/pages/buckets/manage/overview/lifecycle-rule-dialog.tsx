import { useEffect } from "react";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { Modal } from "react-daisyui";
import Button from "@/components/ui/button";
import FormControl from "@/components/ui/form-control";
import { InputField } from "@/components/ui/input";
import { ToggleField } from "@/components/ui/toggle";
import { LifecycleRule } from "../../types";
import { LifecycleFormSchema, lifecycleFormSchema } from "../schema";
import { formToRule, ruleToForm } from "./lifecycle";

type Props = {
  isOpen: boolean;
  /** The rule being edited, or a blank one when adding. */
  rule: LifecycleRule;
  isNew: boolean;
  /** Names of the other rules, which a name must not repeat. */
  otherIds: string[];
  onCancel: () => void;
  onSubmit: (rule: LifecycleRule) => void;
};

const LifecycleRuleDialog = ({
  isOpen,
  rule,
  isNew,
  otherIds,
  onCancel,
  onSubmit,
}: Props) => {
  const form = useForm<LifecycleFormSchema>({
    resolver: zodResolver(lifecycleFormSchema),
    defaultValues: ruleToForm(rule),
  });
  const expiration = useWatch({ control: form.control, name: "expiration" });
  const abort = useWatch({ control: form.control, name: "abort" });

  useEffect(() => {
    if (isOpen) form.reset(ruleToForm(rule));
  }, [isOpen, rule, form]);

  const submit = form.handleSubmit((values) => {
    const next = formToRule(values);
    if (next.id && otherIds.includes(next.id)) {
      form.setError("id", { message: "Another rule already has this name" });
      return;
    }
    onSubmit(next);
  });

  return (
    <Modal open={isOpen} backdrop className="max-w-xl">
      <form onSubmit={submit} noValidate>
        <Modal.Header className="mb-1">
          {isNew ? "Add rule" : "Edit rule"}
        </Modal.Header>
        <Modal.Body className="flex flex-col gap-2">
          <InputField
            form={form}
            name="id"
            title="Name (optional)"
            aria-label="Name (optional)"
            placeholder="logs-90d"
          />
          <ToggleField form={form} name="enabled" label="Enabled" />

          <p className="mt-2 font-medium">Applies to</p>
          <InputField
            form={form}
            name="prefix"
            title="Names starting with"
            aria-label="Names starting with"
            placeholder="logs/ (empty for the whole bucket)"
          />
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <InputField
              form={form}
              name="minSizeMB"
              title="Larger than (MB)"
            aria-label="Larger than (MB)"
              type="number"
              min={0}
              step="any"
            />
            <InputField
              form={form}
              name="maxSizeMB"
              title="Smaller than (MB)"
            aria-label="Smaller than (MB)"
              type="number"
              min={0}
              step="any"
            />
          </div>

          <p className="mt-2 font-medium">Then</p>
          <FormControl
            form={form}
            name="expiration"
            title="Delete objects"
            render={(field) => (
              <select
                {...field}
                value={String(field.value)}
                aria-label="Delete objects"
                className="select select-bordered"
              >
                <option value="none">Never</option>
                <option value="days">After a number of days</option>
                <option value="date">On a date</option>
              </select>
            )}
          />
          {expiration === "days" && (
            <InputField
              form={form}
              name="expirationDays"
              title="Days after upload"
            aria-label="Days after upload"
              type="number"
              min={1}
            />
          )}
          {expiration === "date" && (
            <InputField
              form={form}
              name="expirationDate"
              title="Delete on"
            aria-label="Delete on"
              type="date"
            />
          )}

          <ToggleField
            form={form}
            name="abort"
            label="Abort unfinished uploads"
          />
          {abort && (
            <InputField
              form={form}
              name="abortDays"
              title="Days after the upload started"
            aria-label="Days after the upload started"
              type="number"
              min={1}
            />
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

export default LifecycleRuleDialog;
