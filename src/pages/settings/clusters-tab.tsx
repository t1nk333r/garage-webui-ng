import Button from "@/components/ui/button";
import { useAuth } from "@/hooks/useAuth";
import { useDisclosure } from "@/hooks/useDisclosure";
import { cn, dayjs, handleError } from "@/lib/utils";
import { zodResolver } from "@hookform/resolvers/zod";
import {
  CircleAlert,
  CircleCheck,
  CircleX,
  Eye,
  EyeOff,
  LoaderCircle,
  Pencil,
  Plus,
  Trash,
} from "lucide-react";
import { useEffect, useId, useState } from "react";
import { Badge, Card, Modal, Table } from "react-daisyui";
import { useForm, useWatch } from "react-hook-form";
import { toast } from "sonner";
import {
  ClusterPayload,
  useClusterStatus,
  useCreateCluster,
  useDeleteCluster,
  useManagedClusters,
  useTestCluster,
  useUpdateCluster,
} from "./clusters-hooks";
import {
  ClusterForm,
  clusterFormSchema,
  describeProbe,
  ManagedCluster,
  probeOk,
  ProbeResult,
  slugify,
  strayTokenCharacters,
  suggestS3Url,
} from "./clusters-schema";

const sourceLabel: Record<ManagedCluster["source"], string> = {
  primary: "Main",
  file: "Config file",
  settings: "Added here",
};

const sourceHint: Record<ManagedCluster["source"], string> = {
  primary: "Set by garage.toml and the environment; change it there.",
  file: "Defined in CLUSTERS_FILE; change it there.",
  settings: "Added in Settings.",
};

const ProbeLines = ({ probe }: { probe: ProbeResult }) => (
  <ul className="space-y-1 text-sm" aria-live="polite">
    {describeProbe(probe).map((line) => (
      <li key={line.text} className="flex items-start gap-2">
        {line.ok ? (
          <CircleCheck size={16} className="mt-0.5 shrink-0 text-success" aria-label="Passed" />
        ) : (
          <CircleX size={16} className="mt-0.5 shrink-0 text-error" aria-label="Failed" />
        )}
        <span>{line.text}</span>
      </li>
    ))}
  </ul>
);

const StatusCell = ({ cluster }: { cluster: ManagedCluster }) => {
  const { data, isLoading, error } = useClusterStatus(cluster.id, !cluster.problem);

  if (cluster.problem) {
    return (
      <Badge color="warning" className="h-auto whitespace-normal py-0.5 text-left" title={cluster.problem}>
        Not loaded
      </Badge>
    );
  }
  if (isLoading) {
    return <LoaderCircle size={16} className="animate-spin opacity-60" aria-label="Checking" />;
  }
  if (error || !data) {
    return <Badge color="ghost">Unknown</Badge>;
  }
  const ok = probeOk(data);
  return (
    <span
      className="inline-flex items-center gap-1.5 whitespace-nowrap"
      title={describeProbe(data)
        .map((l) => l.text)
        .join("\n")}
    >
      <span className={cn("size-2 rounded-full", ok ? "bg-success" : "bg-error")} aria-hidden="true" />
      {ok ? `Online${data.garageVersion ? ` · ${data.garageVersion}` : ""}` : "Unreachable"}
    </span>
  );
};

const emptyForm: ClusterForm = {
  name: "",
  id: "",
  adminUrl: "",
  adminToken: "",
  s3Url: "",
  s3Region: "",
  s3PublicUrl: "",
  webPublicUrl: "",
};

const formOf = (c: ManagedCluster): ClusterForm => ({
  name: c.name,
  id: c.id,
  adminUrl: c.adminUrl,
  adminToken: "",
  s3Url: c.s3Url,
  s3Region: c.s3Region === "garage" ? "" : c.s3Region,
  s3PublicUrl: c.s3PublicUrl,
  webPublicUrl: c.webPublicUrl,
});

type DialogProps = {
  /** The cluster being edited; undefined when adding. */
  editing?: ManagedCluster;
  onDone: () => void;
};

/**
 * Add or edit one cluster. Save stays off until Test connection has passed
 * for exactly the values on screen; the server probes again on save anyway,
 * so this only saves a round trip that would fail.
 */
const ClusterDialogBody = ({ editing, onDone }: DialogProps) => {
  const ids = useId();
  const field = (name: string) => `${ids}-${name}`;
  const [showToken, setShowToken] = useState(false);
  const [idTouched, setIdTouched] = useState(!!editing);
  const [s3Touched, setS3Touched] = useState(!!editing);
  const [advanced, setAdvanced] = useState(
    !!editing && !!(editing.s3PublicUrl || editing.webPublicUrl || (editing.s3Region && editing.s3Region !== "garage"))
  );
  const [tested, setTested] = useState<{ key: string; probe: ProbeResult } | null>(null);

  const form = useForm<ClusterForm>({
    resolver: zodResolver(clusterFormSchema),
    defaultValues: editing ? formOf(editing) : emptyForm,
  });
  const { register, setValue, setError, formState, control } = form;
  const values = useWatch({ control });

  // The ID follows the name until it is edited by hand; the S3 URL follows
  // the admin URL the same way.
  useEffect(() => {
    if (!idTouched) setValue("id", slugify(values.name ?? ""));
  }, [values.name, idTouched, setValue]);
  useEffect(() => {
    if (!s3Touched) setValue("s3Url", suggestS3Url(values.adminUrl ?? ""));
  }, [values.adminUrl, s3Touched, setValue]);

  const payload = (v: Partial<ClusterForm>): ClusterPayload => ({
    id: editing?.id ?? v.id,
    name: v.name,
    adminUrl: v.adminUrl?.trim(),
    adminToken: v.adminToken?.trim(),
    s3Url: v.s3Url?.trim(),
    s3Region: v.s3Region?.trim(),
    s3PublicUrl: v.s3PublicUrl?.trim(),
    webPublicUrl: v.webPublicUrl?.trim(),
  });
  // What a passing test vouches for: the connection fields only.
  const testKey = JSON.stringify([
    values.adminUrl?.trim(),
    values.adminToken?.trim(),
    values.s3Url?.trim(),
  ]);
  const passed = tested?.key === testKey && probeOk(tested.probe);

  const test = useTestCluster({
    onSuccess: (probe, vars) =>
      setTested({ key: JSON.stringify([vars.adminUrl, vars.adminToken ?? "", vars.s3Url]), probe }),
    onError: handleError,
  });
  const create = useCreateCluster({
    onSuccess: (c) => {
      toast.success(`${c.name} added. Pick it in the cluster switcher.`);
      onDone();
    },
    onError: handleError,
  });
  const update = useUpdateCluster({
    onSuccess: (c) => {
      toast.success(`${c.name} saved`);
      onDone();
    },
    onError: handleError,
  });

  const needsToken = !editing || !!editing.problem;
  const requireToken = (v: ClusterForm) => {
    if (needsToken && !v.adminToken.trim()) {
      setError("adminToken", { message: "Paste the cluster's admin token" });
      return false;
    }
    return true;
  };

  const onTest = form.handleSubmit((v) => {
    if (!requireToken(v)) return;
    const body = payload(v);
    test.mutate({
      // When editing without a new token, the server tests with the stored one.
      id: editing && !body.adminToken ? editing.id : undefined,
      adminUrl: body.adminUrl,
      adminToken: body.adminToken ?? "",
      s3Url: body.s3Url,
    });
  });

  const onSave = form.handleSubmit((v) => {
    if (!requireToken(v)) return;
    const body = payload(v);
    if (editing) update.mutate({ ...body, id: editing.id });
    else create.mutate(body);
  });

  const stray = strayTokenCharacters(values.adminToken ?? "");
  const saving = create.isPending || update.isPending;
  const err = (name: keyof ClusterForm) => formState.errors[name]?.message;

  const input = (name: keyof ClusterForm, label: string, opts: { hint?: string; placeholder?: string; type?: string; onInput?: () => void; disabled?: boolean } = {}) => (
    <div className="form-control">
      <label className="label label-text" htmlFor={field(name)}>
        {label}
      </label>
      <input
        id={field(name)}
        type={opts.type ?? "text"}
        className={cn("input input-bordered w-full", err(name) && "input-error")}
        placeholder={opts.placeholder}
        disabled={opts.disabled}
        autoComplete="off"
        spellCheck={false}
        aria-invalid={!!err(name)}
        aria-describedby={err(name) || opts.hint ? `${field(name)}-note` : undefined}
        {...register(name, { onChange: opts.onInput })}
      />
      {err(name) ? (
        <p id={`${field(name)}-note`} className="label-text-alt mt-1 text-error">
          {err(name)}
        </p>
      ) : opts.hint ? (
        <p id={`${field(name)}-note`} className="label-text-alt mt-1 text-base-content/60">
          {opts.hint}
        </p>
      ) : null}
    </div>
  );

  return (
    <>
      <Modal.Header className="mb-1">{editing ? `Edit ${editing.name}` : "Add a cluster"}</Modal.Header>
      <Modal.Body>
        {!editing ? (
          <p className="text-sm text-base-content/60">
            This server must reach the cluster's admin API (port 3903) and S3 API (port 3900). The token is{" "}
            <code>admin_token</code> in that cluster's <code>garage.toml</code>.
          </p>
        ) : null}
        <form onSubmit={onSave} className="mt-2 space-y-1" noValidate>
          {input("name", "Name", { placeholder: "Offsite" })}
          {input("id", "ID", {
            hint: editing ? "The ID cannot change." : "Used in addresses. Filled in from the name.",
            disabled: !!editing,
            onInput: () => setIdTouched(true),
          })}
          {input("adminUrl", "Admin API URL", { placeholder: "http://10.0.0.9:3903" })}

          <div className="form-control">
            <label className="label label-text" htmlFor={field("adminToken")}>
              Admin token
            </label>
            <div className="relative">
              <input
                id={field("adminToken")}
                type={showToken ? "text" : "password"}
                className={cn("input input-bordered w-full pr-11 font-mono", err("adminToken") && "input-error")}
                placeholder={needsToken ? "" : "Leave empty to keep the saved token"}
                autoComplete="off"
                spellCheck={false}
                aria-invalid={!!err("adminToken")}
                aria-describedby={`${field("adminToken")}-note`}
                {...register("adminToken")}
              />
              <button
                type="button"
                className="btn btn-ghost btn-sm btn-square absolute right-1.5 top-1/2 -translate-y-1/2"
                aria-label={showToken ? "Hide token" : "Show token"}
                aria-pressed={showToken}
                onClick={() => setShowToken((s) => !s)}
              >
                {showToken ? <EyeOff size={16} /> : <Eye size={16} />}
              </button>
            </div>
            <p
              id={`${field("adminToken")}-note`}
              className={cn(
                "label-text-alt mt-1",
                err("adminToken") ? "text-error" : stray.length ? "text-warning" : "text-base-content/60"
              )}
            >
              {err("adminToken")
                ? err("adminToken")
                : stray.length
                ? `Tokens don't contain ${stray.map((c) => `"${c}"`).join(" or ")}. Did the copy pick up a shell prompt?`
                : editing?.problem
                ? `Enter it again: ${editing.problem}`
                : "Stored encrypted, never shown again."}
            </p>
          </div>

          {input("s3Url", "S3 API URL", {
            placeholder: "http://10.0.0.9:3900",
            hint: s3Touched ? undefined : "Filled in from the admin URL, on port 3900.",
            onInput: () => setS3Touched(true),
          })}

          <button
            type="button"
            className="link link-hover pt-2 text-sm"
            aria-expanded={advanced}
            onClick={() => setAdvanced((a) => !a)}
          >
            {advanced ? "Hide" : "Show"} optional settings
          </button>
          {advanced ? (
            <div className="space-y-1">
              {input("s3Region", "S3 region", { placeholder: "garage" })}
              {input("s3PublicUrl", "Public S3 URL", {
                placeholder: "https://s3.example.com",
                hint: "Lets this cluster create share links.",
              })}
              {input("webPublicUrl", "Website URL", {
                placeholder: "https://{bucket}.web.example.com",
                hint: "Where its website buckets are served.",
              })}
            </div>
          ) : null}
        </form>

        {tested && tested.key === testKey ? (
          <div className="mt-4 rounded-box border border-base-300 p-3">
            <ProbeLines probe={tested.probe} />
          </div>
        ) : null}
      </Modal.Body>

      <Modal.Actions>
        <Button onClick={onDone}>Cancel</Button>
        <Button onClick={onTest} disabled={test.isPending}>
          {test.isPending ? "Testing…" : "Test connection"}
        </Button>
        <Button
          color="primary"
          onClick={onSave}
          disabled={!passed || saving}
          title={passed ? undefined : "Test the connection first"}
        >
          {editing ? "Save" : "Add cluster"}
        </Button>
      </Modal.Actions>
    </>
  );
};

/**
 * Settings → Clusters: the Garage clusters this instance manages. The main
 * cluster and any from CLUSTERS_FILE are listed read-only; the ones added
 * here can be edited and removed. Admin only, like Users; the server checks
 * again on every request.
 */
const ClustersTab = () => {
  const auth = useAuth();
  const isAdmin = auth.role === "admin";
  const { data: clusters, isLoading } = useManagedClusters(isAdmin);
  const dialog = useDisclosure<ManagedCluster | undefined>();
  const [dialogKey, setDialogKey] = useState(0);

  const remove = useDeleteCluster({
    onSuccess: () => toast.success("Cluster removed"),
    onError: handleError,
  });

  const open = (c?: ManagedCluster) => {
    setDialogKey((k) => k + 1);
    dialog.onOpen(c);
  };

  const onRemove = (c: ManagedCluster) => {
    const typed = window.prompt(
      `Stop managing "${c.name}" here? The cluster and its data are not touched.\n\nType ${c.id} to confirm.`
    );
    if (typed?.trim() === c.id) remove.mutate(c.id);
  };

  if (auth.isLoading) return null;

  if (!isAdmin) {
    return (
      <Card className="bg-base-100 max-w-xl" bordered>
        <Card.Body>
          <Card.Title tag="h2">Administrator access required</Card.Title>
          <p className="text-sm text-base-content/60">
            Only administrators can add or change clusters. Pick a cluster with the switcher in the sidebar.
          </p>
        </Card.Body>
      </Card>
    );
  }

  return (
    <>
      <div className="flex flex-row items-center gap-2">
        <div className="flex-1">
          <h2 className="text-lg font-medium">Clusters</h2>
          <p className="text-sm text-base-content/60">
            Every Garage cluster this instance manages. With more than one, a switcher appears in the sidebar.
          </p>
        </div>
        <Button icon={Plus} color="primary" onClick={() => open()}>
          Add cluster
        </Button>
      </div>

      <Card className="card-body mt-4 p-4">
        <div className="w-full overflow-x-auto">
          <Table zebra>
            <Table.Head>
              <span>Name</span>
              <span>Source</span>
              <span>Admin API</span>
              <span>Status</span>
              <span>Changed</span>
              <span />
            </Table.Head>
            <Table.Body>
              {(clusters ?? []).map((c) => (
                <Table.Row key={`${c.source}:${c.id}`}>
                  <span>
                    <span className="block font-medium">{c.name}</span>
                    <span className="block font-mono text-xs text-base-content/50">{c.id}</span>
                  </span>
                  <span>
                    <Badge color={c.source === "settings" ? "primary" : "ghost"} title={sourceHint[c.source]}>
                      {sourceLabel[c.source]}
                    </Badge>
                  </span>
                  <span className="font-mono text-xs">{c.adminUrl}</span>
                  <span>
                    <StatusCell cluster={c} />
                  </span>
                  <span className="whitespace-nowrap text-sm">
                    {c.updatedAt ? (
                      <>
                        {dayjs(c.updatedAt).format("YYYY-MM-DD HH:mm")}
                        {c.updatedBy ? <span className="block text-xs text-base-content/50">by {c.updatedBy}</span> : null}
                      </>
                    ) : (
                      <span className="text-base-content/40">—</span>
                    )}
                  </span>
                  <span className="flex justify-end gap-1">
                    {c.editable ? (
                      <>
                        <Button
                          size="sm"
                          color="ghost"
                          icon={Pencil}
                          aria-label={`Edit ${c.name}`}
                          title="Edit"
                          onClick={() => open(c)}
                        />
                        <Button
                          size="sm"
                          color="ghost"
                          icon={Trash}
                          className="text-error"
                          aria-label={`Remove ${c.name}`}
                          title="Remove"
                          onClick={() => onRemove(c)}
                        />
                      </>
                    ) : (
                      <span className="text-xs text-base-content/40" title={sourceHint[c.source]}>
                        Read-only
                      </span>
                    )}
                  </span>
                </Table.Row>
              ))}
            </Table.Body>
          </Table>
          {!isLoading && (clusters?.length ?? 0) <= 1 ? (
            <p className="flex items-center gap-2 px-2 pt-4 text-sm text-base-content/60">
              <CircleAlert size={16} aria-hidden="true" />
              Only the main cluster so far. Add another to manage it from here.
            </p>
          ) : null}
        </div>
      </Card>

      <Modal ref={dialog.dialogRef} backdrop open={dialog.isOpen} className="max-w-lg">
        {dialog.isOpen ? (
          <ClusterDialogBody key={dialogKey} editing={dialog.data ?? undefined} onDone={dialog.onClose} />
        ) : null}
      </Modal>
    </>
  );
};

export default ClustersTab;
