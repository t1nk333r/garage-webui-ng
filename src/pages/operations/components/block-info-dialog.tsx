import Button from "@/components/ui/button";
import { useBuckets } from "@/pages/buckets/hooks";
import { Alert, Modal } from "react-daisyui";
import { Link } from "react-router-dom";
import { useBlockInfo } from "../hooks";
import { nodeErrors } from "../lib";
import { BlockVersion } from "../types";

type Props = {
  node: string | null;
  hash: string | null;
  hostnames: Record<string, string | undefined>;
  onClose: () => void;
};

/** Which objects and uploads use a data block, as the reporting node sees it. */
const BlockInfoDialog = ({ node, hash, hostnames, onClose }: Props) => {
  const { data, error, isLoading } = useBlockInfo(node, hash);
  const { data: buckets } = useBuckets();
  const info = node ? data?.success?.[node] : undefined;
  const failed = nodeErrors(data, hostnames);

  const bucketName = (id?: string | null) => {
    if (!id) return "unknown bucket";
    const b = buckets?.find((x) => x.id === id);
    return b?.globalAliases?.[0] ?? id.slice(0, 16);
  };

  const describe = (v: BlockVersion) => {
    const link = v.backlink;
    if (link && "object" in link) {
      return {
        to: `/buckets/${link.object.bucketId}`,
        bucket: bucketName(link.object.bucketId),
        key: link.object.key,
        kind: "object",
      };
    }
    if (link && "upload" in link) {
      return {
        to: link.upload.bucketId ? `/buckets/${link.upload.bucketId}` : null,
        bucket: bucketName(link.upload.bucketId),
        key: link.upload.key ?? "(unknown key)",
        kind: "unfinished upload",
      };
    }
    return { to: null, bucket: "–", key: v.versionId, kind: "version" };
  };

  return (
    <Modal open={!!hash} backdrop>
      <Modal.Header className="mb-1">Block details</Modal.Header>
      <Modal.Body className="text-sm">
        <p className="font-mono break-all text-base-content/80">{hash}</p>
        {error ? <Alert status="error">{error.message}</Alert> : null}
        {failed ? <Alert status="warning">{failed}</Alert> : null}
        {isLoading ? (
          <p className="mt-3 text-base-content/60">Loading…</p>
        ) : info ? (
          <>
            <p className="mt-3">
              Used by {info.versions.length} version
              {info.versions.length === 1 ? "" : "s"}:
            </p>
            <ul className="mt-1 divide-y divide-base-300">
              {info.versions.map((v) => {
                const d = describe(v);
                return (
                  <li key={v.versionId} className="py-1.5">
                    <div className="flex flex-wrap gap-x-2">
                      {d.to ? (
                        <Link to={d.to} className="link link-hover" onClick={onClose}>
                          {d.bucket}
                        </Link>
                      ) : (
                        <span>{d.bucket}</span>
                      )}
                      <span className="font-mono break-all">{d.key}</span>
                    </div>
                    <div className="text-xs text-base-content/60">
                      {d.kind}
                      {v.versionDeleted || v.refDeleted ? " · deleted" : ""}
                      {v.garbageCollected ? " · garbage collected" : ""}
                    </div>
                  </li>
                );
              })}
            </ul>
          </>
        ) : null}
      </Modal.Body>
      <Modal.Actions>
        <Button onClick={onClose}>Close</Button>
      </Modal.Actions>
    </Modal>
  );
};

export default BlockInfoDialog;
