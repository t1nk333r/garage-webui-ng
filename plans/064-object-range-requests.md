# Plan 064: Serve byte ranges so video and audio can seek

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Drift check (run first)**:
> ```
> git diff --stat 3877dfb..HEAD -- backend/router/browse.go backend/router/browse_test.go
> ```
> Then confirm the "Current state" excerpts below match the code. On a
> mismatch, STOP.

## Status

- **Priority**: P2
- **Effort**: S
- **Risk**: LOW
- **Depends on**: —
- **Category**: bug
- **Planned at**: commit `3877dfb`, 2026-12-17
- **Source**: the genebit fork's "support ranged reads" commit (2026-09-27)
  showed the gap. Nothing is copied from it. The design here is our own.

## Why this matters

`GET /browse/{bucket}/{key}?view=1` (and `?dl=1`) always streams the whole
object with status 200. It ignores the request's `Range` header and never
sends `Accept-Ranges`. So:

- In the media viewer, a `<video>` or `<audio>` element can't seek. Dragging
  the scrubber past what has buffered either does nothing or restarts from the
  beginning, depending on the browser. Safari won't play `<video>` at all from
  a server that ignores `Range` (it starts with `Range: bytes=0-1` and needs a
  206 back).
- A large download that's interrupted can't be resumed.

Garage supports single-range `GetObject`, and the AWS SDK passes the range
through. The handler just never forwards it.

## Current state

### `backend/router/browse.go` — `GetOneObject`, the GET after the metadata branch

```go
	object, err := client.GetObject(r.Context(), &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})

	if err != nil {
		var ae smithy.APIError
		if errors.As(err, &ae) && ae.ErrorCode() == "NoSuchKey" {
			utils.ResponseErrorStatus(w, err, http.StatusNotFound)
			return
		}

		utils.ResponseError(w, err)
		return
	}
```

and, further down, the length and copy:

```go
	if object.ContentLength != nil {
		w.Header().Set("Content-Length", strconv.FormatInt(*object.ContentLength, 10))
	}
	if object.ETag != nil {
		w.Header().Set("Etag", *object.ETag)
	}

	if _, err := io.Copy(w, object.Body); err != nil {
		// The status, Content-Type and Content-Length are already committed —
		...
		log.Printf("stream object %q from bucket %q: %v", key, bucket, err)
		return
	}
```

There's no `w.WriteHeader` call, so the status is the implicit 200 written by
the first `io.Copy` write.

### Test fixture — `backend/router/browse_test.go`

`newS3Fixture` (around line 917) starts a fake S3. Its GET-object branch calls
`f.onGetObject(w, r, key)` first when a test sets that hook, then falls back to
`f.defaultGetObject`. `TestGetOneObject` (around line 2092) is the existing
table of object-serving cases. Add the new cases there.

## Design (decided — do not reopen)

1. **Forward a single byte range only.** When the request has `Range` and its
   value is exactly one range in the `bytes=` unit (`bytes=a-b`, `bytes=a-` or
   `bytes=-n`, no comma), set `GetObjectInput.Range` to that header value,
   unchanged. For anything else (several ranges, another unit, a malformed
   value), drop `Range` and serve the whole object with 200. RFC 9110 §14.2
   lets a server ignore a `Range` header, and S3 has no multipart/byteranges.
2. **`If-Range` means the whole object.** If the request also carries
   `If-Range`, ignore `Range` and serve 200. S3's `GetObject` has no `If-Range`
   field, and checking it after a ranged GET would need a second request. Every
   browser's first media request carries no `If-Range`, so seeking works either
   way. Only resumed downloads lose out, and they don't work today anyway.
3. **206 when S3 says so.** If the response has a non-nil `ContentRange`, set
   `Content-Range` to it, keep `Content-Length` from `ContentLength` (that's
   already the slice length for a ranged GET), and call
   `w.WriteHeader(http.StatusPartialContent)` after every header is set and
   before `io.Copy`. Otherwise keep today's implicit 200.
4. **Advertise ranges.** Set `Accept-Ranges: bytes` on every view or download
   response (200 and 206), next to the other headers.
5. **416 for a range past the end.** If S3 answers with error code
   `InvalidRange`, respond with `utils.ResponseErrorStatus(w, err,
   http.StatusRequestedRangeNotSatisfiable)`. Don't add a `HeadObject` to fill
   `Content-Range: bytes */N`. It's a SHOULD in the RFC, and browsers recover
   without it.
6. **Every header policy stays as it is.** `nosniff`, `X-Frame-Options:
   SAMEORIGIN`, `objectViewCSP`, the inline-safe allowlist,
   `Content-Disposition`, `Cache-Control` and the nil guards all apply to 206
   exactly as they do to 200.

Put the parsing in a small pure function so it's table-testable, for example:

```go
// singleByteRange returns the request's Range header when it names exactly
// one byte range and no If-Range accompanies it; otherwise "" (serve the
// whole object). See plan 064 for why If-Range disables ranges here.
func singleByteRange(h http.Header) string
```

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected Go tests | `cd backend && go test -race ./router/ -run 'TestGetOneObject\|TestSingleByteRange'` | `ok` |
| Go gates | `cd backend && gofmt -l . && go vet ./... && go build ./...` | no output |
| CI scope (what CI will run) | `git diff --name-only --no-renames main \| .github/scripts/go-affected.sh \| xargs -r go -C backend test -race` | `ok` for each listed package |

Run only the affected tests (user rule). Don't run the whole suite.

## Scope

**In scope:**
- `backend/router/browse.go`: `GetOneObject` and the new helper
- `backend/router/browse_test.go`: the new cases and helper tests

**Out of scope — do NOT touch:**
- `DownloadArchive`, `SearchObjects`, `ShareObject` and every other handler
- `utils.ResponseError` / `ResponseErrorStatus`
- Anything under `src/`. The media viewer already uses `<video src>` and
  `<audio src>`, which send `Range` on their own.
- `backend/router/listing*.go`

## Git workflow

- Branch: `fix/object-range-requests` from `main`.
- One commit, e.g. `fix(browse): serve byte ranges so media can seek`, ending
  with the attribution line from the session.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: The helper

Add `singleByteRange` to `browse.go` near the other small helpers
(`isInlineSafe`, `objectViewCSP`). Rules, in order:
- `If-Range` present (any value) → `""`
- no `Range` → `""`
- `Range` doesn't start with `bytes=` (case-sensitive, as RFC 9110 defines the
  unit token) → `""`
- the part after `bytes=` contains a comma → `""`
- the part after `bytes=` doesn't match `^(\d+-\d*|-\d+)$` → `""`
- for `a-b`, if `b < a` → `""`
- otherwise return the header value unchanged

Use `strconv.ParseUint` for the numbers (a value that overflows → `""`). Don't
use a package-level regexp if a hand-written check is as short. Either is fine.

**Verify**: `cd backend && go build ./...` → exit 0.

### Step 2: Wire it into `GetOneObject`

- Before the `GetObject` call: `rng := singleByteRange(r.Header)`, and set
  `Range: aws.String(rng)` on the input only when `rng != ""`.
- In the error branch, next to the `NoSuchKey` check, map `InvalidRange` to
  416.
- Set `Accept-Ranges: bytes` alongside `Cache-Control`.
- After the `Etag` block and before `io.Copy`:
  ```go
  	if object.ContentRange != nil {
  		w.Header().Set("Content-Range", *object.ContentRange)
  		w.WriteHeader(http.StatusPartialContent)
  	}
  ```
  It has to come last, because a header set after `WriteHeader` is silently
  dropped.

Leave the metadata branch (`!view && !download`) alone.

**Verify**: `cd backend && gofmt -l . && go vet ./router/ && go build ./...` → no output.

### Step 3: Tests

Add `TestSingleByteRange`, a table of: no header; `bytes=0-1`; `bytes=100-`;
`bytes=-500`; `bytes=0-1,5-6` (→ ""); `items=0-1` (→ ""); `bytes=5-1` (→ "");
`bytes=abc` (→ ""); a valid range with `If-Range: "etag"` (→ "");
`bytes=99999999999999999999999-` (overflow → "").

Extend `TestGetOneObject` using the fixture's `onGetObject` hook. The hook
records the `Range` header it received and, when present, answers like Garage
does: `206`, `Content-Range: bytes 0-1/<len>`, `Content-Length: 2`, and the
first two body bytes.
1. `?view=1` with `Range: bytes=0-1` → handler returns **206**, body is the
   first two bytes, `Content-Range` copied through, `Content-Length: 2`,
   `Accept-Ranges: bytes`, and the CSP / `nosniff` / `X-Frame-Options` headers
   still present. The hook saw `bytes=0-1`.
2. `?view=1` with no `Range` → **200**, whole body, `Accept-Ranges: bytes`. The
   hook saw no `Range`.
3. `?view=1` with `Range: bytes=0-1,4-5` → **200**, whole body. The hook saw no
   `Range`.
4. `?view=1` with `Range: bytes=0-1` and `If-Range: "x"` → **200**. The hook
   saw no `Range`.
5. The hook answers `416` with an S3 XML error body whose `<Code>` is
   `InvalidRange` → handler returns **416**.
6. `?dl=1` with `Range: bytes=0-1` → **206**, and `Content-Disposition:
   attachment` is still set.

**Verify**: `cd backend && go test -race ./router/ -run 'TestGetOneObject|TestSingleByteRange' -v` → all PASS.

### Step 4: Prove the tests can fail

Commit first. Then, one mutation at a time, restoring after each:
1. Remove the `w.WriteHeader(http.StatusPartialContent)` line → case 1 must
   fail.
2. Make `singleByteRange` ignore `If-Range` → case 4 must fail.

Report both and confirm `git status --porcelain` is clean.

### Step 5: Live check (report the result; don't block on it)

If a local Garage is available, build with `go build ./...`, run `pnpm run
dev`, upload an MP4 larger than 20 MB, open it in the media viewer and drag
the scrubber near the end. It should jump there without re-downloading from
the start. In the browser's network panel the request should show `206`. Say
whether you ran this.

## Done criteria

- [ ] Step 3 tests pass. Step 4's two mutations each failed, and were reverted.
- [ ] `gofmt -l .` and `go vet ./...` are clean.
- [ ] `git diff --stat 3877dfb..HEAD` lists only `browse.go` and `browse_test.go`.
- [ ] No header is set after the `WriteHeader(http.StatusPartialContent)` call.

## STOP conditions

- The AWS SDK rejects a 206 response or fails checksum validation on a ranged
  GET. Report the error. Don't disable checksum validation client-wide to get
  past it.
- You find yourself buffering the object to compute a range locally. Ranges
  must come from S3.
- You need to change `Content-Type`, CSP or framing decisions to make a test
  pass.
- A verification fails twice after a reasonable fix attempt.

## Maintenance notes

- If `If-Range` support is ever wanted (resumable downloads), do it with a
  `HeadObject` before the GET: compare the validator to the ETag (strong
  comparison) or to `Last-Modified`, then forward `Range` only on a match.
- `Content-Range: bytes */N` on a 416 was left out on purpose (see Design 5).
- A future handler that streams an object (a thumbnail, a share proxy) should
  reuse `singleByteRange` rather than parse `Range` again.
