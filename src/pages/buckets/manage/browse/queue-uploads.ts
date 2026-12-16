import { toast } from "sonner";
import uploadQueue from "./upload-queue";
import {
  overLimitMessage,
  uploadSummary,
  type PreparedUploads,
} from "./upload-paths";

/**
 * What every way of adding files does with the result: an error toast when
 * the batch is over the limit, a note when there was nothing to upload, and
 * otherwise the queue plus one summary toast. Picking files, picking a folder
 * and dropping all end here, so they say the same thing.
 */
export const queuePreparedUploads = (
  bucket: string,
  prefix: string,
  prepared: PreparedUploads,
  /** How many files were offered, when that is known (a pick, not a drop). */
  total?: number
) => {
  if (prepared.overLimit) {
    toast.error(overLimitMessage(total));
    return;
  }

  if (prepared.entries.length === 0) {
    toast.info(
      prepared.emptyFolders > 0
        ? "There are no files to upload. Empty folders are skipped."
        : "There are no files to upload."
    );
    return;
  }

  uploadQueue.enqueue(bucket, prefix, prepared.entries);
  toast.success(uploadSummary(prepared, prefix));
};
