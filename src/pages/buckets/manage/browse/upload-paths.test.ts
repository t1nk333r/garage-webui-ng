import { describe, expect, it } from "vitest";
import {
  cleanRelativePath,
  collectDroppedEntries,
  dragHasFiles,
  entriesFromFileList,
  isClutterFile,
  MAX_FILES_PER_UPLOAD,
  prepareDrop,
  uploadSummary,
  type FsEntryLike,
} from "./upload-paths";

const makeFile = (name: string) => new File(["x"], name);

/** A fake FileSystemFileEntry. */
const fileEntry = (name: string): FsEntryLike =>
  ({
    isFile: true,
    isDirectory: false,
    name,
    file: (ok: (f: File) => void) => ok(makeFile(name)),
  }) as FsEntryLike;

/**
 * A fake FileSystemDirectoryEntry whose reader hands out `children` in
 * batches of `batchSize`, then `[]`, the way Chrome does.
 */
const dirEntry = (
  name: string,
  children: FsEntryLike[],
  batchSize = 100
): FsEntryLike & { readCalls: () => number } => {
  let reads = 0;
  return {
    isFile: false,
    isDirectory: true,
    name,
    createReader: () => {
      let offset = 0;
      return {
        readEntries: (ok: (e: FsEntryLike[]) => void) => {
          reads++;
          const batch = children.slice(offset, offset + batchSize);
          offset += batch.length;
          ok(batch);
        },
      };
    },
    readCalls: () => reads,
  } as FsEntryLike & { readCalls: () => number };
};

describe("cleanRelativePath", () => {
  it.each([
    ["a/b.txt", "a/b.txt"],
    ["/a//b.txt", "a/b.txt"],
    ["a\\b.txt", "a/b.txt"],
    ["../x", null],
    ["a/./b", null],
    ["a/../../b", null],
    ["a/b\u0001c/d.txt", null],
    ["", null],
  ])("%j -> %j", (input, expected) => {
    expect(cleanRelativePath(input)).toBe(expected);
  });
});

describe("isClutterFile", () => {
  it.each([".DS_Store", "Thumbs.db", "desktop.ini"])("%s is clutter", (n) => {
    expect(isClutterFile(n)).toBe(true);
  });

  it.each([".env", ".gitignore", "photo.jpg"])("%s is not clutter", (n) => {
    expect(isClutterFile(n)).toBe(false);
  });
});

describe("collectDroppedEntries", () => {
  it("keeps nested folder structure in the paths", async () => {
    const root = dirEntry("album", [
      fileEntry("cover.jpg"),
      dirEntry("2026", [fileEntry("a.jpg"), fileEntry("b.jpg")]),
    ]);

    const result = await collectDroppedEntries([root]);

    expect(result.entries.map((e) => e.path)).toEqual([
      "album/cover.jpg",
      "album/2026/a.jpg",
      "album/2026/b.jpg",
    ]);
    expect(result.overLimit).toBe(false);
  });

  it("reads a directory until the reader returns an empty batch", async () => {
    // 100 + 100 + 30, then [] — 230 files that a single call would cut to 100.
    const children = Array.from({ length: 230 }, (_, i) =>
      fileEntry(`f${i}.txt`)
    );
    const root = dirEntry("big", children, 100);

    const result = await collectDroppedEntries([root]);

    expect(result.entries).toHaveLength(230);
    expect(root.readCalls()).toBe(4);
  });

  it("counts an empty folder and uploads nothing for it", async () => {
    const root = dirEntry("site", [
      fileEntry("index.html"),
      dirEntry("empty", []),
    ]);

    const result = await collectDroppedEntries([root]);

    expect(result.entries.map((e) => e.path)).toEqual(["site/index.html"]);
    expect(result.emptyFolders).toBe(1);
  });

  it("counts and skips system clutter", async () => {
    const root = dirEntry("pics", [
      fileEntry(".DS_Store"),
      fileEntry("a.jpg"),
      fileEntry("Thumbs.db"),
      fileEntry(".env"),
    ]);

    const result = await collectDroppedEntries([root]);

    expect(result.entries.map((e) => e.path)).toEqual([
      "pics/a.jpg",
      "pics/.env",
    ]);
    expect(result.skippedClutter).toBe(2);
  });

  it("skips a name that is not a safe path", async () => {
    const result = await collectDroppedEntries([
      dirEntry("d", [fileEntry(".."), fileEntry("ok.txt")]),
    ]);

    expect(result.entries.map((e) => e.path)).toEqual(["d/ok.txt"]);
    expect(result.skippedInvalid).toBe(1);
  });

  it("stops at limit + 1 without reading the folders after it", async () => {
    const later = dirEntry("later", [fileEntry("z.txt")]);
    const first = dirEntry("first", [
      fileEntry("a.txt"),
      fileEntry("b.txt"),
      fileEntry("c.txt"),
    ]);

    const result = await collectDroppedEntries([first, later], 2);

    expect(result.overLimit).toBe(true);
    expect(result.entries).toHaveLength(2);
    expect(later.readCalls()).toBe(0);
  });

  it("is not over the limit at exactly the limit", async () => {
    const root = dirEntry("d", [fileEntry("a.txt"), fileEntry("b.txt")]);
    const result = await collectDroppedEntries([root], 2);
    expect(result.overLimit).toBe(false);
    expect(result.entries).toHaveLength(2);
  });
});

describe("entriesFromFileList", () => {
  it("keeps a webkitRelativePath whole", () => {
    const file = makeFile("photo.jpg");
    Object.defineProperty(file, "webkitRelativePath", {
      value: "album/2026/photo.jpg",
    });

    const result = entriesFromFileList([file]);

    expect(result.entries[0].path).toBe("album/2026/photo.jpg");
  });

  it("uses the name when there is no relative path", () => {
    const result = entriesFromFileList([makeFile("plain.txt")]);
    expect(result.entries[0].path).toBe("plain.txt");
  });

  it("reports over the limit and queues nothing past it", () => {
    const files = Array.from({ length: MAX_FILES_PER_UPLOAD + 1 }, (_, i) =>
      makeFile(`f${i}.txt`)
    );
    const result = entriesFromFileList(files);
    expect(result.overLimit).toBe(true);
  });
});

describe("prepareDrop", () => {
  it("reads the items before any await, then walks them", async () => {
    const root = dirEntry("folder", [fileEntry("a.txt")]);
    let live = true;
    const items = [
      {
        kind: "file",
        webkitGetAsEntry: () => {
          if (!live) throw new Error("item read after the event returned");
          return root;
        },
      },
    ];

    const pending = prepareDrop({ items, files: [] });
    live = false; // the browser empties the list once the handler returns
    const result = await pending;

    expect(result.entries.map((e) => e.path)).toEqual(["folder/a.txt"]);
  });

  it("falls back to dataTransfer.files without webkitGetAsEntry", async () => {
    const files = [makeFile("a.txt"), makeFile("b.txt")];
    const result = await prepareDrop({ items: [{ kind: "file" }], files });
    expect(result.entries.map((e) => e.path)).toEqual(["a.txt", "b.txt"]);
  });
});

describe("dragHasFiles", () => {
  it("is true only when the drag carries files", () => {
    expect(dragHasFiles({ types: ["Files"] })).toBe(true);
    expect(dragHasFiles({ types: ["text/plain", "text/uri-list"] })).toBe(
      false
    );
    expect(dragHasFiles(null)).toBe(false);
  });
});

describe("uploadSummary", () => {
  const base = {
    entries: [{ file: makeFile("a"), path: "a" }],
    skippedClutter: 0,
    skippedInvalid: 0,
    emptyFolders: 0,
  };

  it("names the prefix", () => {
    expect(uploadSummary(base, "docs/album/")).toBe(
      "Uploading 1 file to docs/album/"
    );
  });

  it("names the bucket root", () => {
    expect(uploadSummary(base, "")).toBe("Uploading 1 file to the bucket root");
  });

  it("says what was skipped", () => {
    const text = uploadSummary(
      { ...base, skippedClutter: 3, emptyFolders: 2 },
      ""
    );
    expect(text).toBe(
      "Uploading 1 file to the bucket root. Skipped 3 system files and 2 empty folders."
    );
  });
});
