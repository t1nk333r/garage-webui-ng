# Plan 071: Trust a private certificate authority for Garage and the sign-in provider

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Drift check (run first)**:
> ```
> git diff --stat a24b7b9..HEAD -- backend/utils/garage.go backend/utils/cluster_probe.go backend/router/proxy.go backend/router/browse.go backend/router/oidc.go backend/main.go
> ```
> Then confirm the "Current state" excerpts match. On a mismatch, STOP.

## Status

- **Priority**: P2
- **Effort**: S–M
- **Risk**: MED (touches every connection to Garage; a mistake breaks all of
  them, which the tests are designed to catch)
- **Depends on**: —
- **Category**: feature
- **Planned at**: commit `a24b7b9` (v4.2.0), 2026-12-17
- **Source**: upstream issues khairul169/garage-webui#53 and #16 ("x509:
  certificate signed by unknown authority").

## Why this matters

When Garage's admin or S3 API is served over HTTPS with a certificate from a
private CA (a homelab CA, step-ca, a corporate CA) or a self-signed one, every
request fails with `x509: certificate signed by unknown authority`. The same
happens with an OIDC provider behind a private CA. The image is built on
distroless and only trusts the public CA bundle.

Go already honors `SSL_CERT_FILE`, but that **replaces** the system bundle
instead of adding to it. A user would have to build a combined bundle and keep
it current. This plan adds `EXTRA_CA_CERTS`, a PEM file whose certificates
are trusted **in addition to** the system ones, for every connection the
backend makes to Garage and to the sign-in provider.

## Current state — every outbound client

`grep -rn "http.Client{\|http.DefaultClient\|httputil.ReverseProxy\|aws.Config{" backend --include=*.go | grep -v _test`:

| Where | What it talks to | In scope? |
|---|---|---|
| `utils/garage.go` `adminHTTPClient` (`&http.Client{Timeout: 30s}`) | Garage admin API (`Fetch`, every cluster) | **yes** |
| `utils/cluster_probe.go` `probeClient` | admin + S3 of a cluster being added or tested, and `-check-clusters` | **yes** |
| `router/proxy.go` `httputil.ReverseProxy{...}`, no `Transport` (uses `http.DefaultTransport`) | Garage admin API, catch-all proxy | **yes** |
| `router/browse.go` `newS3Client`: `aws.Config{Credentials, Region}`, no `HTTPClient` (SDK default) | Garage S3 API: browse, upload, ZIP, share signing, lifecycle, CORS, the listing refresher | **yes** |
| `router/oidc.go` `oidcHTTPClient` (`&http.Client{Timeout: oidcHTTPTimeout}`) | the OIDC provider: discovery, JWKS, token | **yes** |
| `router/update.go` `http.DefaultClient`, `router/selfupdate.go` its own client | GitHub (update check, release download) | no: public CA, leave as is |
| `main.go` `runHealthCheck` | `http://127.0.0.1` | no |

Startup (`backend/main.go`): flags are parsed, then `utils.InitCacheManager()`,
OIDC setup (`log.Fatalf` on error), clusters (`log.Fatalf`), the user database
(`log.Fatalf`), then serve. `-check-clusters` probes and exits. Startup is
fail-fast by design.

## Design (decided — do not reopen)

1. **`EXTRA_CA_CERTS=/path/to/ca.pem`**: one or more PEM `CERTIFICATE` blocks.
   The trusted set is `x509.SystemCertPool()` (a new empty pool if that
   fails) **plus** these. Unset → behavior is exactly as today.
2. **Fail fast:** set but unreadable, or containing no parsable certificate →
   `log.Fatalf` naming the path and the reason. On success, log one line:
   `trusting 2 extra CA certificates from /etc/garage-webui-ng/ca.pem`.
   It runs **before** anything connects out, including `-check-clusters`.
3. **One switchable transport** in `backend/utils/outbound.go`:
   ```go
   // Outbound is the RoundTripper for every connection to Garage and to the
   // sign-in provider. LoadExtraCAs swaps what it delegates to, so clients
   // built as package variables pick up the extra CAs without being rebuilt.
   var Outbound http.RoundTripper = outboundRT{}
   func LoadExtraCAs(path string) (int, error)
   func OutboundTLSConfig() *tls.Config // for the AWS SDK's transport option
   ```
   Underneath is an `atomic.Pointer[http.Transport]`, starting as
   `http.DefaultTransport.(*http.Transport).Clone()`. `LoadExtraCAs` builds a
   clone whose `TLSClientConfig` is `{RootCAs: pool, MinVersion: tls.VersionTLS12}`
   and stores it. Keep the default transport's proxy, timeouts and HTTP/2
   settings (that's why it's a clone).
4. **Wire it into each in-scope client:**
   - `adminHTTPClient.Transport = utils.Outbound`
   - `probeClient.Transport = utils.Outbound`
   - `ReverseProxy.Transport = utils.Outbound`
   - `oidcHTTPClient.Transport = utils.Outbound`
   - the S3 client gets `awsConfig.HTTPClient =
     awshttp.NewBuildableClient().WithTransportOptions(func(tr *http.Transport) {
     tr.TLSClientConfig = utils.OutboundTLSConfig() })`, built per client from
     the current config. A nil config means the system default.
5. **No "skip verification" switch.** The admin token and S3 secrets travel
   over these connections, and turning verification off hands them to anyone
   on the path. A self-signed Garage works by putting its own certificate in
   `EXTRA_CA_CERTS`. Record this in the README so nobody adds the switch
   later.
6. **Documentation:**
   - a README environment-table row
   - a short "Garage behind a private CA" subsection under Configuration:
     what to put in the file, a Compose snippet mounting it read-only with
     `EXTRA_CA_CERTS` set, the systemd form (`Environment=` line), that it
     also covers the OIDC provider, and that a self-signed certificate goes
     in as-is

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected Go tests | `git diff --name-only --no-renames main \| .github/scripts/go-affected.sh \| xargs -r go -C backend test -race` | `ok` for each package listed |
| Go gates | `cd backend && gofmt -l . && go vet ./... && go build ./...` | no output |

`utils` is imported by most packages, so the affected set will be large. Run
what the script lists, which is the affected scope, not a whole-repo run. There
are no frontend changes.

## Scope

**In scope:**
- `backend/utils/outbound.go` and `outbound_test.go` (new)
- `backend/utils/garage.go`, `backend/utils/cluster_probe.go`: set
  `Transport`
- `backend/router/proxy.go`, `backend/router/oidc.go`: set `Transport`
- `backend/router/browse.go` `newS3Client`: set `awsConfig.HTTPClient`
- `backend/main.go`: load right after `flag.Parse()`
- Tests next to each changed file, where a TLS round trip is practical
- `README.md`: the table row and the subsection
- `CLAUDE.md`: one sentence under "Config resolution" naming
  `EXTRA_CA_CERTS` and `utils.Outbound`, and the rule that a new outbound
  client to Garage or the provider must use it

**Out of scope — do NOT touch:**
- `update.go`, `selfupdate.go` (GitHub, public CA)
- `contrib/garage-update/` (it runs `curl` on the host, which has its own
  trust store)
- Any `InsecureSkipVerify`, anywhere
- Per-cluster CA files. One bundle can hold every CA you need.

## Git workflow

- Branch: `feat/extra-ca-certs` from `main`.
- Commits: `feat(tls): trust extra CA certificates for outbound connections`
  (`outbound.go`, `main.go`, wiring, tests), then `docs: explain EXTRA_CA_CERTS`,
  each ending with the session's attribution line.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: `outbound.go`

Implement Design 1–3. `LoadExtraCAs("")` is a no-op returning `(0, nil)`.
Parse with `pem.Decode` in a loop and `x509.ParseCertificate`. Skip non-
`CERTIFICATE` blocks without counting them. Zero certificates found →
error `no PEM certificates in <path>`.

Tests (`outbound_test.go`). Generate certificates in the test; never commit a
key or certificate file:
1. `httptest.NewTLSServer`: a request through `&http.Client{Transport:
   utils.Outbound}` **fails** with an unknown-authority error before loading.
2. Write `srv.Certificate()` as PEM to `t.TempDir()`, then `LoadExtraCAs` →
   `(1, nil)`. The same request now **succeeds**.
3. A public-CA-style check that the system pool is kept: assert the loaded
   pool is a superset by checking that `x509.SystemCertPool()` subjects still
   verify. If the test environment has no system pool, skip that assertion
   with `t.Skip` and a message.
4. A file with two certificates (two test servers) → `(2, nil)`, and both
   servers are reachable.
5. A missing file → error. A file of junk → error. A PEM with only a
   `PRIVATE KEY` block → error. In none of these does the transport change (a
   request to server 1 still fails if it failed before).
6. `LoadExtraCAs("")` → `(0, nil)`, transport unchanged.

Reset the transport between tests with a small unexported helper. Tests in the
`utils` package may call it.

**Verify**: `cd backend && go test -race ./utils/ -run Outbound -v` → PASS.

### Step 2: Wire the clients, then startup

Design 4 for each client. In `main.go`, right after `flag.Parse()`:

```go
if n, err := utils.LoadExtraCAs(os.Getenv("EXTRA_CA_CERTS")); err != nil {
	log.Fatalf("EXTRA_CA_CERTS: %v", err)
} else if n > 0 {
	log.Printf("trusting %d extra CA certificates from %s", n, os.Getenv("EXTRA_CA_CERTS"))
}
```

Tests, one TLS round trip per client. Each starts an `httptest.NewTLSServer`
standing in for the service and calls `LoadExtraCAs` with its certificate:
1. `Cluster.Fetch` against a TLS admin fake (`API_BASE_URL=https://...`) →
   succeeds. Without loading → fails with unknown authority.
2. `ProxyHandler` → the proxied request reaches the TLS fake.
3. `ProbeCluster` → admin OK over TLS.
4. **S3:** a TLS variant of the fake S3. Either add a
   `newS3FixtureTLS` that uses `httptest.NewTLSServer` for the S3 server, or
   parametrize `newS3Fixture`. Then a `GET /browse/{bucket}` listing succeeds.
5. **OIDC discovery** against a TLS fake provider (`newFakeProvider` in
   `oidc_test.go` uses `httptest.NewServer`; give it a TLS option the same
   way) → setup succeeds.

The transport is process-global, so these tests can't run in parallel with
each other. Reset it in `t.Cleanup`.

**Verify**: the affected Go command → `ok`. `gofmt`/`vet` → clean. **Commit.**

### Step 3: Prove the tests can fail

One at a time, restoring after each:
1. Remove `Transport: utils.Outbound` from `adminHTTPClient` → Step 2 test 1
   fails.
2. Don't set `awsConfig.HTTPClient` → Step 2 test 4 fails.
3. Make `LoadExtraCAs` replace the pool instead of adding to the system pool →
   Step 1 test 3 fails (or report that it was skipped for lack of a system
   pool here, and name the test that would catch it on a normal host).

Report all three. `git status --porcelain` is clean.

### Step 4: Docs

Write Design 6. **Commit.**

### Step 5: Live check (report; don't block)

If a local Garage is available, put a TLS reverse proxy (Caddy `tls
internal`) in front of its admin and S3 ports. Point `API_BASE_URL` /
`S3_ENDPOINT_URL` at it, and confirm the console fails with "unknown authority"
without `EXTRA_CA_CERTS` and works with Caddy's root certificate in it. Say
whether you ran this. Never point it at a remote or production Garage.

## Done criteria

- [ ] All tests pass. Step 3's mutations each failed (or the documented skip
      applies), and were reverted.
- [ ] `grep -rn InsecureSkipVerify backend --include=*.go | grep -v _test` is empty.
- [ ] Every client marked "yes" in the Current state table uses
      `utils.Outbound` or `OutboundTLSConfig()`.
- [ ] `git diff --stat` lists only in-scope files. The README documents the
      variable and the deliberate absence of a skip switch.

## STOP conditions

- The AWS SDK's buildable client won't take the TLS config the way Design 4
  says. Report what it accepts. Don't swap the SDK's HTTP client for a bare
  `http.Client` without saying so.
- A test can't be written without committing a key or certificate file.
- You're about to add `InsecureSkipVerify` or a skip switch.
- A verification fails twice after a reasonable fix attempt.

## Maintenance notes

- Any new outbound client to Garage or the sign-in provider must use
  `utils.Outbound` (or `OutboundTLSConfig()` for SDKs that build their own
  transport). Otherwise it silently ignores `EXTRA_CA_CERTS`.
- Certificates are read once at startup. Renewing a CA means restarting the
  service, the same as any other setting.
- If an image variant ever ships without a system CA bundle, the loaded pool
  falls back to the extra certificates alone. Design 1 handles that, and the
  log line makes it visible.
