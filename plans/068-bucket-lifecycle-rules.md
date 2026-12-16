# Plan 068: Lifecycle rules: expire objects and clean up unfinished uploads

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Drift check (run first)**:
> ```
> git diff --stat 2a28e03..HEAD -- backend/router/browse.go backend/router/router.go src/pages/buckets/manage/overview/
> ```
> Then confirm the "Current state" excerpts match. On a mismatch, STOP.

## Status

- **Priority**: P2
- **Effort**: M
- **Risk**: MED (a lifecycle rule permanently deletes data)
- **Depends on**: —. Plan 069 (CORS) depends on **this** plan's owner-key
  resolver (Step 1).
- **Category**: feature
- **Planned at**: commit `2a28e03` (v4.1.0), 2026-12-17
- **Source**: upstream issues khairul169/garage-webui#51 and #25, and the
  leojadue fork's lifecycle page. Nothing is copied from either.

## Why this matters

Garage supports S3 lifecycle rules. The two that matter most are **deleting
objects after N days or on a date** (logs, backups, temporary uploads) and
**aborting unfinished multipart uploads** (a failed large upload otherwise
keeps its parts, and their disk space, forever). Today the only way to set
either is to hand-write XML and send it with the `aws` CLI. This plan adds a
Lifecycle card to the bucket's Overview tab that lists, adds, edits, enables,
disables and removes rules.

## What Garage supports (checked in Garage's `main-v2` source, 2026-12-17)

- **Endpoints:** `GetBucketLifecycleConfiguration`,
  `PutBucketLifecycleConfiguration`, `DeleteBucketLifecycle`. All three are
  **owner** endpoints (`src/api/s3/router.rs`, `is_implemented_owner`). The
  signing key needs the **Owner** permission on the bucket, even to read the
  rules. A read-write key gets 403.
- **Actions:** only `Expiration` (with `Days` **or** `Date`, never both;
  `ExpiredObjectDeleteMarker` unsupported) and
  `AbortIncompleteMultipartUpload` (`DaysAfterInitiation`). Everything else
  needs versioning or storage classes, which Garage doesn't have.
- **Filter** (`src/api/common/xml/lifecycle.rs`): `Prefix`,
  `ObjectSizeGreaterThan`, `ObjectSizeLessThan`. More than one condition
  **must** be wrapped in `<And>`, and a lone condition must **not** be. A
  `Prefix` directly on the rule (the deprecated form) is rejected.
- **Status:** `Enabled` / `Disabled`.
- **Date:** midnight only. `2026-12-31T00:00:00Z` or `2026-12-31` parse, and
  any other time of day is rejected (`parse_lifecycle_date`).
- **When it runs:** a lifecycle worker runs **once a day at midnight**, UTC
  unless Garage's `use_local_tz` is set (`src/model/s3/lifecycle_worker.rs`).
  A new rule does nothing until the next midnight.
- **No versioning:** an expired object is gone. There's no delete marker and
  no recovery.
- `GetBucketLifecycleConfiguration` on a bucket with no rules answers with
  error code `NoSuchLifecycleConfiguration` (404).

## Current state

### Credentials only come as read-write

`backend/router/browse.go`. `resolveBucket(cluster, segment)` picks the first
key with **read and write** (and, for a bucket with no global alias, a local
alias). `getS3ClientForEndpoint` builds the client with that key and adds
`forgetRefusedCredentials(cluster.ID, bucket)`, which evicts
`bucketCredCacheKey(cluster.ID, bucket)` on a 403 / `NoSuchBucket`.
`ProxyHandler` (`proxy.go`) evicts every `"key:<clusterID>:"` entry after a
successful key or alias change. A read-write key that isn't also owner can't
call any lifecycle endpoint.

### Overview tab

`src/pages/buckets/manage/overview/overview-tab.tsx` lays out a two-column grid:
a "Summary" card (`AliasesSection`, `WebsiteAccessSection`, `QuotaSection`)
and a "Usage" card (`MultipartUploadsSection`). Sections read
`useBucketContext()` (`bucket`, `bucketName`, `browseName`) and `useAuth()`
(`canWrite` is false for a viewer).

### Viewer boundary

`middleware.isViewerAllowed` lets a viewer make any GET (minus a few carve-outs)
and refuses PUT/DELETE. A new `GET /lifecycle/{bucket}` is viewer-readable and
`PUT` is admin-only, with **no middleware change**.

### Routes

`backend/router/router.go` registers `/browse`, `/multipart`, `/share`,
`/search`, `/listing` and others before the catch-all `ProxyHandler`.

## Design (decided — do not reopen)

1. **Owner-key resolution, shared with plan 069.** Generalize `resolveBucket`
   with a need:
   ```go
   type keyNeed int
   const (
   	needReadWrite keyNeed = iota // object reads and writes (today's rule)
   	needOwner                    // bucket configuration: lifecycle, CORS
   )
   func resolveBucket(cluster *utils.Cluster, segment string, need keyNeed) (bucketTarget, error)
   ```
   `needOwner` picks the first key with `Permissions.Owner` (read/write not
   required). For a bucket with no global alias, that key also needs a local
   alias, exactly as for `needReadWrite`. The cache key is
   `bucketCredCacheKey(cid, segment)` for read-write and
   `bucketCredCacheKey(cid, segment) + "#owner"` for owner. `#` can't occur in
   a bucket name or ID, so the proxy's `"key:<cid>:"` prefix eviction covers
   both. `forgetRefusedCredentials` takes the **cache key** instead of
   `(clusterID, bucket)`. Add `getS3OwnerClient(cluster, segment) (*s3.Client,
   string, error)` beside `getS3Client`. Every existing caller keeps
   `needReadWrite`, with no behavior change. No owner key → an error whose
   message says what to do: "no access key with Owner permission is assigned
   to bucket %q; give a key Owner permission in the Permissions tab to manage
   lifecycle rules and CORS".
2. **Our own JSON, not XML passthrough.** The frontend never sees S3 XML.
   ```jsonc
   // GET /lifecycle/{bucket} → 200 always, like GET /listing
   { "available": true, "reason": "", "rules": [Rule, ...] }
   // available=false + reason when there's no owner key (rules: [])
   // PUT /lifecycle/{bucket}  body: { "rules": [Rule, ...] } → 200 { "rules": [...] }
   // Rule:
   { "id": "logs-90d", "enabled": true,
     "prefix": "logs/", "sizeGreaterThan": null, "sizeLessThan": null,
     "expirationDays": 90, "expirationDate": null,   // at most one; "YYYY-MM-DD"
     "abortUploadsAfterDays": 7 }
   ```
   `PUT` replaces the whole configuration (that's how S3 works). `rules: []`
   → `DeleteBucketLifecycle`. `NoSuchLifecycleConfiguration` on GET →
   `rules: []`.
3. **The backend validates before Garage does**, with plain messages (400):
   - at least one action per rule (`expirationDays`, `expirationDate` or
     `abortUploadsAfterDays`)
   - days are integers from 1 to 36500
   - not both `expirationDays` and `expirationDate`
   - the date parses as `YYYY-MM-DD`
   - sizes are ≥ 0, and `sizeGreaterThan < sizeLessThan` when both are set
   - IDs are unique and at most 255 characters. An empty ID is filled
     server-side with `rule-<n>`.
   - at most 1000 rules
   - the request body is capped (`http.MaxBytesReader`, 1 MiB)
4. **Filter serialization follows Garage's rule exactly:** zero conditions →
   `Filter{Prefix: ""}` (whole bucket); one condition → that field directly;
   two or more → `Filter{And: {...}}`. On GET, flatten either form back into
   the flat JSON rule. Use `types.LifecycleRule` /
   `types.LifecycleRuleFilter` / `types.LifecycleRuleAndOperator` from the
   SDK, and send the date as `time.Time` at 00:00:00 UTC.
5. **UI:** a new full-width "Lifecycle rules" card **below** the Overview
   grid (not inside Summary, which is already long).
   - A table, one row per rule. Each row shows its name, an
     enabled/disabled badge, "Applies to" (a prefix, a size range, or "Whole
     bucket"), "Then" ("Delete objects 90 days after upload" / "Delete
     objects on 2026-12-31" / "Abort unfinished uploads after 7 days"), and
     edit and remove buttons.
   - **Add rule** opens a dialog (react-hook-form + zod, like the other
     forms) with: name (optional), enabled, prefix, min size and max size (in
     MB, converted to bytes), expiration (None / After N days / On a date),
     and abort unfinished uploads after N days (toggle and number).
   - A one-line note under the card title: "Garage runs these rules once a
     day at midnight. Deleted objects cannot be recovered."
   - **Saving any rule set that contains an enabled expiration** shows a
     confirm dialog first. It names each such rule's scope and says matching
     objects are deleted permanently at the next daily run.
   - Viewers (`!canWrite`) see the table without the add, edit and remove
     buttons.
   - `available: false` → the card shows `reason` and no table, with a link
     to the Permissions tab.
6. **Audit:** nothing to add. Every PUT already goes through the audit log
   middleware.

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected Go tests | `git diff --name-only --no-renames main \| .github/scripts/go-affected.sh \| xargs -r go -C backend test -race` | `ok` |
| Go gates | `cd backend && gofmt -l . && go vet ./... && go build ./...` | no output |
| Affected frontend tests | `pnpm exec vitest related --run <each changed src file>` | pass |
| Typecheck / lint | `pnpm run typecheck && pnpm run lint` | clean, 0 warnings |

If `pnpm` isn't on PATH, use `npx --yes pnpm@9.15.9`. Run only the affected
tests.

## Scope

**In scope:**
- `backend/router/browse.go`: `keyNeed`, `resolveBucket` signature,
  `forgetRefusedCredentials` taking a cache key, `getS3OwnerClient`
- `backend/router/lifecycle.go` (new): `type Lifecycle struct{}`, `Get`, `Put`,
  JSON↔SDK conversion, validation
- `backend/router/lifecycle_test.go` (new), `browse_test.go` (resolver cases,
  plus fixture support for lifecycle requests and key permissions)
- `backend/router/router.go`: `GET /lifecycle/{bucket}`, `PUT /lifecycle/{bucket}`
- `src/pages/buckets/manage/overview/lifecycle-rules.tsx` (new), plus its
  dialog and tests; `overview-tab.tsx` to mount it; `hooks.ts` /
  `types.ts` / `schema.ts` under `src/pages/buckets/manage/`
- `README.md`: one sentence in the feature list
- `CLAUDE.md`: in the S3 API sentence, mention `needOwner` /
  `getS3OwnerClient` for bucket configuration

**Out of scope — do NOT touch:**
- `middleware/auth.go` (the viewer boundary already fits)
- `proxy.go` (its prefix eviction already covers `#owner`)
- Versioning, storage classes, tag filters, `ExpiredObjectDeleteMarker`
- CORS (plan 069)

## Git workflow

- Branch: `feat/bucket-lifecycle-rules` from `main`.
- Commits:
  1. `refactor(browse): resolve owner keys for bucket configuration`, with
     resolver tests and no behavior change for existing callers
  2. `feat(lifecycle): read and replace bucket lifecycle rules`, the backend
  3. `feat(buckets): manage lifecycle rules from the Overview tab`, the UI

  Each ends with the session's attribution line.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: Owner keys (Design 1)

Refactor per Design 1. Every existing call becomes `needReadWrite`. Extend
`newS3Fixture` so a test can give a key `Owner` (default: read+write, not
owner, so existing tests are unchanged).

Tests:
1. `needOwner` picks the owner key when the RW key isn't owner. `GetKeyInfo`
   is fetched only for it.
2. `needOwner` with no owner key → the error text mentions "Owner permission".
3. A bucket with no global alias: an owner key without a local alias is
   skipped for one that has one.
4. The two needs cache separately: one `needReadWrite` and one `needOwner`
   resolution → two cache entries, `...:<seg>` and `...:<seg>#owner`.
5. A 403 through the owner client evicts only the `#owner` entry.
6. A proxied `DenyBucketKey` (plan 065's path) evicts both.

**Verify**: `cd backend && go test -race ./router/ -run 'Resolve|Owner|Evict|Proxy' -v` → PASS. Run the full affected Go command, then **commit**.

### Step 2: Backend lifecycle endpoints

`lifecycle.go` per Design 2–4. `Get` returns `available: false` (still
200) when owner resolution fails. Any other error goes through
`utils.ResponseError`. `Put` decodes with a 1 MiB cap, validates, converts,
then calls `PutBucketLifecycleConfiguration`, or `DeleteBucketLifecycle` for an
empty list. It answers with the rules read back by a fresh
`GetBucketLifecycleConfiguration`, so the UI shows what Garage stored. Map an
S3 `InvalidArgument` / `MalformedXML` / 400 from Garage to 400 with Garage's
message.

The fake S3 must handle `?lifecycle` for GET/PUT/DELETE: store the raw XML on
PUT, return it on GET, and return `NoSuchLifecycleConfiguration` when empty.

Tests (`lifecycle_test.go`):
1. A GET with no configuration → `{available: true, rules: []}`.
2. **Round trip:** PUT two rules, one with prefix only and expiration days,
   one with prefix + size range + abort days + disabled. Then GET returns them
   equal.
3. **Filter shapes**, asserted on the XML the fake received: zero conditions
   → `<Filter><Prefix></Prefix></Filter>`; one → no `<And>`; two or more →
   `<And>`.
4. The date is sent as `2026-12-31T00:00:00Z`.
5. Validation table → 400 for: no action; days 0; days 36501; both days and
   date; a bad date; `sizeGreaterThan >= sizeLessThan`; duplicate IDs; an ID of
   256 characters; 1001 rules; a body over 1 MiB. None of these reach S3 (the
   fake saw no PUT).
6. `rules: []` → the fake saw `DELETE ?lifecycle`.
7. No owner key → GET is `available: false` with the reason; PUT → an error
   status, and the fake saw nothing.
8. A viewer: GET is allowed and PUT is refused. Assert through the real
   middleware chain the way other viewer tests do (`isViewerAllowed`).

**Verify**: `cd backend && go test -race ./router/ -run Lifecycle -v` → PASS. **Commit.**

### Step 3: UI

Per Design 5. Hooks: `useLifecycle(browseName)` (query key `["lifecycle",
browseName]`) and `useUpdateLifecycle(browseName, options)`. Use `browseName`,
since lifecycle is data-plane and works without a global alias.

Tests:
1. Rules render with readable "Applies to" and "Then" text.
2. Adding a rule with an expiration shows the confirm dialog; confirming
   sends the PUT with the full list.
3. Adding a rule with only an abort action saves without a confirm.
4. Toggling a rule's enabled flag sends the full list with that flag
   flipped.
5. Removing the last rule sends `rules: []`.
6. A viewer sees no add, edit or remove controls.
7. `available: false` shows the reason and a Permissions link.
8. The form refuses no action, and both days and date (zod, before any
   request).

**Verify**: typecheck, lint and `vitest related` → clean. **Commit.**

### Step 4: Prove the tests can fail

One at a time, restoring after each:
1. Always wrap the filter in `<And>` → Step 2 test 3 fails.
2. Drop the "no action" validation → Step 2 test 5 fails for that row.
3. Skip the confirm dialog → Step 3 test 2 fails.

Report all three. `git status --porcelain` is clean.

### Step 5: Live check (report; don't block)

Against a local Garage (`garage bucket allow --owner --read --write <b> --key
<k>`): add a rule "expire `tmp/` after 1 day, abort uploads after 1 day",
reload, and see it listed. `aws s3api get-bucket-lifecycle-configuration`
shows the same. Remove it and confirm the GET is empty. Say whether you ran
this.

## Done criteria

- [ ] All tests pass. Step 4's mutations each failed, and were reverted.
- [ ] Existing browse, listing and share tests pass unchanged after Step 1.
- [ ] `git diff --stat` lists only in-scope files.
- [ ] Typecheck, lint and Go gates are clean.

## STOP conditions

- Garage rejects the SDK's request (a checksum header, the date format, an
  empty `<Prefix/>`) in a way the fake didn't predict. Report the exact
  Garage error.
- You'd need the read-write key to call a lifecycle endpoint, or you'd need to
  grant a key Owner on the user's behalf. Never do either.
- You're about to add a rule type Garage doesn't support.
- A verification fails twice after a reasonable fix attempt.

## Maintenance notes

- The `#owner` suffix is part of the cache-key contract. If the key format
  ever changes, the proxy's prefix eviction must still cover both.
- Plan 069 reuses `getS3OwnerClient` and the GET-returns-`available` pattern.
- If Garage adds versioning, `ExpiredObjectDeleteMarker` and noncurrent-version
  rules become possible. Revisit Design 3 then.
