# Plan 070: Upload whole folders, by picking or dragging

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Drift check (run first)**:
> ```
> git diff --stat a24b7b9..HEAD -- src/pages/buckets/manage/browse/
> ```
> Then confirm the "Current state" excerpts match. On a mismatch, STOP.

## Status

- **Priority**: P2
- **Effort**: M
- **Risk**: LOW (frontend only; every object still goes through the existing
  `PUT /browse/{bucket}/{key...}`)
- **Depends on**: —
- **Category**: feature
- **Planned at**: commit `a24b7b9` (v4.2.0), 2026-12-17
- **Source**: upstream issue khairul169/garage-webui#27, and the leojadue and
  genebit forks (both have folder upload). Nothing is copied from them.

## Why this matters

Today the Browse tab uploads only files, picked with a file dialog, **at most
20 at a time**, all into the current folder. Uploading a site, a photo album
or a project tree means recreating every subfolder by hand and uploading each
one's files separately. There's also no drag-and-drop at all. This plan adds:

1. an **Upload folder** button that picks a folder and uploads everything in
   it, keeping its structure under the current prefix;
2. **drag-and-drop** of files and folders onto the object list;
3. one per-batch limit of **1000 files**, replacing the 20-file cap (the queue
   already runs only 3 uploads at once).

## Current state

### `src/pages/buckets/manage/browse/actions.tsx`

```tsx
  const onUploadFile = () => {
    const input = document.createElement("input");
    input.type = "file";
    input.multiple = true;

    input.onchange = (e) => {
      const files = (e.target as HTMLInputElement).files;
      if (!files?.length) {
        return;
      }

      if (files.length > 20) {
        toast.error("You can upload at most 20 files at a time");
        return;
      }

      uploadQueue.enqueue(browseName, prefix, Array.from(files));
    };
```

`Actions` returns `null` for a viewer (`!canWrite`). It renders
`CreateFolderAction` and an upload icon button.

### `src/pages/buckets/manage/browse/upload-queue.ts`

```ts
const enqueue = (bucket: string, prefix: string, files: File[]) => {
  const newItems: UploadItem[] = files.map((file) => {
    const id = nextId();
    pendingFiles.set(id, file);
    return {
      id,
      key: prefix + file.name,
      name: file.name,
      ...
```

`MAX_CONCURRENT_UPLOADS = 3`. Each item is sent by `uploadFile` (an XHR `PUT`
to `apiUrl("/browse/" + bucket + "/" + encodeObjectPath(key))`), and
`encodeObjectPath` keeps `/` separators. The upload card shows `item.name`.

### Backend

`PUT /browse/{bucket}/{key...}` already accepts nested keys (`a/b/c.txt`).
`MAX_UPLOAD_SIZE_MB` rejects an oversized file per request with a 413 before
buffering. After a write, `notifyListing` debounces directory-listing
refreshes (5 s per bucket), so a burst of uploads causes one refresh. **No
backend change is needed.**

### Drag-and-drop

None exists anywhere in `src/pages/buckets/manage/browse/` (`grep -rn
"onDrop\|dataTransfer" src/pages/buckets/manage/browse` is empty).

## Design (decided — do not reopen)

1. **One input type for the queue.** `enqueue(bucket, prefix, entries)`, where
   an entry is `{ file: File; path: string }` and `path` is relative to
   `prefix` (`"photo.jpg"` or `"album/2026/photo.jpg"`). The key is
   `prefix + path`, and the item's `name` is `path`, so the upload card shows
   where each file is going. Keep a thin `enqueueFiles(bucket, prefix,
   files)` for plain file picks (`path = file.name`) if it keeps call sites
   simple.
2. **Path safety (new pure function `uploadPaths.ts`):** `cleanRelativePath(p)`
   - splits on `/` and on `\`
   - drops empty segments
   - rejects any `.` or `..` segment or a segment with control characters
     (→ the entry is skipped and counted as "skipped")
   - joins with `/`

   A path can therefore never climb out of `prefix`, and it never produces a
   key starting with `/` or containing `//`.
3. **Skipped on purpose:** OS clutter files named exactly `.DS_Store`,
   `Thumbs.db` or `desktop.ini`. Other dotfiles are uploaded. **Empty folders
   are skipped** (S3 has no folders, and a folder with no files has nothing to
   upload). The summary toast says how many were skipped and why.
4. **Upload folder button** next to the upload button (lucide `FolderUp`,
   title "Upload folder"): a hidden `<input type="file" webkitdirectory>`.
   Each `File` carries `webkitRelativePath` (`"album/2026/photo.jpg"`), which
   **includes the picked folder's own name**. Keep it, so picking `album`
   into `docs/` creates `docs/album/...`, as dragging does.
5. **Drag-and-drop** on the Browse tab's object-list area:
   - Only when `canWrite`.
   - Show a dashed overlay while dragging: "Drop to upload to /<prefix>" (or
     "to the bucket root").
   - Read `event.dataTransfer.items` synchronously in the `drop` handler
     (`item.webkitGetAsEntry()`), because the list empties after the event
     returns.
   - Walk directories recursively with `FileSystemDirectoryReader.readEntries`,
     **calling it repeatedly until it returns an empty array** (Chrome returns
     at most 100 entries per call).
   - If `webkitGetAsEntry` is missing, fall back to `dataTransfer.files`
     (files only).
   - Ignore drags that carry no files (text, links): check
     `dataTransfer.types` includes `"Files"`.
6. **Limit:** `MAX_FILES_PER_UPLOAD = 1000` for every way in (pick files, pick
   folder, drop). Over the limit → nothing is enqueued, and an error toast
   gives the count and the limit. The walk stops counting once it passes the
   limit, so a huge tree doesn't hang the tab.
7. **Summary toast** after enqueueing: "Uploading 128 files to docs/album/"
   (or "…to the bucket root"), plus a second sentence when something was
   skipped: "Skipped 3 system files and 2 empty folders."
8. **Overwrites behave as today:** a key that already exists is overwritten,
   the same as uploading a file of the same name now. Don't add a conflict
   prompt in this plan.

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected frontend tests | `pnpm exec vitest related --run <each changed src file>` | pass |
| Typecheck / lint | `pnpm run typecheck && pnpm run lint` | clean, 0 warnings |

Use `npx --yes pnpm@9.15.9` if `pnpm` isn't on PATH, and run `pnpm install
--frozen-lockfile` first if `node_modules` is missing. Run only the affected
tests. There are no Go changes, so don't run Go tests.

## Scope

**In scope:**
- `src/pages/buckets/manage/browse/upload-queue.ts` (+ its test): the entry
  type and `enqueue`
- `src/pages/buckets/manage/browse/upload-paths.ts` (new) + test: path
  cleaning, clutter filter, the limit constant, the directory walk (written
  against small interfaces, so tests can pass fake entries)
- `src/pages/buckets/manage/browse/actions.tsx`: the folder button, and the
  new limit for file picks
- `src/pages/buckets/manage/browse/browse-tab.tsx` (or a new
  `drop-zone.tsx` it renders): drag-and-drop and the overlay
- The upload card component, **only if** it truncates `name` in a way that
  hides the path. Read it first, and change it only if needed.
- `README.md`: the Browse feature sentence

**Out of scope — do NOT touch:**
- Anything under `backend/`
- `uploadFile` / XHR mechanics, concurrency, retry and cancel
- A conflict or overwrite prompt
- Creating folder markers for empty folders

## Git workflow

- Branch: `feat/folder-upload` from `main`.
- Commits: `feat(browse): queue uploads with relative paths` (queue + paths
  module + tests), then `feat(browse): upload folders by picking or dropping
  them` (UI), each ending with the session's attribution line.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: Paths module and queue

Write `upload-paths.ts`:
- `cleanRelativePath`
- `isClutterFile(name)`
- `MAX_FILES_PER_UPLOAD`
- `collectDroppedEntries(items, limit)`, which walks
  `FileSystemEntry`-shaped objects and returns `{ entries, skippedClutter,
  skippedInvalid, emptyFolders, overLimit }`. Type it against minimal
  interfaces (`isFile`, `isDirectory`, `name`, `file(cb)`,
  `createReader().readEntries(cb)`) so tests can hand in fakes.
- `entriesFromFileList(files)` for the picker paths (uses
  `webkitRelativePath || name`).

Change `enqueue` to take entries (Design 1).

Tests:
1. `cleanRelativePath` table:
   - `a/b.txt` → `a/b.txt`
   - `/a//b.txt` → `a/b.txt`
   - `a\\b.txt` → `a/b.txt`
   - `../x` → skipped
   - `a/./b` → skipped
   - `a/../../b` → skipped
   - a segment with `\u0001` → skipped
   - `""` → skipped
2. `isClutterFile`: the three names are true; `.env` and `.gitignore` are
   false.
3. **Directory walk with fakes:**
   - nested folders produce `album/2026/a.jpg`
   - a reader that returns 100, then 100, then 30, then `[]` yields all 230
     (the repeated `readEntries` rule)
   - an empty folder is counted in `emptyFolders`
   - clutter is counted and skipped
   - the walk stops and reports `overLimit` at limit + 1 without reading
     further folders
4. `entriesFromFileList`: a `webkitRelativePath` is kept whole; without it,
   the name is used.
5. `enqueue` with entries: the keys are `prefix + path`, the names are the
   paths, and the existing queue tests still pass.

**Verify**: `pnpm exec vitest related --run src/pages/buckets/manage/browse/upload-queue.ts src/pages/buckets/manage/browse/upload-paths.ts` → pass. **Commit.**

### Step 2: UI

- `actions.tsx`:
  - add the folder button (Design 4)
  - replace the 20-file check with `MAX_FILES_PER_UPLOAD`
  - both pickers go through `entriesFromFileList` → filter → `enqueue` →
    summary toast
  - put the toast text in one small helper so both pickers and the drop zone
    say the same thing
- Drop zone per Design 5, rendered by `browse-tab.tsx` around the object list.
  Don't add an `eslint-disable`. If lint complains about the dynamic
  `webkitGetAsEntry`, type it through a small interface instead.

Tests (jsdom has `DataTransfer` only partially, so build plain objects shaped
like the event):
1. Dropping two files enqueues them under the current prefix, with the summary
   toast.
2. Dropping a folder (fake entry tree) enqueues `prefix + "folder/..."` keys.
3. A drop with `types` lacking `"Files"` does nothing.
4. A viewer gets no overlay and no enqueue.
5. Picking a folder through the input (set `files` with `webkitRelativePath`)
   enqueues with the folder name kept.
6. 1001 picked files → error toast, nothing enqueued.

**Verify**: typecheck, lint and `vitest related` on every changed file → clean. **Commit.**

### Step 3: Prove the tests can fail

One at a time, restoring after each:
1. Call `readEntries` only once → Step 1 test 3 (230 entries) fails.
2. Let `..` through `cleanRelativePath` → Step 1 test 1 fails.
3. Drop the `"Files"` type check → Step 2 test 3 fails.

Report all three. `git status --porcelain` is clean.

### Step 4: Manual check (report; don't block)

If you can run `pnpm run dev:client` against a backend with a Garage, drag a
small folder (with a subfolder and an empty folder) onto a bucket, and pick a
folder with the button. The objects should appear under the right prefixes,
and the toast should name the skipped empty folder. Say whether you ran this.

## Done criteria

- [ ] All tests pass. Step 3's mutations each failed, and were reverted.
- [ ] `git diff --stat a24b7b9..HEAD -- backend/` is empty.
- [ ] No `eslint-disable` added. Typecheck and lint are clean.
- [ ] The 20-file message is gone (`grep -rn "at most 20 files" src` is empty).

## STOP conditions

- A browser API you need is missing in jsdom in a way you can't fake with a
  plain object. Report which one; don't add a polyfill dependency.
- You find you need a backend change.
- A verification fails twice after a reasonable fix attempt.

## Maintenance notes

- `readEntries` must always be called until it returns `[]`. A single call
  silently drops everything past the first 100 entries in Chrome.
- A future "create empty folders too" option would put a `<path>/` marker
  through the existing Create Folder PUT. The walk already counts empty
  folders, so it has what it needs.
- If the backend ever gets a per-request rate limit, revisit
  `MAX_FILES_PER_UPLOAD`. The queue itself stays at 3 concurrent uploads.
