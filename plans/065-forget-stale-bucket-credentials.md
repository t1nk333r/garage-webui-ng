# Plan 065: Forget cached bucket credentials when a key loses access

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Drift check (run first)**:
> ```
> git diff --stat 3877dfb..HEAD -- backend/router/browse.go backend/router/proxy.go backend/utils/cache.go
> ```
> Plan 064 also edits `browse.go` (`GetOneObject` only). If it has landed,
> that diff is expected. Confirm the excerpts below still match. On any other
> mismatch, STOP.

## Status

- **Priority**: P2
- **Effort**: S
- **Risk**: LOW
- **Depends on**: —
- **Category**: bug
- **Planned at**: commit `3877dfb`, 2026-12-17
- **Source**: upstream issue khairul169/garage-webui#43 ("Invalidate cache after
  denying access key"). Still reproducible here.

## Why this matters

Every S3 call the backend makes (browse, upload, delete, ZIP, share links,
search, directory listings) signs with credentials that `getBucketCredentials`
picks from the bucket's keys and caches for **one hour**. Nothing evicts that
entry except editing or removing the whole cluster. So:

- **Deny or delete the key the UI picked** (Permissions tab, Keys page, or the
  `garage` CLI) → every browse of that bucket fails with 403 for up to an hour,
  even when another key with read and write is attached.
- **Move an alias to another bucket** → requests for that name keep signing
  with the old bucket's key until the entry expires.
- **Grant a key to a bucket that had none** → the next browse works only
  because nothing was cached. That case is fine today, and must stay fine.

The fix has two parts, and both are needed:
1. **Evict on failure.** Any S3 response with HTTP 403, or the error code
   `NoSuchBucket`, drops that bucket's cache entry. This covers changes made
   outside the UI (CLI, another console, key expiry). TanStack Query retries a
   failed query, so a listing recovers on its own one request later.
2. **Evict on change.** When the console itself successfully proxies a
   key/alias/bucket change to Garage, drop that cluster's cached bucket
   credentials, so the very next request already uses fresh ones.

## Current state

### `backend/router/browse.go` — `getBucketCredentials` (around line 1195)

```go
func getBucketCredentials(cluster *utils.Cluster, bucket string) (aws.CredentialsProvider, error) {
	// Keyed by cluster too: two clusters can each have a bucket of the same
	// name, with different keys.
	cacheKey := fmt.Sprintf("key:%s:%s", cluster.ID, bucket)
	cacheData := utils.Cache.Get(cacheKey)

	if cacheData != nil {
		return cacheData.(aws.CredentialsProvider), nil
	}
	...
	credential := credentials.NewStaticCredentialsProvider(key.AccessKeyID, key.SecretAccessKey, "")
	utils.Cache.Set(cacheKey, credential, time.Hour)
```

### `backend/router/browse.go` — `getS3ClientForEndpoint` (around line 1252)

Builds the client with `s3.NewFromConfig(awsConfig, func(o *s3.Options) {...})`.
Every S3 call in the backend goes through it (`getS3Client` is a thin wrapper,
and `ShareObject` calls it directly with the public endpoint).

### `backend/router/proxy.go` — `ProxyHandler`

A plain `httputil.ReverseProxy` with a `Rewrite` that sets the URL and bearer
token. No `ModifyResponse`. By the time it runs, `main.go` has stripped `/api`
and `middleware.ClusterSelect` has stripped `/c/<id>`, so `r.URL.Path` is e.g.
`/v2/DenyBucketKey`, and `utils.ClusterFrom(r.Context())` is the target
cluster.

### `backend/utils/cache.go`

`Set`, `Get`, `IsExpired`, `DeletePrefix`. There's no single-key `Delete`.
(`browse.go` fakes one for download tokens with `Set(key, v, -time.Second)`.
Leave that call alone.)

### The cache key is also used by `admin_clusters.go:113`

`utils.Cache.DeletePrefix("key:" + id + ":")` on cluster edit/delete. It must
keep working, so keep the `key:<clusterID>:<bucket>` format.

### Frontend calls that change which key can reach a bucket

From `grep -rhoE '"/v2/[A-Za-z]+' src`: `AllowBucketKey`, `DenyBucketKey`,
`DeleteKey`, `UpdateKey` (expiration), `DeleteBucket`, `AddBucketAlias`,
`RemoveBucketAlias`. All are proxied POSTs.

## Design (decided — do not reopen)

- One cache-key helper, used everywhere the format appears in `router/`:
  ```go
  func bucketCredCacheKey(clusterID, bucket string) string {
  	return fmt.Sprintf("key:%s:%s", clusterID, bucket)
  }
  ```
  `admin_clusters.go` keeps its prefix literal, since it lives beside the
  helper's format and the test below pins both.
- `utils.CacheManager.Delete(key string)`: an exact-key delete. Don't use
  `DeletePrefix` for one bucket, because `key:c:foo` is a prefix of
  `key:c:foobar`.
- **Evict on failure** through an SDK middleware added in
  `getS3ClientForEndpoint`, so no handler has to remember it. Add it in
  `o.APIOptions` at the **Deserialize** step, after the next handler returns.
  On an error that is either:
  - an HTTP response error with status **403**. Use `errors.As` into
    `interface{ HTTPStatusCode() int }`, which `awshttp.ResponseError` and
    `smithyhttp.ResponseError` both satisfy. Status-based, not code-based,
    because a `HeadObject` 403 has no body and therefore no error code.
  - or a `smithy.APIError` whose `ErrorCode()` is `NoSuchBucket`

  → `utils.Cache.Delete(bucketCredCacheKey(cluster.ID, bucket))`. Return the
  error unchanged. **No automatic retry** inside the request: replaying a PUT
  body is unsafe, and the next request already recovers.
- **Evict on change** in `ProxyHandler` through `ReverseProxy.ModifyResponse`:
  when the request method is not GET/HEAD, the status is 2xx, and the path is
  one of the seven endpoints above, call
  `utils.Cache.DeletePrefix("key:" + cluster.ID + ":")`. Whole cluster, not one
  bucket: these endpoints name buckets by ID and keys by access key, not by the
  alias the cache is keyed on. Mapping them back would cost admin calls, while
  re-fetching costs one admin call per bucket on its next use.
- Keep the one-hour TTL.

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected Go tests | `cd backend && go test -race ./utils/ ./router/` | `ok` for both |
| Go gates | `cd backend && gofmt -l . && go vet ./... && go build ./...` | no output |
| CI scope | `git diff --name-only --no-renames main \| .github/scripts/go-affected.sh \| xargs -r go -C backend test -race` | `ok` for each listed package |

`utils` is imported by most packages, so `go-affected.sh` may list several.
Run what it lists. That's the affected set, not a whole-suite run.

## Scope

**In scope:**
- `backend/utils/cache.go`, `backend/utils/cache_test.go`
- `backend/router/browse.go`: `getBucketCredentials`, `getS3ClientForEndpoint`,
  the new helper
- `backend/router/proxy.go`, `backend/router/proxy_test.go`
- `backend/router/browse_test.go`: new tests, and the `newS3Fixture` doc
  comment (it says the cache has "no invalidation", which this plan makes
  untrue)
- `CLAUDE.md`: the one sentence describing `getBucketCredentials` caching
  ("cached ~1h in `backend/utils/cache.go`"). Add that it's evicted on a 403 /
  `NoSuchBucket` and after key or alias changes through the proxy.

**Out of scope — do NOT touch:**
- Which key `getBucketCredentials` picks, and how it looks the bucket up (plan
  066 changes that, so stay out of its way)
- `admin_clusters.go`
- The download-token cache entries
- Anything under `src/`

## Git workflow

- Branch: `fix/forget-stale-bucket-credentials` from `main`.
- Two commits: `fix(browse): drop cached bucket credentials when S3 refuses
  them` and `fix(proxy): drop cached bucket credentials after key or alias
  changes`, each ending with the session's attribution line.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: `Cache.Delete`

Add `func (c *CacheManager) Delete(key string)` (a `sync.Map.Delete`). Test it
in `cache_test.go`: set two keys `key:c:foo` and `key:c:foobar`, delete the
first, and assert the second survives.

**Verify**: `cd backend && go test -race ./utils/ -run Cache -v` → PASS.

### Step 2: The cache-key helper

Add `bucketCredCacheKey` in `browse.go` and use it in `getBucketCredentials`.
Add a test asserting `bucketCredCacheKey("c1", "b")` has the prefix
`"key:" + "c1" + ":"`. That's the contract `admin_clusters.go` relies on.

**Verify**: `cd backend && go build ./... && go test -race ./router/ -run BucketCredCacheKey` → ok.

### Step 3: Evict on failure

In `getS3ClientForEndpoint`, append to `o.APIOptions` a function that adds a
Deserialize-step middleware (`middleware.DeserializeMiddlewareFunc` from
`github.com/aws/smithy-go/middleware`, registered with
`stack.Deserialize.Add(mw, middleware.After)`). Give it a stable ID such as
`"ForgetRefusedBucketCredentials"`. The closure captures `cluster.ID` and
`bucket`.

Put the "should this error evict?" decision in a small pure function,
`refusedCredentials(err error) bool`, so it's table-testable without a server.

**Verify**: `cd backend && gofmt -l . && go vet ./router/ && go build ./...` → no output.

### Step 4: Tests for evict on failure

Using `newS3Fixture` (use a bucket name unique to each test, as its comment
says):
1. **403 evicts.** Seed an object. Make one successful `GET ?view=1` so the
   credentials are cached, and record how many `/v2/GetKeyInfo` calls the
   admin fake has seen. Set `onGetObject` to answer **403** with an S3 XML
   `AccessDenied` body. Make a second request and expect a non-2xx. Clear the
   hook and make a third request, which must succeed **and** must have caused
   one more `/v2/GetKeyInfo` call (the entry was dropped and re-fetched).
2. **Success doesn't evict.** Two successful requests → exactly one
   `GetKeyInfo` call.
3. **404 `NoSuchKey` doesn't evict.** A missing object → `GetKeyInfo` count
   unchanged on the next request.
4. A table test for `refusedCredentials`: 403 response error → true;
   `NoSuchBucket` API error → true; `NoSuchKey` → false; a plain
   `errors.New` → false; nil → false.

If the fixture records admin paths as `f.adminPaths`, count entries with the
`/v2/GetKeyInfo` prefix. Add a small counting helper to the test file if
there isn't one.

**Verify**: `cd backend && go test -race ./router/ -run 'Refused|Evict' -v` → PASS.

### Step 5: Evict on change

In `ProxyHandler`, set `ModifyResponse` on the `ReverseProxy`. Capture the
incoming `r.Method`, `r.URL.Path` and `cluster.ID` in the closure. Don't read
the outgoing request for the path, because `Rewrite` already changed its URL.
Keep the seven endpoint names in one package-level set with a comment that
says why each changes key reachability. `ModifyResponse` returns nil (it never
rewrites the response).

**Verify**: `cd backend && go build ./... && go vet ./router/` → clean.

### Step 6: Proxy tests

In `proxy_test.go` (call `utils.InitCacheManager()` first; the proxy test runs
without the browse fixture):
1. Seed `key:c1:a`, `key:c1:b`, `key:c2:a`. Proxy `POST /v2/DenyBucketKey`
   to an admin fake that answers 200 → both `c1` entries are gone, and `c2:a`
   survives. Run the request with a context carrying cluster `c1`; check how
   other router tests build one, e.g. `utils.WithCluster` or whatever
   `middleware.ClusterSelect` uses.
2. Same request, admin answers **400** → nothing evicted.
3. `GET /v2/GetBucketInfo`, 200 → nothing evicted.
4. `POST /v2/CreateBucket`, 200 → nothing evicted (not in the set).
5. Table over the remaining six endpoints → each evicts.

The existing `TestProxyForwardsThePathTheMiddlewareSaw` must still pass.

**Verify**: `cd backend && go test -race ./router/ -run Proxy -v` → PASS.

### Step 7: Prove the tests can fail

Commit both changes first. Then one mutation at a time, restoring after each:
1. Make the middleware never evict → Step 4 case 1 must fail.
2. Remove the 2xx check in `ModifyResponse` → Step 6 case 2 must fail.

Report both and confirm `git status --porcelain` is clean.

### Step 8: Docs and gates

Update the `newS3Fixture` comment and the `CLAUDE.md` sentence (see Scope).
Run the CI-scope command from the table.

## Done criteria

- [ ] All Step 4 and Step 6 tests pass. Step 7's mutations each failed, and were reverted.
- [ ] `grep -n '"key:%s:%s"' backend/router/*.go` → only inside `bucketCredCacheKey`.
- [ ] `git diff --stat 3877dfb..HEAD` lists only in-scope files (plus plan 064's, if it landed first).
- [ ] No handler in `browse.go` or `listing*.go` gained an eviction call. It
      lives only in the SDK middleware.

## STOP conditions

- The SDK middleware can't see the HTTP status of a `HeadObject` 403. Report
  what the error unwraps to; don't fall back to string matching.
- You're about to retry the S3 call inside the middleware or handler.
- You need to change which key is chosen or how the bucket is looked up.
- A verification fails twice after a reasonable fix attempt.

## Maintenance notes

- A new admin endpoint that changes which key can reach a bucket (for example,
  if Garage adds bucket-scoped key expiry) must join the set in `proxy.go`.
- A new caller that builds an S3 client without `getS3ClientForEndpoint` would
  bypass eviction. Don't add one.
- Plan 066 changes what's cached under this key (credentials **and** the S3
  bucket name). The helper and both eviction paths carry over unchanged.
