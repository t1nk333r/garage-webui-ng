/** One file to upload, with its path relative to the folder it goes into. */
export type UploadEntry = { file: File; path: string };

/** The most files one drop, folder pick or file pick may queue. */
export const MAX_FILES_PER_UPLOAD = 1000;

const CLUTTER_FILES = new Set([".ds_store", "thumbs.db", "desktop.ini"]);

/** OS clutter that nobody means to upload. Other dotfiles are real files. */
export const isClutterFile = (name: string): boolean =>
  CLUTTER_FILES.has(name.toLowerCase());

const hasControlChar = (text: string): boolean => {
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i);
    if (code < 0x20 || code === 0x7f) return true;
  }
  return false;
};

/**
 * Normalizes a path relative to the upload folder, or returns null when it is
 * not safe to use. Splits on `/` and `\`, drops empty segments, and rejects a
 * `.` or `..` segment or a control character, so a path can never leave the
 * prefix, start with `/` or contain `//`.
 */
export const cleanRelativePath = (path: string): string | null => {
  const segments = path.split(/[/\\]/).filter((s) => s !== "");
  if (segments.length === 0) return null;
  for (const segment of segments) {
    if (segment === "." || segment === "..") return null;
    if (hasControlChar(segment)) return null;
  }
  return segments.join("/");
};

export type PreparedUploads = {
  entries: UploadEntry[];
  skippedClutter: number;
  skippedInvalid: number;
  emptyFolders: number;
  /** True when there are more than `limit` files. Nothing should be queued. */
  overLimit: boolean;
};

const emptyResult = (): PreparedUploads => ({
  entries: [],
  skippedClutter: 0,
  skippedInvalid: 0,
  emptyFolders: 0,
  overLimit: false,
});

const baseName = (path: string) => path.slice(path.lastIndexOf("/") + 1);

/**
 * Adds one file to `result`, or counts why it was skipped. Returns false once
 * the limit is passed.
 */
const addFile = (
  result: PreparedUploads,
  file: File,
  rawPath: string,
  limit: number
): boolean => {
  const path = cleanRelativePath(rawPath);
  if (path === null) {
    result.skippedInvalid++;
    return true;
  }
  if (isClutterFile(baseName(path))) {
    result.skippedClutter++;
    return true;
  }
  if (result.entries.length >= limit) {
    result.overLimit = true;
    return false;
  }
  result.entries.push({ file, path });
  return true;
};

/**
 * Turns a picked list of files into upload entries. A file picked inside a
 * folder carries `webkitRelativePath` ("album/2026/a.jpg", folder name
 * included); a plain file pick has none, so its name is used.
 */
export const entriesFromFileList = (
  files: ArrayLike<File>,
  limit: number = MAX_FILES_PER_UPLOAD
): PreparedUploads => {
  const result = emptyResult();
  for (let i = 0; i < files.length; i++) {
    const file = files[i];
    const rawPath =
      (file as File & { webkitRelativePath?: string }).webkitRelativePath ||
      file.name;
    if (!addFile(result, file, rawPath, limit)) break;
  }
  return result;
};

/** The parts of a `FileSystemEntry` that the walk uses. */
export type FsEntryLike = {
  isFile: boolean;
  isDirectory: boolean;
  name: string;
};
export type FsFileEntryLike = FsEntryLike & {
  file: (success: (file: File) => void, failure?: (e: unknown) => void) => void;
};
export type FsDirectoryEntryLike = FsEntryLike & {
  createReader: () => {
    readEntries: (
      success: (entries: FsEntryLike[]) => void,
      failure?: (e: unknown) => void
    ) => void;
  };
};

/** The parts of a `DataTransferItem` that the drop handler uses. */
export type DroppedItemLike = {
  kind: string;
  webkitGetAsEntry?: () => FsEntryLike | null;
};

/** The parts of a `DataTransfer` that the drop handler uses. */
export type DataTransferLike = {
  types?: ArrayLike<string> | readonly string[];
  items?: ArrayLike<DroppedItemLike>;
  files?: ArrayLike<File>;
};

/** True when a drag carries files, not text or a link. */
export const dragHasFiles = (dt: Pick<DataTransferLike, "types"> | null) =>
  !!dt?.types && Array.from(dt.types).includes("Files");

const readFile = (entry: FsFileEntryLike) =>
  new Promise<File>((resolve, reject) => entry.file(resolve, reject));

const readBatch = (reader: ReturnType<FsDirectoryEntryLike["createReader"]>) =>
  new Promise<FsEntryLike[]>((resolve, reject) =>
    reader.readEntries(resolve, reject)
  );

/**
 * Walks dropped entries and returns the files in them, with paths relative to
 * the dropped folder's parent ("album/2026/a.jpg").
 */
export const collectDroppedEntries = async (
  roots: FsEntryLike[],
  limit: number = MAX_FILES_PER_UPLOAD
): Promise<PreparedUploads> => {
  const result = emptyResult();

  // Returns false to stop the whole walk.
  const walk = async (entry: FsEntryLike, parent: string): Promise<boolean> => {
    const path = parent + entry.name;
    if (entry.isFile) {
      const file = await readFile(entry as FsFileEntryLike);
      return addFile(result, file, path, limit);
    }
    if (!entry.isDirectory) return true;

    const reader = (entry as FsDirectoryEntryLike).createReader();
    let count = 0;
    // Chrome returns at most 100 entries per call, so read until it says
    // there are none left.
    for (;;) {
      const batch = await readBatch(reader);
      if (batch.length === 0) break;
      count += batch.length;
      for (const child of batch) {
        if (!(await walk(child, path + "/"))) return false;
      }
    }
    if (count === 0) result.emptyFolders++;
    return true;
  };

  for (const root of roots) {
    if (!(await walk(root, ""))) break;
  }
  return result;
};

/**
 * Reads what a drop carries. The browser empties `dataTransfer.items` once the
 * drop event returns, so everything is read from it before the first await:
 * call this straight from the `drop` handler. Falls back to
 * `dataTransfer.files` (files only) when the browser has no
 * `webkitGetAsEntry`.
 */
export const prepareDrop = (
  dt: DataTransferLike,
  limit: number = MAX_FILES_PER_UPLOAD
): Promise<PreparedUploads> => {
  const items = Array.from(dt.items ?? []);
  const canWalk =
    items.length > 0 && items.every((i) => typeof i.webkitGetAsEntry === "function");

  if (!canWalk) {
    return Promise.resolve(entriesFromFileList(Array.from(dt.files ?? []), limit));
  }

  const roots: FsEntryLike[] = [];
  for (const item of items) {
    if (item.kind !== "file") continue;
    const entry = item.webkitGetAsEntry?.();
    if (entry) roots.push(entry);
  }
  return collectDroppedEntries(roots, limit);
};

const plural = (n: number, one: string, many: string) =>
  `${n} ${n === 1 ? one : many}`;

/** The destination as the toast names it: "docs/album/" or the bucket root. */
export const describeDestination = (prefix: string) =>
  prefix ? prefix : "the bucket root";

/** The one sentence every way of adding files uses to say what happened. */
export const uploadSummary = (
  prepared: Pick<
    PreparedUploads,
    "entries" | "skippedClutter" | "skippedInvalid" | "emptyFolders"
  >,
  prefix: string
): string => {
  const count = prepared.entries.length;
  let text = `Uploading ${plural(count, "file", "files")} to ${describeDestination(
    prefix
  )}`;

  const skipped: string[] = [];
  if (prepared.skippedClutter > 0) {
    skipped.push(plural(prepared.skippedClutter, "system file", "system files"));
  }
  if (prepared.emptyFolders > 0) {
    skipped.push(plural(prepared.emptyFolders, "empty folder", "empty folders"));
  }
  if (prepared.skippedInvalid > 0) {
    skipped.push(
      plural(prepared.skippedInvalid, "file with an invalid path", "files with an invalid path")
    );
  }
  if (skipped.length > 0) {
    const last = skipped.pop();
    const list = skipped.length > 0 ? `${skipped.join(", ")} and ${last}` : last;
    text += `. Skipped ${list}.`;
  }
  return text;
};

/** The error for a batch over the limit. `count` is known only for a pick. */
export const overLimitMessage = (
  count?: number,
  limit: number = MAX_FILES_PER_UPLOAD
) =>
  count === undefined
    ? `That is more than ${limit} files. You can upload at most ${limit} at a time.`
    : `That is ${count} files. You can upload at most ${limit} at a time.`;
