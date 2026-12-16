import Button from "@/components/ui/button";
import { CheckboxField } from "@/components/ui/checkbox";
import { InputField } from "@/components/ui/input";
import { useAuth } from "@/hooks/useAuth";
import { dayjs, handleError } from "@/lib/utils";
import { zodResolver } from "@hookform/resolvers/zod";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo } from "react";
import { Alert, Badge, Modal } from "react-daisyui";
import { useForm, useWatch } from "react-hook-form";
import { Link } from "react-router-dom";
import { toast } from "sonner";
import { useKeyInfo, useUpdateKey } from "../hooks";
import {
  editKeyDefaults,
  editKeySchema,
  EditKeySchema,
  toUpdateKeyBody,
} from "../schema";
import { keyDialog } from "../stores";
import { KeyBucket, KeyInfo } from "../types";

/**
 * A key's details: name, expiry, whether it may create buckets, and the
 * buckets it can reach. Administrators edit the first three; a viewer sees
 * them read-only.
 */
const KeyDialog = () => {
  const { isOpen, data, dialogRef } = keyDialog.use();
  const id = isOpen ? data?.id : null;
  const { data: key, isLoading, error } = useKeyInfo(id);

  return (
    <Modal ref={dialogRef} backdrop open={isOpen}>
      <Modal.Header className="mb-1">
        {key ? key.name : "Access key"}
      </Modal.Header>
      {key && id ? (
        <KeyForm key={id} keyInfo={key} />
      ) : (
        <>
          <Modal.Body>
            {isLoading ? (
              <p className="text-base-content/60">Loading…</p>
            ) : error ? (
              <Alert status="error">{error.message}</Alert>
            ) : null}
          </Modal.Body>
          <Modal.Actions>
            <Button onClick={keyDialog.close}>Close</Button>
          </Modal.Actions>
        </>
      )}
    </Modal>
  );
};

const KeyForm = ({ keyInfo }: { keyInfo: KeyInfo }) => {
  const { canWrite } = useAuth();
  const queryClient = useQueryClient();
  const schema = useMemo(() => editKeySchema(keyInfo.name), [keyInfo.name]);
  const form = useForm<EditKeySchema>({
    resolver: zodResolver(schema),
    defaultValues: editKeyDefaults(keyInfo),
  });
  const neverExpires = useWatch({ control: form.control, name: "neverExpires" });

  useEffect(() => {
    form.reset(editKeyDefaults(keyInfo));
  }, [keyInfo, form]);

  const updateKey = useUpdateKey(keyInfo.accessKeyId, {
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["keys"] });
      queryClient.invalidateQueries({ queryKey: ["key", keyInfo.accessKeyId] });
      toast.success("Key updated");
      keyDialog.close();
    },
    onError: handleError,
  });

  const onSubmit = form.handleSubmit((values) => {
    const body = toUpdateKeyBody(keyInfo, values);
    if (!body) {
      keyDialog.close();
      return;
    }
    updateKey.mutate(body);
  });

  const readOnly = !canWrite;

  return (
    <>
      <Modal.Body>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
          <dt className="text-base-content/60">Key ID</dt>
          <dd className="font-mono truncate" title={keyInfo.accessKeyId}>
            {keyInfo.accessKeyId}
          </dd>
          <dt className="text-base-content/60">Created</dt>
          <dd>
            {keyInfo.created
              ? dayjs(keyInfo.created).format("YYYY-MM-DD HH:mm")
              : "Unknown"}
          </dd>
        </dl>

        {keyInfo.expired ? (
          <Alert status="warning" className="mt-3 text-sm">
            This key has expired. Garage refuses every request signed with it
            until you set a later expiry or remove the expiry.
          </Alert>
        ) : null}

        <form onSubmit={onSubmit} className="mt-3">
          <InputField
            form={form}
            name="name"
            title="Name"
            disabled={readOnly}
          />

          <CheckboxField
            form={form}
            name="neverExpires"
            label="Never expires"
            className="mt-2"
            disabled={readOnly}
          />
          {!neverExpires ? (
            <InputField
              form={form}
              name="expiration"
              title="Expires at (your time zone)"
              type="datetime-local"
              disabled={readOnly}
            />
          ) : null}

          <CheckboxField
            form={form}
            name="createBucket"
            label="Can create buckets"
            className="mt-2"
            disabled={readOnly}
          />
        </form>

        <KeyBuckets buckets={keyInfo.buckets ?? []} />
      </Modal.Body>

      <Modal.Actions>
        <Button onClick={keyDialog.close}>{readOnly ? "Close" : "Cancel"}</Button>
        {!readOnly ? (
          <Button
            color="primary"
            disabled={updateKey.isPending}
            onClick={onSubmit}
          >
            Save
          </Button>
        ) : null}
      </Modal.Actions>
    </>
  );
};

const KeyBuckets = ({ buckets }: { buckets: KeyBucket[] }) => (
  <section className="mt-4">
    <h3 className="text-sm font-medium">Buckets</h3>
    {buckets.length === 0 ? (
      <p className="text-sm text-base-content/60 mt-1">
        This key has no access to any bucket. Grant it from a bucket&apos;s
        Permissions tab.
      </p>
    ) : (
      <ul className="mt-1 divide-y divide-base-300 text-sm">
        {buckets.map((bucket) => (
          <li
            key={bucket.id}
            className="flex flex-wrap items-center justify-between gap-2 py-1.5"
          >
            <Link
              to={`/buckets/${bucket.id}`}
              onClick={keyDialog.close}
              className="link link-hover truncate"
            >
              {bucket.globalAliases[0] ??
                bucket.localAliases[0] ??
                bucket.id.slice(0, 16)}
            </Link>
            <span className="flex gap-1">
              {(["read", "write", "owner"] as const)
                .filter((p) => bucket.permissions[p])
                .map((p) => (
                  <Badge key={p} size="sm" color="primary">
                    {p}
                  </Badge>
                ))}
            </span>
          </li>
        ))}
      </ul>
    )}
  </section>
);

export default KeyDialog;
