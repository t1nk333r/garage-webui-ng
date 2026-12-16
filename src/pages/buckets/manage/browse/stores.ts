import { createDisclosure } from "@/lib/disclosure";

/** An object the media viewer can show, with the URL it loads it from. */
export type MediaViewerItem = { objectKey: string; url: string };

export const mediaViewer = createDisclosure<{
  /** Objects in the current view that classifyMedia can render, in display order. */
  items: MediaViewerItem[];
  /** Index into `items` of the object to show first. */
  index: number;
}>();

export const shareDialog = createDisclosure<{ key: string; prefix: string }>();
