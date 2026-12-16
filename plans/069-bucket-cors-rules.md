# Plan 069: CORS rules, so browser apps can use a bucket directly

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Hard prerequisite**: plan 068 must have landed. This plan uses its
> `getS3OwnerClient` and the owner-key resolution. If
> `grep -c getS3OwnerClient backend/router/browse.go` returns 0, STOP.
>
> **Drift check (run first)**:
> ```
> git diff --stat 2a28e03..HEAD -- backend/router/ src/pages/buckets/manage/overview/
> ```
> Plan 068's files are expected. Anything else means re-check the excerpts.

## Status

- **Priority**: P3
- **Effort**: S–M
- **Risk**: LOW
- **Depends on**: **068** (hard)
- **Category**: feature
- **Planned at**: commit `2a28e03` (v4.1.0), 2026-12-17
- **Source**: upstream issue khairul169/garage-webui#14 and PR #42 (CORS for
  presigned uploads and downloads from the browser). Nothing is copied from the
  PR.

## Why this matters

A web app that uploads straight to Garage with a presigned URL, or `fetch`es
objects from another origin, needs the bucket to answer CORS preflights.
Without a CORS configuration, Garage refuses them and the browser blocks the
request. Today the only way to set one is the `aws` CLI with a hand-written
JSON or XML document. This plan adds a CORS card to the bucket's Overview tab.

This is **not** about the console itself. The console never talks to S3 from
the browser (the backend does), so it needs no CORS on any bucket. Say so in
the UI so nobody adds `*` thinking the console needs it.

## What Garage supports (checked in Garage's `main-v2` source, 2026-12-17)

- **Endpoints:** `GetBucketCors`, `PutBucketCors` and `DeleteBucketCors`, all
  implemented, and all **owner** endpoints (`src/api/s3/router.rs`). The key
  needs the Owner permission, even to read.
- **Rule fields:** `ID`, `AllowedOrigins`, `AllowedMethods`, `AllowedHeaders`,
  `ExposeHeaders`, `MaxAgeSeconds`. Origins and headers may contain `*`
  wildcards (`https://*.example.com`), and a method may be `*`
  (`src/api/common/cors.rs`).
- **Where it applies:** CORS rules are applied to the bucket's S3 API requests
  and to its website endpoint (`handle_options_for_bucket`).
- With no configuration, `GetBucketCors` answers error code
  `NoSuchCORSConfiguration` (404).

## Current state (after plan 068)

- `getS3OwnerClient(cluster, segment)` returns an owner-keyed client and the S3
  bucket name, cached under `...#owner` and evicted like the read-write key.
- `backend/router/lifecycle.go` is the pattern to follow: GET always 200 with
  `{available, reason, ...}`, PUT replaces the whole configuration with an
  empty list meaning delete, validation before Garage, a body cap, and a
  read-back after the write.
- The Overview tab has the Lifecycle card below the grid. The CORS card goes
  directly under it.
- The viewer boundary needs no change: GET is viewer-readable, and PUT is
  admin-only.

## Design (decided — do not reopen)

1. **API:**
   ```jsonc
   // GET /cors/{bucket} → 200 { "available": true, "reason": "", "rules": [Rule] }
   // PUT /cors/{bucket} body { "rules": [Rule] } → 200 { "rules": [...] }  ([] → DeleteBucketCors)
   // Rule:
   { "id": "uploads", "allowedOrigins": ["https://app.example.com"],
     "allowedMethods": ["GET", "PUT", "HEAD"], "allowedHeaders": ["*"],
     "exposeHeaders": ["ETag"], "maxAgeSeconds": 3600 }  // maxAgeSeconds may be null
   ```
2. **Validation** (400, plain messages, nothing sent to Garage):
   - at least one origin and one method per rule
   - methods ⊆ {`GET`, `PUT`, `POST`, `DELETE`, `HEAD`}, uppercased
     server-side. Don't accept `*` from this UI; the five checkboxes cover it.
   - each origin is `*`, or a URL-shaped string with a scheme and host, with at
     most one `*`, no path, no whitespace
   - each header name is token characters or `*`
   - `maxAgeSeconds` is from 0 to 86400 or null
   - IDs are unique and at most 255 characters (empty → `rule-<n>`)
   - at most 100 rules (S3's limit)
   - body capped at 1 MiB
3. **UI:** a "CORS" card under Lifecycle.
   - **Subtitle:** "Lets web pages on other sites read or upload to this
     bucket from the browser. The console itself doesn't need this."
   - **Table:** origins, methods as badges, and edit and remove buttons.
   - **Add rule** opens a dialog with: origins (one per line), method
     checkboxes, allowed headers (one per line, default `*`), expose headers
     (one per line, default `ETag`), max age.
   - **Presets** in the dialog prefill the form, they don't save it:
     - "Browser uploads": the origin the user types; GET, PUT, POST, HEAD;
       headers `*`; expose `ETag`; max age 3600
     - "Read from any site": origin `*`; GET, HEAD; headers `*`; max age
       86400
   - **Warning** shown inside the dialog (never blocking) when a rule has
     origin `*` together with PUT, POST or DELETE: "Any website can send these
     requests. They still need valid credentials or a presigned URL, but
     consider listing your app's origin instead."
   - Viewers see the table only. `available: false` shows the reason and a
     Permissions link.

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected Go tests | `git diff --name-only --no-renames main \| .github/scripts/go-affected.sh \| xargs -r go -C backend test -race` | `ok` |
| Go gates | `cd backend && gofmt -l . && go vet ./... && go build ./...` | no output |
| Affected frontend tests | `pnpm exec vitest related --run <each changed src file>` | pass |
| Typecheck / lint | `pnpm run typecheck && pnpm run lint` | clean |

Use `npx --yes pnpm@9.15.9` if `pnpm` isn't on PATH. Run only the affected
tests.

## Scope

**In scope:**
- `backend/router/cors.go` and `cors_test.go` (new). Don't confuse the file
  with anything in `middleware/`. The console's own requests are same-origin,
  and none of this touches them.
- `backend/router/router.go`: `GET /cors/{bucket}`, `PUT /cors/{bucket}`
- `backend/router/browse_test.go`: fixture support for `?cors`
- `src/pages/buckets/manage/overview/cors-rules.tsx` (new), plus its dialog and
  tests; `overview-tab.tsx`; `hooks.ts` / `types.ts` / `schema.ts` under
  `src/pages/buckets/manage/`
- `README.md`: one sentence in the feature list

**Out of scope — do NOT touch:**
- `browse.go`'s resolver (plan 068 owns it), `proxy.go`, `middleware/`
- Any CORS headers on the console's own responses
- Lifecycle code, except to share a small helper if one obviously fits. In
  that case move it to a shared file rather than importing across handlers
  awkwardly.

## Git workflow

- Branch: `feat/bucket-cors-rules` from `main` (with 068 merged).
- Commits: `feat(cors): read and replace bucket CORS rules` (backend) and
  `feat(buckets): manage CORS rules from the Overview tab` (UI), each ending
  with the session's attribution line.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: Backend

`cors.go` per Design 1–2, following `lifecycle.go`'s structure: GET maps
`NoSuchCORSConfiguration` to `rules: []` and a missing owner key to
`available: false`; PUT validates, converts to `types.CORSRule`, calls
`PutBucketCors` (or `DeleteBucketCors` for `[]`), then reads back.

Teach the fake S3 `?cors` GET/PUT/DELETE: store the raw XML, return it, and
`NoSuchCORSConfiguration` when empty.

Tests:
1. A GET with nothing set → `available: true, rules: []`.
2. **Round trip** of two rules, including a null `maxAgeSeconds` and a
   wildcard-subdomain origin.
3. The XML the fake received has one `<CORSRule>` per rule, with repeated
   `<AllowedOrigin>` / `<AllowedMethod>` elements.
4. Methods arrive uppercased (`get` → `GET`).
5. Validation table → 400 with no S3 call: no origin; no method; method
   `PATCH`; method `*`; origin `example.com` (no scheme); origin
   `https://a.com/path`; origin with two `*`; header `bad header`;
   `maxAgeSeconds` 86401; duplicate IDs; 101 rules; body over 1 MiB.
6. `[]` → `DELETE ?cors`.
7. No owner key → GET is `available: false`; PUT is an error with no S3 call.
8. A viewer can GET but not PUT (through the middleware chain).

**Verify**: `cd backend && go test -race ./router/ -run Cors -v` → PASS. Run the affected Go command, then **commit**.

### Step 2: UI

Per Design 3. `useCors(browseName)` (key `["cors", browseName]`) and
`useUpdateCors(browseName, options)`.

Tests:
1. Rules render origins and method badges.
2. The "Browser uploads" preset fills the form. Saving sends the full list
   with that rule appended.
3. Origin `*` with PUT shows the warning, and saving still works.
4. Removing the last rule sends `[]`.
5. A viewer sees no add, edit or remove controls.
6. `available: false` shows the reason and a Permissions link.
7. The form refuses no origin, and no method (zod, before any request).

**Verify**: typecheck, lint and `vitest related` → clean. **Commit.**

### Step 3: Prove the tests can fail

One at a time, restoring after each:
1. Accept `PATCH` → Step 1 test 5 fails for that row.
2. Stop uppercasing methods → Step 1 test 4 fails.
3. Never show the `*`+write warning → Step 2 test 3 fails.

Report all three. `git status --porcelain` is clean.

### Step 4: Live check (report; don't block)

On a local Garage with an owner key: add the "Browser uploads" preset for
`http://localhost:5173`. Then
`curl -si -X OPTIONS -H 'Origin: http://localhost:5173' -H 'Access-Control-Request-Method: PUT' http://<s3>/<bucket>/x`
answers 200 with `Access-Control-Allow-Origin: http://localhost:5173`. Remove
the rule, and the same preflight is refused. Say whether you ran this.

## Done criteria

- [ ] All tests pass. Step 3's mutations each failed, and were reverted.
- [ ] `git diff --stat` lists only in-scope files.
- [ ] Typecheck, lint and Go gates are clean.
- [ ] No CORS header appears on any console response (`git diff -- backend/middleware` is empty).

## STOP conditions

- Plan 068 hasn't landed (`getS3OwnerClient` missing).
- Garage rejects the SDK's `PutBucketCors` in a way the fake didn't predict
  (for example, it requires `Content-MD5`). Report the exact error.
- You're about to add CORS handling to the console's own HTTP server.
- A verification fails twice after a reasonable fix attempt.

## Maintenance notes

- Garage applies bucket CORS to the website endpoint too. If directory listings
  or public pages ever need cross-origin access, this card is where it's
  configured. Nothing in the listing code should set CORS itself.
- If more owner-only settings come along (for example, bucket website config
  through S3), use the same `getS3OwnerClient` and the `available`/`reason`
  pattern.
