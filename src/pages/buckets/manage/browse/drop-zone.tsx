import { useRef, useState, type DragEvent, type ReactNode } from "react";
import { toast } from "sonner";
import { useAuth } from "@/hooks/useAuth";
import { useBucketContext } from "../context";
import { queuePreparedUploads } from "./queue-uploads";
import {
  describeDestination,
  dragHasFiles,
  prepareDrop,
  type DataTransferLike,
} from "./upload-paths";

type Props = {
  prefix: string;
  children: ReactNode;
};

/**
 * Lets files and folders be dropped on the object list. Only a user who can
 * write gets it; a viewer's drops fall through to the browser as before.
 *
 * The overlay uses daisyUI color tokens only, so it follows the theme in both
 * the refined and the original design.
 */
const DropZone = ({ prefix, children }: Props) => {
  const { canWrite } = useAuth();
  const { browseName } = useBucketContext();
  const [dragging, setDragging] = useState(false);
  // dragenter/dragleave also fire for every child element, so count them
  // instead of trusting a single dragleave.
  const depth = useRef(0);

  if (!canWrite) return <>{children}</>;

  const reset = () => {
    depth.current = 0;
    setDragging(false);
  };

  const onDragEnter = (e: DragEvent<HTMLDivElement>) => {
    if (!dragHasFiles(e.dataTransfer)) return;
    e.preventDefault();
    depth.current++;
    setDragging(true);
  };

  const onDragOver = (e: DragEvent<HTMLDivElement>) => {
    if (!dragHasFiles(e.dataTransfer)) return;
    // Without this the browser refuses the drop.
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
  };

  const onDragLeave = (e: DragEvent<HTMLDivElement>) => {
    if (!dragHasFiles(e.dataTransfer)) return;
    depth.current = Math.max(0, depth.current - 1);
    if (depth.current === 0) setDragging(false);
  };

  const onDrop = (e: DragEvent<HTMLDivElement>) => {
    if (!dragHasFiles(e.dataTransfer)) return;
    e.preventDefault();
    reset();

    // prepareDrop reads the dropped items before it awaits anything.
    prepareDrop(e.dataTransfer as unknown as DataTransferLike)
      .then((prepared) => queuePreparedUploads(browseName, prefix, prepared))
      .catch(() => toast.error("Could not read the dropped files."));
  };

  return (
    <div
      className="relative"
      onDragEnter={onDragEnter}
      onDragOver={onDragOver}
      onDragLeave={onDragLeave}
      onDrop={onDrop}
    >
      {children}

      {dragging && (
        <div
          role="status"
          className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center rounded-box border-2 border-dashed border-primary bg-base-100/85 p-4 text-center font-medium text-primary"
        >
          Drop to upload to {describeDestination(prefix)}
        </div>
      )}
    </div>
  );
};

export default DropZone;
