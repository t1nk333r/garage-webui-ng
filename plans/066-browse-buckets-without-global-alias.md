# Plan 066: Browse buckets that have only a local alias, or no alias at all

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Hard prerequisite**: plan 065 must have landed. This plan changes the value
> cached under its `bucketCredCacheKey`, and its eviction must keep working. If
> `grep -c bucketCredCacheKey backend/router/browse.go` returns 0, STOP.
>
> **Drift check (run first)**:
> ```
> git diff --stat 3877dfb..HEAD -- backend/router/ src/pages/buckets/
> ```
> Plans 064 and 065 touched `browse.go`, `browse_test.go` and `proxy*.go`.
> Anything else changed under those paths means the excerpts below may be
> stale. Re-check them, and STOP on a mismatch.

## Status

- **Priority**: P2
- **Effort**: M
- **Risk**: MED (touches every S3 call site, mechanically)
- **Depends on**: **065** (hard)
- **Category**: feature / bug
- **Planned at**: commit `3877dfb`, 2026-12-17
- **Source**: upstream issues khairul169/garage-webui#21, #24, #37, and the
  approaches in upstream PRs #65 and #67. Nothing is copied from those PRs.

## Why this matters

Garage's own tooling makes buckets this console can't open. `garage bucket
create` gives a global alias, but a bucket created through S3 `CreateBucket`
by an application key gets **only a local alias** (scoped to that key), and a
bucket whose aliases were removed has none. Today every `/browse`, `/search`,
`/share`, `/multipart` and `/listing` route resolves its `{bucket}` segment
with `GetBucketInfo?globalAlias=`, so these buckets show "This bucket has no
global alias, so its objects cannot be browsed". The user has to invent a
global alias, which changes the bucket's public name, just to look inside.

S3 already allows it: a request signed by key K can name a bucket by **K's
local alias** for it. All the backend has to do is pick that key and send that
name.

## Current state

### Backend — the lookup, `getBucketCredentials` (`backend/router/browse.go`)

After plan 065:

```go
func getBucketCredentials(cluster *utils.Cluster, bucket string) (aws.CredentialsProvider, error) {
	cacheKey := bucketCredCacheKey(cluster.ID, bucket)
	...
	body, err := cluster.Fetch("/v2/GetBucketInfo?globalAlias="+url.QueryEscape(bucket), &utils.FetchOptions{})
	...
	for _, k := range bucketData.Keys {
		if !k.Permissions.Read || !k.Permissions.Write {
			continue
		}
		body, err := cluster.Fetch(fmt.Sprintf("/v2/GetKeyInfo?id=%s&showSecretKey=true", k.AccessKeyID), ...)
		...
		found = true
		break
	}
```

`schema.KeyElement` (`backend/schema/bucket.go`) already carries
`BucketLocalAliases []string`. Garage returns, per key attached to the bucket,
that key's local aliases for it.

### Backend — the call sites

`getS3Client(cluster, bucket)` / `getS3ClientForEndpoint(...)` return only a
client, and every handler then passes the **path segment** as the S3 bucket:
`aws.String(bucket)`. There are 18 such sites in non-test code (`grep -rn
"aws.String(bucket)" backend --include=*.go | grep -v _test`) across
`browse.go`, `listing.go` and `listing_refresher.go`, plus two test callers
(`listing_test.go:399`, `listing_theme_test.go:129`).

### Frontend

- `src/pages/buckets/manage/page.tsx`: `const name = data?.globalAliases?.[0]`,
  a warning alert when it's missing, and
  `BucketContext.Provider value={{ bucket: data, refetch, bucketName: name || "" }}`.
- `bucketName` from the context is used for **two different things**:
  - **Data-plane routes** (must work without a global alias): browse
    list/get/put/delete/bulk delete, download token and archive, search, share
    (presign), multipart list/abort, object-exists probe, the upload queue, and
    the `["browse", …]` / `["multipart", …]` query keys.
  - **Website addressing** (needs a global alias, because Garage's website
    endpoint resolves only global aliases): `getBucketWebsiteBaseUrl`,
    `getPublicAccess` / `getBucketWebsiteObjectUrl` in `src/lib/website.ts`,
    `overview-website-access.tsx`, `overview-directory-listing.tsx` and its
    confirm dialog, and the website half of `share-dialog.tsx`.
- `bucket-table.tsx:106`: `const canBrowse = (bucket.globalAliases?.length ?? 0) > 0;`

## Design (decided — do not reopen)

1. **The `{bucket}` segment accepts a bucket ID too.** A Garage bucket ID is 64
   lowercase hex characters, and an S3 bucket name is at most 63 characters, so
   `isBucketID(s)` (`len(s) == 64` and all `[0-9a-f]`) is unambiguous. ID →
   `GetBucketInfo?id=`. Anything else → `GetBucketInfo?globalAlias=` exactly as
   today. Existing URLs, share links, listing pages and bookmarks don't change.
2. **One resolver returns both halves.** Replace `getBucketCredentials` with:
   ```go
   type bucketTarget struct {
   	Creds aws.CredentialsProvider
   	Name  string // the bucket name to send to S3 for these credentials
   }
   func resolveBucket(cluster *utils.Cluster, segment string) (bucketTarget, error)
   ```
   Cache the whole `bucketTarget` under `bucketCredCacheKey(cluster.ID,
   segment)` for one hour. Plan 065's two eviction paths keep working
   unchanged.
3. **Key and name choice**, among keys with read **and** write (today's rule):
   - Addressed by global alias → first such key, `Name = segment` (today's
     behavior, byte for byte).
   - Addressed by ID, and the bucket has a global alias →
     `Name = GlobalAliases[0]`, first such key.
   - Addressed by ID, no global alias → the first read-write key whose
     `BucketLocalAliases` is non-empty, `Name = BucketLocalAliases[0]`.
     Fetch `GetKeyInfo?showSecretKey=true` **only for the chosen key**, never
     for each candidate.
   - None qualifies → the existing "no access key with read and write…" error,
     extended to name the missing piece: "…; a bucket without a global alias
     also needs that key to have a local alias for it".
4. **Call sites:** `getS3Client` / `getS3ClientForEndpoint` return
   `(*s3.Client, string, error)`. The string is `target.Name`. Each handler
   replaces `aws.String(bucket)` with `aws.String(s3Bucket)` (pick one variable
   name and use it everywhere). The path segment stays what URLs, cache keys,
   `browseObjectURL`, download tokens and `notifyListing` use. **Only the value
   sent to S3 changes.**
5. **Directory listings stay global-alias only.** They exist to be served by
   Garage's website endpoint. `Listing.Enable` refuses with **400** "directory
   listings need a global alias; add one in the Overview tab" when the bucket
   has no global alias. `GetStatus` and `Disable` work as usual (they'll find
   no root page). The refresher needs no change: for a bucket that can't be
   enabled, its root HEAD returns 404 and the run is a no-op. Confirm that with
   a test, not by changing it.
6. **Frontend:** the context gains `browseName = globalAliases[0] ?? bucket.id`
   and keeps `bucketName = globalAliases[0] ?? ""`. Every data-plane use
   switches to `browseName`, and every website use stays on `bucketName`, so
   with no global alias the website URLs are absent, exactly as now. The
   "cannot be browsed" alert becomes an info note: "This bucket has no global
   alias. You can browse it, but it can't be served as a website or have
   directory listings until you add one." The bucket table's Browse link shows
   for every bucket.

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected Go tests | `cd backend && go test -race ./router/` | `ok` |
| Go gates | `cd backend && gofmt -l . && go vet ./... && go build ./...` | no output |
| Affected frontend tests | `pnpm exec vitest related --run <each changed src file>` | all pass |
| Typecheck / lint | `pnpm run typecheck && pnpm run lint` | clean, 0 warnings |
| CI scope | `git diff --name-only --no-renames main \| .github/scripts/go-affected.sh \| xargs -r go -C backend test -race` | `ok` |

Run only affected tests (user rule).

## Scope

**In scope:**
- `backend/router/browse.go`, `listing.go`, `listing_refresher.go`: the
  resolver, the client helpers, and the mechanical `aws.String` swap
- `backend/router/browse_test.go`, `listing_test.go`, `listing_theme_test.go`:
  the updated callers and new tests. Extend `newS3Fixture` so a test can
  choose the bucket's global aliases and each key's local aliases. Keep the
  default exactly as now (one global alias, one RW key) so existing tests
  don't change.
- `src/pages/buckets/manage/context.ts`, `page.tsx`, and the data-plane files
  that read `bucketName` (listed under Current state), switched to
  `browseName`
- `src/pages/buckets/components/bucket-table.tsx`: `canBrowse`
- `src/pages/buckets/bucket-name.ts`: update the doc comment that says such a
  bucket "cannot be browsed"
- `src/pages/buckets/manage/hooks.ts`: the `useObjectExists` comment ("every
  /browse route" takes the global alias)
- Tests next to each changed frontend file
- `CLAUDE.md`: the paragraph "Buckets are addressed by global alias, not ID,
  in the browse/S3 path…". Rewrite it to describe Design 1–3 and 5.

**Out of scope — do NOT touch:**
- `src/lib/website.ts` and the website/listing components' use of `bucketName`
- `proxy.go`, `admin_clusters.go`, the plan 065 eviction code
- The download-token format
- Which permission a key needs (read and write stays the rule)

## Git workflow

- Branch: `feat/browse-without-global-alias` from `main` (with 065 merged).
- Commits: (1) `refactor(browse): return the S3 bucket name with the client`,
  the mechanical swap with no behavior change, whose tests must pass unchanged;
  (2) `feat(browse): open buckets by ID through a local alias`;
  (3) `feat(buckets): browse buckets without a global alias`, the frontend.
  Each ends with the session's attribution line.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: Mechanical refactor, no behavior change

Change `getS3Client` / `getS3ClientForEndpoint` to also return the S3 bucket
name. For now it's just the segment, because the resolver comes in Step 2.
Update all 18 call sites and the two test callers.

**Verify**: `cd backend && gofmt -l . && go vet ./... && go build ./... && go test -race ./router/` → clean and `ok`. **Commit.**
Also: `grep -rn "aws.String(bucket)" backend --include=*.go | grep -v _test` → no output.

### Step 2: The resolver

Add `isBucketID` and `bucketTarget`, and replace `getBucketCredentials` with
`resolveBucket` per Design 2–3. Keep the cluster-and-bucket comment about
cache keying.

Tests (fixture extended as in Scope), each with a bucket name unique to the
test:
1. **Global alias, unchanged:** segment = alias → S3 requests go to
   `/<alias>/…`, signed with the RW key.
2. **ID with a global alias:** segment = the 64-hex ID → S3 path uses the
   global alias.
3. **ID, local alias only:** bucket has no global alias, and two keys: key A is
   read-only with local alias `a-name`, key B is read-write with local alias
   `b-name`. → S3 path is `/b-name/…`, the request's credential scope names
   key B, and `GetKeyInfo` was fetched **only** for B.
4. **ID, RW key without a local alias, and another RW key with one** → picks
   the one with the alias.
5. **ID, no alias anywhere** → error, and the message mentions the local alias.
6. **`isBucketID` table:** a 64-hex string → true; 63 or 65 chars → false;
   uppercase hex → false; a 64-char string with a `g` → false.
7. **The cache holds the name:** two requests by ID → one `GetBucketInfo`, and
   both hit `/b-name/`.
8. **Plan 065 still works:** a 403 on an ID-addressed bucket evicts its entry
   (one more `GetKeyInfo` on the next request).

**Verify**: `cd backend && go test -race ./router/ -run 'Resolve|IsBucketID|LocalAlias' -v` → PASS.

### Step 3: Listings stay global-alias only

`Listing.Enable` → 400 for an ID segment whose bucket has no global alias.
Get that from the resolver's `GetBucketInfo`; don't add a second lookup. If the
resolver doesn't expose it, add a `HasGlobalAlias bool` to `bucketTarget`.
Tests: Enable on such a bucket → 400, no S3 writes recorded. A refresher run
for it → no writes, no error logged as a failure.

**Verify**: `cd backend && go test -race ./router/ -run Listing -v` → PASS. **Commit** (Steps 2–3).

### Step 4: Frontend

- `context.ts`: add `browseName: string`.
- `page.tsx`: provide `browseName`, and replace the warning alert with the
  info note from Design 6.
- Switch every data-plane `bucketName` to `browseName`. Go file by file
  through the list under Current state. For each remaining `bucketName`, be
  able to say it's a website use.
- `bucket-table.tsx`: link Browse for every bucket, through the ID when there's
  no global alias. Check how the row builds its link today and keep the same
  route.
- Tests: a page test showing a local-alias-only bucket renders the Browse tab
  without the old warning, and its listing query hits `/browse/<64-hex id>`;
  the share dialog for such a bucket offers the presigned link but no website
  URL; the bucket-table row links to Browse.

**Verify**: `pnpm run typecheck && pnpm run lint`, then `pnpm exec vitest related --run` with every changed `src/` file → all pass. **Commit.**

### Step 5: Prove the tests can fail

One mutation at a time, restoring after each:
1. In `resolveBucket`, always use `segment` as `Name` → Step 2 case 3 fails.
2. Switch `browseName` back to `bucketName` in `object-list.tsx` → the Step 4
   listing test fails.

Report both. Confirm `git status --porcelain` is clean.

### Step 6: Live check (report; don't block)

On a local Garage: `garage key create app`, then create a bucket **through
S3** with that key (`aws s3 mb s3://only-local --endpoint-url …`), then `garage
bucket allow --read --write only-local --key app`. Open Buckets: the bucket
shows as `only-local`, Browse opens it, and upload, download, delete and the
media viewer work. Its Overview shows the info note, and the directory-listing
switch can't be turned on. Say whether you ran this.

## Done criteria

- [ ] All listed tests pass. Step 5's mutations each failed, and were reverted.
- [ ] `grep -rn "aws.String(bucket)" backend --include=*.go | grep -v _test` → empty.
- [ ] No `GetBucketInfo?globalAlias=` call remains outside `resolveBucket`.
- [ ] `src/lib/website.ts` is unchanged (`git diff 3877dfb..HEAD -- src/lib/website.ts` is empty).
- [ ] Typecheck and lint are clean. `CLAUDE.md`'s global-alias paragraph is rewritten.

## STOP conditions

- Garage's `GetBucketInfo` response doesn't include `bucketLocalAliases` per
  key on the version you test against. Report the version and the response
  shape.
- A website-facing feature (website URL, listing page, public access badge)
  would start showing a URL built from a bucket ID.
- You need a second admin lookup per request beyond what's cached.
- You're about to change the key-permission rule (read and write).
- A verification fails twice after a reasonable fix attempt.

## Maintenance notes

- A new data-plane route must take the segment, call `getS3Client`, and send
  the returned name to S3, never the segment.
- A new website-facing feature must use `bucketName` (global alias or empty)
  and hide itself when it's empty.
- If Garage ever lets a website be served through a local alias, Design 5 is
  the place to revisit.
