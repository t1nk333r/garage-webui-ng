# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

**Garage WebUI-NG** — admin web UI for [Garage](https://garagehq.deuxfleurs.fr/) (self-hosted, S3-compatible distributed object storage). A **Go backend + React/TypeScript frontend**, shipped as a single binary (the Go binary embeds the built frontend via `//go:embed`) or a Docker image. The backend is a gateway to a running Garage cluster **plus** a small local SQLite store for its own users and authentication (`backend/store/`, at `DB_PATH`). Nothing else is persisted locally: every bucket, key and object shown comes live from Garage.

- **Go module path:** `github.com/d7eeem/garage-webui-ng` (imports look like `github.com/d7eeem/garage-webui-ng/utils`). npm package: `garage-webui-ng`. Docker image: `ghcr.io/t1nk333r/garage-webui-ng`.
- A next-generation fork of [garage-webui](https://github.com/khairul169/garage-webui) (© 2024 Khairul Hidayat, MIT). Keep the upstream attribution intact.

## Commands

Frontend lives at the repo root (package manager: **pnpm**); backend under `backend/` (**Go 1.26+** — the `go` directive in `backend/go.mod` is `1.26.0`, raised by `golang.org/x/crypto`; the Docker builder pins an **exact** patch,
currently `1.27.5` / `golang:1.27.5-alpine`, in two places — the
`Dockerfile` and `GO_VERSION` in `.github/workflows/ci.yml` — which must stay in
lockstep (the CI backend job fails when they differ), since `govulncheck` in CI
runs under that toolchain. A
floating minor is what let a vulnerable stdlib patch into a release build, and
`govulncheck` in CI is blocking, so renewing the pin is a deliberate chore
rather than something to loosen).

Frontend:
- `pnpm install`
- `pnpm run dev` — frontend (Vite) + backend (air) concurrently; or `pnpm run dev:client` / `pnpm run dev:server` separately
- `pnpm run build` — `tsc -b && vite build` → `dist/`
- `pnpm run typecheck` — `tsc -b` (both tsconfigs are `noEmit`)
- `pnpm run test` — Vitest (jsdom). Single file/pattern: `pnpm exec vitest run <pattern>`; watch: `pnpm run test:watch`
- `pnpm run lint` — ESLint, with `--max-warnings 0`. `main` is lint clean and CI's lint step is blocking, so a warning fails the build. Fix the code rather than adding an `eslint-disable`; the one in `browse-tab.tsx` explains why it is there, and a new one needs the same.

Backend (`cd backend`):
- `go build ./...` — dev build (uses the non-`prod` UI stub; frontend not embedded)
- `go test -race ./...` — tests. Single: `go test -race ./utils/... -run TestName`
- `go vet ./...` · `gofmt -l .`
- `make` — **release build** (`CGO_ENABLED=0 go build -o main -tags=prod main.go`). Requires `backend/ui/dist/` to exist (the built frontend, copied in). A clean checkout cannot `make` until you run the frontend build and copy `dist` → `backend/ui/dist`.

`docker build .` runs the full pipeline (frontend build → Go build with embedded UI → `scratch` image). CI is GitHub Actions, one workflow, `.github/workflows/ci.yml` (lint non-blocking, typecheck/test/build, Go build/vet/gofmt/test, blocking `govulncheck`, advisory `pnpm audit`; on `main` it also builds and pushes the multi-arch image to GHCR with the workflow's own token, and on a `v*` tag it pushes the versioned image and publishes a GitHub release with signed binaries). The repo is public, so GitHub-hosted runners are unmetered; CI ran on a self-hosted Jenkins for a while when it was not. Pushes and pull requests run **only the tests the change reaches** (`.github/scripts/ci-scope.sh` classifies the paths, `vitest related` and `.github/scripts/go-affected.sh` pick the tests); tags, the nightly and manual runs test everything. A Go test that starts reading a file outside its own package must be added to both scripts, as `release_key_test.go`'s read of `contrib/garage-update/` is. Locally: `pnpm exec vitest related --run <files>` and `git diff --name-only --no-renames main | .github/scripts/go-affected.sh | xargs -r go -C backend test -race`. Scope rules, cutting a release and the signing key: [`docs/ci-and-releases.md`](docs/ci-and-releases.md).

## Architecture (the parts that span multiple files)

**Dev-vs-release UI split.** `backend/ui/ui_prod.go` (`//go:build prod`) does `//go:embed dist`, serves the SPA, rewrites `%BASE_PATH%`, and under `BASE_PATH` prefixes the `/assets/` paths inside index.html, the JS chunks and the stylesheet (its `url()` fonts). `backend/ui/ui.go` (non-prod) is a no-op stub, so `go build ./...` compiles without the frontend present. Only `make` / `-tags=prod` embeds the UI. The Dockerfile builds the frontend first and copies `dist` into `backend/ui/dist` before the tagged Go build.

**The backend is a thin gateway to two Garage APIs:**
- **Admin API** (cluster / bucket / key management). `backend/utils/garage.go` — `Garage.Fetch(path, opts)` is the admin client and injects the admin bearer token. `backend/router/router.go` registers a few explicit routes, then a **catch-all `ProxyHandler`** (`backend/router/proxy.go`) that reverse-proxies *any unmatched* `/api/*` request to the Garage admin endpoint with the admin token attached. This is why the frontend calls Garage admin endpoints (`/v2/GetClusterStatus`, `/v2/GetBucketInfo`, …) directly — they fall through to the proxy. Garage's admin API is **v2** (`/v2/...`).
- **S3 API** (object browsing). `backend/router/browse.go` — `getS3Client(bucket)` builds an AWS SDK v2 S3 client and returns the bucket name to send with it, using per-bucket credentials fetched from the admin API (`resolveBucket`, cached ~1h in `backend/utils/cache.go`, and evicted early: the S3 client drops the entry when S3 answers 403 or `NoSuchBucket`, and `ProxyHandler` drops the cluster's entries after a successful key or alias change such as `DenyBucketKey` or `AddBucketAlias`). List / get / put / delete objects go through this client, not the proxy. Bucket configuration (lifecycle rules, `backend/router/lifecycle.go`) is owner-only on Garage, so it resolves with `needOwner` and `getS3OwnerClient`: a key with the Owner permission, cached under the same key plus `#owner`, never the read-write key.

**Config resolution** (`backend/utils/garage.go`): the app reuses Garage's own `garage.toml` (`CONFIG_PATH`, default `/etc/garage.toml`) for `rpc_public_addr`, `admin_token`, S3 settings, etc., so it works alongside a Garage install with no separate config. Env vars override: `API_BASE_URL`, `API_ADMIN_KEY`, `S3_ENDPOINT_URL`, `S3_REGION`. `GetAdminEndpoint()` / `GetS3Endpoint()` / `GetAdminKey()` encapsulate that precedence. `EXTRA_CA_CERTS` (a PEM file, trusted in addition to the system CAs, fatal at startup when bad) is loaded by `utils.LoadExtraCAs` in `main.go` and reaches every connection through `utils.Outbound` (a switchable `RoundTripper`) or `utils.OutboundTLSConfig()` for the AWS SDK; a new outbound client to Garage or the OIDC provider must use one of them, or it silently ignores the variable. There is no skip-verification switch, on purpose.

**The `{bucket}` path segment of every data-plane route is a global alias or a bucket ID, and the S3 bucket name is not the segment.** `isBucketID` (64 lowercase hex characters; an S3 name is at most 63) tells them apart, and `resolveBucket` looks the bucket up by `GetBucketInfo?id=` or `?globalAlias=` and caches a `bucketTarget{Creds, Name}` under the segment. `Name` is what S3 must be sent: the global alias, or, for a bucket that has none, the chosen read-write key's local alias for it (S3 resolves a bucket name through the signing key's local aliases; Garage lists them as `bucketLocalAliases` per key). So a handler takes the name `getS3Client` returns (`s3Bucket`) and puts that in every S3 input; the segment stays what URLs, cache keys, download tokens and `notifyListing` use. Directory listings stay global-alias only, because Garage's website endpoint resolves only global aliases: `Listing.Enable` answers 400 for a bucket without one. The UI mirrors it with `browseName` (global alias, else the ID) for data-plane calls and `bucketName` (global alias or empty) for anything website-facing.

**`backend/store/` — the user database, the only state this service owns.** SQLite via **`modernc.org/sqlite`**, which is **required, not a preference**: the release build is `CGO_ENABLED=0` onto a distroless/static base, and the cgo-based `mattn/go-sqlite3` cannot link there. (Note the registered driver name is `sqlite`, not `sqlite3`.) `store.Default()` is the process-wide singleton, installed by `main.go` alongside `utils.Session` / `utils.Garage`; handlers reach it that way and **must handle `nil`** (startup not finished ⇒ `store.ErrNoStore` ⇒ 500). `migrations` in `store.go` is **append-only** — each entry's index+1 is its recorded `schema_migrations` version, so editing a shipped entry means it silently never runs on existing installs. The pool is capped at `SetMaxOpenConns(1)`, which is what makes `CreateFirstAdmin`'s count-then-insert atomic; raising it without switching to `BEGIN IMMEDIATE` reintroduces that race. Location is `DB_PATH` (default `./data/garage-webui-ng.db`; `/data/garage-webui-ng.db` in the image, where `/data` is a declared volume owned by uid 65532 so the non-root process can write it). Startup is fail-fast: an unopenable database is `log.Fatalf`, not a degraded server.

**Auth is mandatory and session-based, backed by the user table.** `backend/middleware/auth.go` gates everything except an exact-match `isPublicPath` allowlist (`GET /auth/status`, `GET /setup/status`, `POST /setup`, `GET /auth/oidc/login`, `GET /auth/oidc/callback`); `POST /auth/login` is registered on the *outer* mux in `router.go` and so bypasses the middleware chain entirely. A brand-new deployment has zero users and bootstraps through `POST /setup` (`backend/router/setup.go`), which auto-logs-in and then refuses with **409** forever — the emptiness check lives inside `store.CreateFirstAdmin`'s transaction. `AUTH_USER_PASS` / `AUTH_VIEWER_USER_PASS` are **import-once** (`store.ImportLegacyUsers`, only while the table is empty, hashes stored verbatim) and never consulted again. Roles are `admin` / `viewer`; the viewer boundary is the allowlist in `isViewerAllowed`. `/admin/*` (`backend/router/admin_users.go`) is guarded **twice, independently** — the middleware denies `/admin/` to a viewer *and* every handler calls `requireAdmin`; keep both. `middleware.CSRF` requires a double-submit `X-CSRF-Token` on every write, exempting only `POST /auth/login` and `POST /setup`. Sessions are `alexedwards/scs` (`backend/utils/session.go`) with `IdleTimeout` + `Lifetime` (`SESSION_IDLE_TIMEOUT_HOURS` / `SESSION_LIFETIME_HOURS`), stored in the user database (`store.SessionStore`, migration 5, tokens hashed at rest with `HashTokenInStore`, so they survive a restart; `InitSessionManager(nil)` keeps scs's memory store for tests and tools), and `Renew` on every privilege change. The session store is per instance, like the user table, so several instances need sticky sessions. Login, `POST /setup` and the current-password check in `ChangePassword` each have their own limiter in `backend/router/auth.go` (10 attempts per rolling minute): login is keyed on client address plus lower-cased username, setup on client address, and password change on the session's username. Optional single sign-on (`backend/router/oidc.go`, on only when `OIDC_ISSUER` is set) is the OIDC code flow with PKCE, state and nonce, the three carried in a short-lived `oidc_flow` cookie rather than the session; it never creates an account or grants a role — the first sign-in links an existing user by username claim to `users.oidc_subject` (`<issuer>#<sub>`, unique), later ones go by that link only, and `store.LinkOIDCSubject` never moves a link. Operator-facing reference: [`docs/authentication.md`](docs/authentication.md).

**Frontend** (`src/`): React 18 + TS + Vite. Data via **TanStack Query**; the `api` client (`src/lib/api.ts`) wraps `fetch` with `credentials: "include"`, attaches the `X-CSRF-Token` header read from the (deliberately non-`HttpOnly`) `csrf_token` cookie on *every* request so no caller can forget it on a write, and redirects to `/auth/login` on 401. Forms use react-hook-form + zod; UI is **daisyUI** (`react-daisyui`) + Tailwind with thin local wrappers in `src/components/ui/`. Routing is `react-router-dom` `createBrowserRouter` (`src/app/router.tsx`); `/setup` sits **outside** both layouts because each of them redirects there while `needsSetup` is true, so nesting it would loop. Pages live under `src/pages/{home,cluster,buckets,keys,settings,setup}`, each typically with a sibling `hooks.ts` (Query hooks) and `schema.ts`/`types.ts`. `BASE_PATH` (`src/lib/consts.ts`) supports mounting the UI under a path prefix, wired through both `ui_prod.go` and Vite.

## Conventions

- **Go handlers** are methods on empty structs (`type Buckets struct{}`), take `(w, r)`, and end in `utils.ResponseSuccess(w, data)` or `utils.ResponseError(w, err)`. `utils.ResponseError` does **not** stop the handler — always `return` after it. Wrap errors with `fmt.Errorf("...: %w", err)`; log via stdlib `log`. DTO/schema structs live in `backend/schema/` with both `json:` and `toml:` tags.
- **Frontend data hooks**: one hook per endpoint in the page's `hooks.ts`; query keys are arrays (`["browse", bucket, opts]`); mutation hooks spread `...options` last. The `@/` import alias maps to `src/`.
- **Go handler tests**: the `utils.Session` singleton needs the scs `LoadAndSave` middleware in the request context, or `Session.Get` panics. Test session-touching handlers by serving through `sessMgr.LoadAndSave(http.HandlerFunc(...))` rather than calling the handler directly. Use `httptest` + `t.Setenv`.
- **Never let a password or hash leave the process.** `store.User.PasswordHash` carries `json:"-"` — that tag is the single guarantee, and the store/router tests assert on **raw response bodies** that no bcrypt prefix ever appears. Handlers that accept a password replace the JSON decoder's error with a flat `"invalid request body"`, because the decoder can quote the body it failed on. Nothing logs a submitted credential.
- **Docs are part of an auth endpoint's definition of done.** Adding or changing an `/auth/*` or `/admin/*` route means updating the API table in [`docs/authentication.md`](docs/authentication.md); the README links there instead of duplicating it.

## `plans/` directory (tracked)

Living backlog of implementation plans maintained via the `/improve` skill. Structure:
- `README.md` — index with execution order, status (DONE/BLOCKED/TODO), dependencies, considered-and-rejected findings, and maintenance notes
- `001-*.md` onward — numbered plans, one per feature/bug/refactor, each self-contained for hand-off execution
- `design/` — spike/design docs for exploratory findings (e.g. presigned shares, operator roles)

**Workflow:** advisor skill audits findings → writes self-contained plans → dispatcher runs `/improve execute <plan>` (each plan gets a cheaper executor in an isolated git worktree) → tech-lead review (re-verify gates, check scope/quality, audit new tests) → merge.

**Current release:** whatever `git describe --tags` reports — do not hardcode a
version here, it will only go stale. `plans/README.md` is the authoritative
status of every plan (done/blocked/todo, dependencies, branch names); read it
rather than trusting a summary in this file.

Subsystems shipped since the plans below stopped being individually called
out here, so an agent working nearby doesn't fly blind:

- **Several clusters.** `utils.Garage` is only the *primary* cluster.
  Extra clusters come from `CLUSTERS_FILE` (`backend/utils/clusters.go`,
  fixed settings that never read the environment) or from Settings →
  Clusters (`backend/router/admin_clusters.go`, table `clusters`, the admin
  token sealed by `store/cluster_secret.go` and `json:"-"`; a change calls
  `ReloadStoredClusters`, so no restart). All three meet in the registry
  (`utils.Clusters()`), and
  `middleware.ClusterSelect`, outermost in `HandleApiRouter`, strips an
  `/c/<id>` path prefix and puts the cluster in the request context. A
  handler must reach Garage through `utils.ClusterFrom(r.Context())`, never
  `utils.Garage`, or it silently acts on the primary while the user looks at
  another cluster; anything cached per bucket (credentials, listing queue,
  download tokens) is keyed by cluster ID too. The frontend adds the prefix in
  `clusterPath` (`src/lib/api.ts`) for every path except the app's own
  (`/auth`, `/setup`, `/admin`, `/clusters`, `/update*`); links the browser
  opens itself use `apiPath`/`apiUrl`, never `API_URL + path`. The selection
  lives in `src/stores/cluster-store.ts`, and `App` remounts the tree with a
  fresh QueryClient on every switch.
- **Upload queue.** `src/pages/buckets/manage/browse/upload-queue.ts` drives
  multi-file uploads client-side with retry/progress state. `MAX_UPLOAD_SIZE_MB`
  (`backend/router/browse.go`) is enforced with a pre-upload 413 so an
  oversized file is rejected before it's buffered, not after.
- **Selected-object ZIP download.** `POST /browse/download-token`
  (`backend/router/browse.go`) mints a short-lived token for a list of keys —
  POST only because the list is too large for a URL, and it mutates nothing —
  then `GET /browse/{bucket}/archive?token=...` streams the objects as a ZIP.
  A read-only viewer may call both; see `backend/middleware/auth.go`.
- **Object-serving header policy.** Viewing an object inline
  (`backend/router/browse.go`) sets `X-Content-Type-Options: nosniff` and
  `X-Frame-Options: SAMEORIGIN` always, plus a `Content-Security-Policy` that
  sandboxes the response body (`objectViewCSP`) — an inline-safe MIME type
  still gets a scriptless, framed-only-by-self origin.
- **Layout, designs and themes.** There are two designs, chosen per browser
  in Settings → Appearance and kept in `appStore` as `design`
  (`src/app/designs.ts`). `refined` (the default, `src/components/refined/`)
  and `original` (`src/components/modern/`, adapted from Noooste/garage-ui,
  the layout of 3.11 and earlier) share pages, `navGroups`
  (`src/components/modern/nav.ts`) and the page header fed from
  `PageContext`. The design is set as `data-design` on `<html>`, beside
  `data-theme`, and every rule in `src/app/refined.css` is scoped under
  `[data-design="refined"]`, so `original` must stay exactly the old look:
  style the refined design there or in `src/components/refined/`, never by
  changing shared components unscoped. Login and first-run setup are the
  exception to shared pages: each picks its markup by design, the refined
  pair drawn on `RefinedAuthShell` (`src/components/refined/refined-auth-shell.tsx`)
  and the original keeping its card. The theme also lives in `appStore`
  (`src/stores/app-store.ts`, persisted per browser). There are six themes,
  three palettes in light and dark (Pastel, Mono, Drivetek), all defined in
  `tailwind.config.js` with pastel's shape tokens. Each meets the contrast
  rules written at the top of `src/app/themes.ts` (text and muted text 4.5:1,
  status colors as text 4.5:1, primary 3:1); check a new one against them. A
  new dark theme must also join `darkThemes` or charts use the light palette.
  Nine stock daisyUI themes were retired in 4.4; `retiredThemes` maps each to
  its nearest kept theme, and `migrateAppState` applies it. The persisted
  store is versioned — change its shape through `migrateAppState`, never in
  place.
- **Installable app (PWA).** `public/site.webmanifest` is static, and
  every URL in it is relative, so it resolves against wherever the manifest
  is served and needs no `BASE_PATH` rewriting. It deliberately has no `id`:
  `id` resolves against the origin, not the manifest, so `"./"` would name
  the origin root under a base path, while a missing `id` defaults to
  `start_url`. `src/lib/theme-color.test.ts` guards both. `ui_prod.go`
  registers the `.webmanifest` MIME type because the scratch image has no
  system table. `<meta name="theme-color">` is rewritten by `ThemeProvider`
  (`src/lib/theme-color.ts`) to the color behind the top bar on a phone:
  base-100 in refined, base-200 in original. There is no service worker on
  purpose; every page is live data. The logo (a garage door, since 4.4) is
  `src/assets/webui-logo.svg`; every favicon and app icon in `public/` is
  generated from the SVGs in `docs/logo/` by `docs/logo/generate-icons.sh`,
  so change those and rerun it rather than editing a PNG. It is used
  everywhere the app shows a logo, the replication diagram's hub included;
  Garage's own mark is no longer shipped.
- **Operations page.** `src/pages/operations/` drives Garage's node-level
  Admin API endpoints, which take `node` ("*" or a node ID) and answer per node
  as `{success: {node: ...}, error: {node: msg}}`. A 200 can still carry
  failed nodes, so every result goes through `nodeErrors` (`lib.ts`). Retry
  goes to each node that reported a block, since each node has its own resync
  queue; purge sends each block once (`purgePlan`), because one node's purge
  deletes the objects cluster-wide. Four of these reads are POSTs, so they sit
  in `viewerReadPOSTs` (`backend/middleware/auth.go`) for viewers; everything
  else on the page is a write and stays admin-only.
- **Directory listings.** `backend/router/listing.go` writes one generated
  `index.html` per folder into a website bucket (Garage never lists folders),
  and `listing_refresher.go` keeps them current: a 5 s debounce after the
  Browse write handlers call `notifyListing`, plus a sweep every
  `LISTING_REFRESH_INTERVAL_MINUTES`. This is the one place the backend
  writes to Garage on its own, not as a gateway for a request. Whether
  listing is on is read from the bucket (root page carries the
  `x-amz-meta-garage-webui-ng-generated` marker), never stored locally. The
  safety rule is absolute: HEAD before every write, re-HEAD before every
  delete, and an unmarked object is never written over or removed —
  `TestListing*RechecksOwnership` fail if either check is dropped.
  Background runs never create the root page, which is what keeps a
  concurrent disable from being undone. The page's one script (column
  sorting and the name filter, `listingScript`) runs only because the meta CSP names its SHA-256;
  html/template strips JS comments, so the script must contain none —
  `TestListingPageScriptMatchesItsHash` fails if the two drift. Page colors
  come from a web UI theme that the browser reads off daisyUI's compiled
  variables (`listing-theme.ts`) and sends with `PUT /listing`; the backend
  never knows the themes. `listing_theme.go` admits only OKLCH triples, stores
  the theme as page metadata, and re-validates it in `listingThemeCSS`
  because that output bypasses template escaping. Every other shade on the
  page is `color-mix`ed from those few variables, so a new color must be too.
  A folder row's item count comes from the tree, so adding a file rewrites
  its parent folder's page as well; any template change rewrites every page
  once, capped per run by `listingMaxWrites`.
- **Host updater.** `contrib/garage-update/` is plain bash with no build step:
  `garage-update` updates Garage and WebUI-NG on a systemd binary install
  (verify → back up → swap → health check → automatic rollback) and
  `garage-update-remote` drives it from a workstation, including building the
  UI from a checkout. It verifies releases with its own copy of the release
  key, `WEBUI_PUBKEY`; `TestUpdateScriptPublicKey` in
  `backend/release_key_test.go` fails when that drifts from `release_key.go`.
  Run `shellcheck` on both scripts after editing them.
- **Release signing.** `backend/cmd/relsign` (sign/verify/keygen, stdlib
  crypto only) and `backend/release_key.go` (the compiled-in public key) back
  a `SHA256SUMS` + `SHA256SUMS.sig` pair produced for every tagged release.
  The private key lives only in the `RELEASE_SIGNING_KEY` repository secret;
  the release job has no fallback, so it fails outright if that secret is
  missing, or if the signature does not verify against `release_key.go`,
  rather than shipping artifacts users cannot verify.

**Lessons from recent runs:**
- Session-touching handlers must be tested through `sessMgr.LoadAndSave(http.HandlerFunc(...))`, not called directly — `utils.Session.Get` panics without it.
- jsdom has no layout engine (0×0 rects everywhere) — tests of `@floating-ui` components need layout stubs (`Element.prototype.getBoundingClientRect`, `clientWidth/clientHeight`); see `menu.test.tsx` for the pattern.
- Plan assertions should target the **diff**, not repo-wide greps — a pre-existing endpoint matching a pattern the plan forbids is not a violation if it predates the plan.
