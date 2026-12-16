import mime from "mime/lite";

/** How the viewer should render an object, or null if it cannot preview it. */
export type MediaKind = "image" | "video" | "audio" | "pdf" | "text";

// Only the extensions the backend actually serves inline for each type — kept
// in lockstep with inlineSafeContentTypes in backend/router/browse.go. If
// someone adds a type there, add it here too; if someone adds one here only,
// the result is a preview that always falls back to the error state.
const PREVIEWABLE_IMAGE_TYPES = new Set([
  "image/png",
  "image/jpeg",
  "image/gif",
  "image/webp",
  "image/avif",
  "image/bmp",
  "image/x-icon",
  "image/vnd.microsoft.icon",
]);
const PREVIEWABLE_VIDEO_TYPES = new Set(["video/mp4", "video/webm"]);
const PREVIEWABLE_AUDIO_TYPES = new Set(["audio/mpeg", "audio/ogg", "audio/wav"]);

/**
 * Decide how to preview an object, from its file extension.
 *
 * This MIRRORS the backend allowlist in backend/router/browse.go
 * (`inlineSafeContentTypes`) — the backend is the authority and decides from
 * the object's *stored* content type, which we cannot see from the listing.
 * When the two disagree the backend serves application/octet-stream and the
 * media element fails to load, which is why every renderer below has an
 * onError fallback. Keep this list a subset of the Go one.
 *
 * SVG is deliberately absent: it is XML that can carry <script>, the backend
 * refuses to serve it inline, and a preview attempt could only fail.
 */
export function classifyMedia(objectKey: string): MediaKind | null {
  // mime/lite does not know .ico (see backend/router/browse.go's
  // resolveUploadContentType comment) — special-case it directly, mirroring
  // the backend allowlist's image/x-icon / image/vnd.microsoft.icon entries.
  if (objectKey.toLowerCase().endsWith(".ico")) return "image";

  const type = mime.getType(objectKey);
  if (!type) return null;

  // Check SVG before the image/ prefix test below so it can never be
  // classified as previewable.
  if (type === "image/svg+xml") return null;

  if (PREVIEWABLE_IMAGE_TYPES.has(type)) return "image";
  if (PREVIEWABLE_VIDEO_TYPES.has(type)) return "video";
  if (PREVIEWABLE_AUDIO_TYPES.has(type)) return "audio";
  if (type === "application/pdf") return "pdf";
  if (type === "text/plain") return "text";
  return null;
}
