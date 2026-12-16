import { useEffect, useRef, useState } from "react";
import { Alert, Modal } from "react-daisyui";
import { ChevronLeft, ChevronRight, FileWarningIcon } from "lucide-react";
import { apiPath } from "@/lib/api";
import { classifyMedia, MediaKind } from "./media";
import { mediaViewer, MediaViewerItem } from "./stores";
import Button from "@/components/ui/button";

/** Cap on how much of a text object we read into the DOM. See maintenance notes. */
const TEXT_PREVIEW_LIMIT = 256 * 1024;

// How tall a preview may grow. The dialog itself is capped at the viewport
// less 5em (daisyUI's modal-box), and around the preview sit its padding, the
// title and the action row, about 11rem in all. A flat 70vh ignored that, so
// on a short window or a phone the dialog scrolled and the Close button left
// the screen. dvh, not vh, so a phone's collapsing toolbar is counted.
const MEDIA_MAX_H = "max-h-[min(70vh,calc(100dvh_-_17rem))]";
// The PDF frame has a fixed height, and its "Not displaying?" row below adds
// up to another 3rem when it wraps on a phone.
const FRAME_H = "h-[min(70vh,calc(100dvh_-_20rem))]";

const MediaViewer = () => {
  const { isOpen, data, dialogRef } = mediaViewer.use();
  const [index, setIndex] = useState(data?.index ?? 0);
  const [failed, setFailed] = useState(false);

  // Re-seed the current index whenever the caller opens the viewer on a
  // (possibly different) object, including reopening while already mounted.
  useEffect(() => {
    setIndex(data?.index ?? 0);
  }, [data]);

  // Reset the error state whenever the item being shown changes.
  useEffect(() => {
    setFailed(false);
  }, [index, data]);

  const items = data?.items ?? [];
  const item = items[index];
  const kind = item ? classifyMedia(item.objectKey) : null;
  const src = item ? `${apiPath(item.url)}?view=1` : "";

  const onDownload = () => {
    if (!item) return;
    // Matches object-actions.tsx's onDownload.
    window.open(apiPath(item.url) + "?dl=1", "_blank");
  };

  const goPrev = () => setIndex((i) => Math.max(0, i - 1));
  const goNext = () => setIndex((i) => Math.min(items.length - 1, i + 1));

  return (
    <Modal ref={dialogRef} open={isOpen} backdrop className="max-w-4xl w-11/12">
      <Modal.Header className="truncate">{item?.objectKey || ""}</Modal.Header>
      <Modal.Body>
        {!item ? null : failed ? (
          <Alert status="warning" icon={<FileWarningIcon />}>
            <div className="flex flex-col gap-2">
              <span>Preview unavailable. You can still download it.</span>
              <Button onClick={onDownload} className="self-start">
                Download
              </Button>
            </div>
          </Alert>
        ) : (
          <MediaBody
            key={`${item.objectKey}-${index}`}
            item={item}
            kind={kind}
            src={src}
            onError={() => setFailed(true)}
          />
        )}
      </Modal.Body>
      <Modal.Actions className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          {items.length > 1 && (
            <>
              <Button
                icon={ChevronLeft}
                color="ghost"
                aria-label="Previous"
                disabled={index <= 0}
                onClick={goPrev}
              />
              <span className="text-sm text-base-content/60">
                {index + 1} of {items.length}
              </span>
              <Button
                icon={ChevronRight}
                color="ghost"
                aria-label="Next"
                disabled={index >= items.length - 1}
                onClick={goNext}
              />
            </>
          )}
        </div>
        <Button onClick={() => mediaViewer.close()}>Close</Button>
      </Modal.Actions>
    </Modal>
  );
};

type MediaBodyProps = {
  item: MediaViewerItem;
  kind: MediaKind | null;
  src: string;
  onError: () => void;
};

const MediaBody = ({ item, kind, src, onError }: MediaBodyProps) => {
  if (kind === "image") {
    return (
      <img
        src={src}
        alt={item.objectKey}
        className={`${MEDIA_MAX_H} max-w-full mx-auto object-contain`}
        onError={onError}
      />
    );
  }

  if (kind === "video") {
    return (
      <video
        src={src}
        controls
        className={`${MEDIA_MAX_H} w-full`}
        onError={onError}
      />
    );
  }

  if (kind === "audio") {
    return <audio src={src} controls className="w-full" onError={onError} />;
  }

  if (kind === "pdf") {
    // <iframe> does not fire onError for a response the browser declines to
    // render (e.g. a framing policy it doesn't like), so this failure mode is
    // undetectable from here — no onError, no load-timeout heuristic. The
    // line below is the escape hatch: it is always shown, not just after a
    // detected failure, because there is nothing to detect it with.
    return (
      <div className="flex flex-col gap-2">
        <iframe
          src={src}
          title={item.objectKey}
          className={`w-full ${FRAME_H} rounded-btn border border-base-300`}
        />
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-base-content/60">
          <span className="whitespace-nowrap">Not displaying?</span>
          <Button
            color="ghost"
            size="sm"
            onClick={() => window.open(src, "_blank")}
          >
            Open in new tab
          </Button>
          <Button
            color="ghost"
            size="sm"
            onClick={() =>
              // Matches object-actions.tsx's onDownload / this file's own
              // MediaViewer.onDownload.
              window.open(apiPath(item.url) + "?dl=1", "_blank")
            }
          >
            Download
          </Button>
        </div>
      </div>
    );
  }

  if (kind === "text") {
    return <TextPreview src={src} onError={onError} />;
  }

  // Unclassifiable — should not happen in practice, since the item list the
  // viewer is opened with is pre-filtered by classifyMedia !== null, but stay
  // defensive rather than rendering nothing silently. Reporting the failure
  // is a side effect, so it runs in an effect rather than during render.
  return <UnclassifiedFallback onError={onError} />;
};

const UnclassifiedFallback = ({ onError }: { onError: () => void }) => {
  useEffect(() => {
    onError();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return null;
};

type TextPreviewProps = {
  src: string;
  onError: () => void;
};

const TextPreview = ({ src, onError }: TextPreviewProps) => {
  const [text, setText] = useState<string | null>(null);
  const onErrorRef = useRef(onError);
  onErrorRef.current = onError;

  useEffect(() => {
    setText(null);
    const controller = new AbortController();

    fetch(src, { credentials: "include", signal: controller.signal })
      .then((res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        return res.text();
      })
      .then((body) => {
        const truncated = body.length > TEXT_PREVIEW_LIMIT;
        setText(
          truncated
            ? body.slice(0, TEXT_PREVIEW_LIMIT) + "\n… (truncated)"
            : body
        );
      })
      .catch((err) => {
        if (err instanceof DOMException && err.name === "AbortError") return;
        onErrorRef.current();
      });

    return () => controller.abort();
  }, [src]);

  if (text === null) return null;

  return (
    // overflow-wrap:anywhere breaks a line only where it would overflow;
    // break-all split ordinary words mid-word.
    <pre
      className={`whitespace-pre-wrap [overflow-wrap:anywhere] text-xs ${MEDIA_MAX_H} overflow-auto`}
    >
      {text}
    </pre>
  );
};

export default MediaViewer;
