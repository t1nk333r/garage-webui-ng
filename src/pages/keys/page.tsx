import Button from "@/components/ui/button";
import Page from "@/context/page-context";
import { Copy, Eye, Pencil, Info, Trash } from "lucide-react";
import { Badge, Card, Input, Table } from "react-daisyui";
import { useKeys, useRemoveKey } from "./hooks";
import { KeyInfo } from "./types";
import CreateKeyDialog from "./components/create-key-dialog";
import KeyDialog from "./components/key-dialog";
import { keyDialog } from "./stores";
import { toast } from "sonner";
import { copyToClipboard, dayjs, handleError } from "@/lib/utils";
import { useCallback, useMemo, useState } from "react";
import api from "@/lib/api";
import { useAuth } from "@/hooks/useAuth";

const KeysPage = () => {
  const { canWrite } = useAuth();
  const { data, refetch } = useKeys();
  const [search, setSearch] = useState("");
  const [secretKeys, setSecretKeys] = useState<Record<string, string>>({});

  const removeKey = useRemoveKey({
    onSuccess: () => {
      refetch();
      toast.success("Key removed");
    },
    onError: handleError,
  });

  const fetchSecretKey = useCallback(async (id: string) => {
    try {
      const result = await api.get<KeyInfo>("/v2/GetKeyInfo", {
        params: { id, showSecretKey: "true" },
      });
      const secret = result?.secretAccessKey;
      if (!secret) {
        throw new Error("Failed to fetch secret key");
      }
      setSecretKeys((prev) => ({ ...prev, [id]: secret }));
    } catch (err) {
      handleError(err);
    }
  }, []);

  const onRemove = (id: string) => {
    if (window.confirm("Remove this key?")) {
      removeKey.mutate(id);
    }
  };

  const items = useMemo(() => {
    if (!search?.length) {
      return data;
    }

    const q = search.toLowerCase();
    return data?.filter(
      (item) =>
        item.id.toLowerCase().includes(q) ||
        (item.name ?? "").toLowerCase().includes(q)
    );
  }, [data, search]);

  return (
    <div className="container">
      <Page title="Access keys" />

      <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-2">
        <Input
          placeholder="Search..."
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <div className="flex-1" />
        <CreateKeyDialog />
      </div>

      <Card className="card-body mt-4 md:mt-8 p-4">
        <div className="w-full overflow-x-auto">
          <Table zebra>
            <Table.Head>
              <span>#</span>
              <span>Name</span>
              <span>Key ID</span>
              <span>Secret key</span>
              <span>Expires</span>
              <span />
            </Table.Head>

            <Table.Body>
              {items?.map((key, idx) => (
                <Table.Row key={key.id}>
                  <span>{idx + 1}</span>
                  <button
                    type="button"
                    className="link link-hover text-left"
                    onClick={() => keyDialog.open({ id: key.id })}
                  >
                    {key.name || "(unnamed)"}
                  </button>
                  <div className="flex flex-row items-center">
                    <p className="truncate max-w-20" title={key.id}>
                      {key.id}
                    </p>
                    <Button
                      size="sm"
                      icon={Copy}
                      onClick={() => copyToClipboard(key.id)}
                    />
                  </div>
                  {!canWrite ? <></> : !secretKeys[key.id] ? (
                    <Button
                      icon={Eye}
                      size="sm"
                      onClick={() => fetchSecretKey(key.id)}
                      className="shrink-0 min-w-[80px]"
                    >
                      View
                    </Button>
                  ) : (
                    <div className="flex flex-row items-center">
                      <p
                        className="font-mono max-w-20 truncate"
                        title={secretKeys[key.id]}
                      >
                        {secretKeys[key.id]}
                      </p>
                      <Button
                        size="sm"
                        icon={Copy}
                        onClick={() => copyToClipboard(secretKeys[key.id])}
                      />
                    </div>
                  )}

                  <span>
                    {key.expired ? (
                      <Badge color="error" size="sm">
                        Expired
                      </Badge>
                    ) : key.expiration ? (
                      <span title={key.expiration}>
                        {dayjs(key.expiration).format("YYYY-MM-DD HH:mm")}
                      </span>
                    ) : (
                      <span className="text-base-content/60">Never</span>
                    )}
                  </span>

                  <span className="flex justify-end">
                    <Button
                      color="ghost"
                      icon={canWrite ? Pencil : Info}
                      aria-label={canWrite ? "Edit key" : "Key details"}
                      onClick={() => keyDialog.open({ id: key.id })}
                    />
                    {canWrite && (
                      <Button
                        color="ghost"
                        icon={Trash}
                        aria-label="Remove key"
                        onClick={() => onRemove(key.id)}
                      />
                    )}
                  </span>
                </Table.Row>
              ))}
            </Table.Body>
          </Table>
        </div>
      </Card>

      <KeyDialog />
    </div>
  );
};

export default KeysPage;
