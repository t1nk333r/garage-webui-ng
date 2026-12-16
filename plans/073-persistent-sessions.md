# Plan 073: Keep sessions across restarts, in the user database

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Drift check (run first)**:
> ```
> git diff --stat af17928..HEAD -- backend/utils/session.go backend/store/ backend/main.go
> ```
> Then confirm the "Current state" excerpts match. On a mismatch, STOP.

## Status

- **Priority**: P2
- **Effort**: M
- **Risk**: MED (authentication; a mistake logs everyone out or keeps a
  session alive that shouldn't be)
- **Depends on**: —
- **Category**: feature / operations
- **Planned at**: commit `af17928` (v4.3.0), 2026-12-17
- **Source**: upstream issue khairul169/garage-webui#56 (sessions fail behind a
  load balancer), and our own deploys: every update and restart logs every
  user out, because sessions live only in memory.

## Why this matters

Sessions use scs with its default **in-memory** store. So:
- every restart or update (`garage-update` restarts the unit) signs every user
  out, mid-task;
- running two instances behind a load balancer fails at random, because each
  instance knows only its own sessions.

The app already has a SQLite database it owns (`backend/store/`). Putting
sessions there fixes restarts outright. For load balancing, it doesn't make
SQLite a shared database (the user table isn't shared either). The README
says so, and recommends sticky sessions or a single instance.

## Current state

### `backend/utils/session.go`

`InitSessionManager()` builds `scs.New()`, sets `Lifetime`
(`SESSION_LIFETIME_HOURS`, default 24) and `IdleTimeout`
(`SESSION_IDLE_TIMEOUT_HOURS`, default 2) and cookie settings, and returns the
manager. No `Store` is set, so scs uses `memstore`. scs is **v2.8.0**, which
has `SessionManager.HashTokenInStore`.

### `backend/main.go`

`sessionMgr := utils.InitSessionManager()` runs **before** the database
opens (`store.Open(dbPath)` around 50 lines later, then `store.SetDefault`).
The order has to change so the store exists when the session store is
attached.

### `backend/store/store.go`

- `migrations` is **append-only**. Entries 1–4 exist (users, OIDC link, its
  unique index, clusters). A new entry is version 5.
- The pool is `SetMaxOpenConns(1)`, with `busy_timeout(5000)` and WAL.
- Driver: `modernc.org/sqlite`, registered as `sqlite`. A cgo driver is
  impossible (see CLAUDE.md).

### Session behavior that must not change

- `Renew` on every privilege change (login, setup, password change, role
  change).
- Plan 052: every authenticated request is revalidated against the user
  table. A deleted or demoted user's session stops working even if the
  session row survives.
- `IdleTimeout` + `Lifetime`. scs enforces both from the session's own
  deadline data, whatever the store.

## Design (decided — do not reopen)

1. **Our own scs store in `backend/store/sessions.go`**, not the separate
   `scs/sqlite3store` module. It's ~60 lines, it keeps the table in our
   append-only migrations, and it adds no dependency. Implement `scs.Store`:
   `Find(token) (b []byte, found bool, err error)`, `Commit(token, b,
   expiry)` (upsert), `Delete(token)`. `Find` treats an expired row as not
   found.
2. **Migration 5:**
   ```sql
   CREATE TABLE sessions (
     token  TEXT PRIMARY KEY,
     data   BLOB NOT NULL,
     expiry INTEGER NOT NULL   -- Unix seconds
   );
   CREATE INDEX sessions_expiry ON sessions(expiry);
   ```
3. **Tokens are hashed at rest:** `sessMgr.HashTokenInStore = true`. A copy of
   the database (a backup, `garage-update`'s `users.db` backups) must not hand
   out live sessions. scs then passes the store a SHA-256 of the token, so
   `Find`, `Commit` and `Delete` need nothing special.
4. **Cleanup:** a goroutine deletes rows with `expiry < now` every 5 minutes,
   started by the store and stopped when the store closes (`Close`, or a
   context). It logs only on error.
5. **Startup order:** open the database first, then
   `InitSessionManager(st)`, which sets `sessMgr.Store` to the session store
   when `st` is non-nil. Tests and tools that pass `nil` keep the memory store,
   so existing handler tests that build a session manager without a database
   keep working unchanged.
6. **Every existing session is ended once.** Sessions that were in memory are
   gone at the restart that ships this, and that's acceptable: the release
   notes say "you will be signed out once". There's no migration of in-memory
   sessions.
7. **Load balancers:** the README's session paragraph says sessions now
   survive restarts, are stored in the user database, and that more than one
   instance needs sticky sessions (or one instance), since the database is
   per instance.
8. **Flag:** none. Persistent sessions are simply how it works now.

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected Go tests | `git diff --name-only --no-renames main \| .github/scripts/go-affected.sh \| xargs -r go -C backend test -race` | `ok` for each listed package |
| Go gates | `cd backend && gofmt -l . && go vet ./... && go build ./...` | no output |

`utils` and `store` are widely imported, so the affected set is large. Run what
the script lists, which is the affected scope, not a whole-repo run. There are
no frontend changes.

## Scope

**In scope:**
- `backend/store/store.go`: append migration 5, start and stop the cleanup
- `backend/store/sessions.go` and `sessions_test.go` (new)
- `backend/utils/session.go`: `InitSessionManager` takes the store and sets
  `Store` and `HashTokenInStore`
- `backend/main.go`: order and wiring
- Callers of `InitSessionManager` in tests, updated mechanically to pass `nil`
- `README.md`: the sessions paragraph (Design 7)
- `docs/authentication.md`: where it describes sessions as in-memory
- `CLAUDE.md`: the "in-memory storage" phrase in the auth paragraph, and the
  restart-logs-everyone-out note if one exists

**Out of scope — do NOT touch:**
- Editing migrations 1–4 (append only)
- `SetMaxOpenConns(1)`
- Session lifetimes and cookie flags
- Plan 052's revalidation
- A Redis or Postgres store. Recorded as rejected: the user table is SQLite
  per instance, so a shared session store alone wouldn't make several
  instances work.

## Git workflow

- Branch: `feat/persistent-sessions` from `main`.
- Commits: `feat(store): keep sessions in the user database` (store, migration,
  tests), then `feat(auth): sessions survive restarts` (wiring, docs), each
  ending with the session's attribution line.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: The store and the migration

`sessions.go` per Design 1, 2 and 4. Tests (`sessions_test.go`, against a
temp-file database opened with `store.Open`):
1. `Commit` then `Find` → the same bytes, `found=true`.
2. `Commit` twice on one token → one row, the second data.
3. `Delete` → `Find` returns `found=false`.
4. A row with an expiry in the past → `Find` returns `found=false`, and the
   cleanup pass removes it, while a live row survives.
5. **Survives reopening:** commit, close the store, open the same path again,
   and `Find` returns the row. This is the point of the plan.
6. The migration runs once: reopening doesn't fail and doesn't duplicate.
   `schema_migrations` records version 5.
7. Concurrency: 50 goroutines committing and finding distinct tokens, under
   `-race`, with no error. That holds with `SetMaxOpenConns(1)` and
   `busy_timeout`.

**Verify**: `cd backend && go test -race ./store/ -run Session -v` → PASS. **Commit.**

### Step 2: Wire it in

Per Design 3 and 5. Then tests through the real middleware chain (follow the
existing auth handler tests, which serve through `sessMgr.LoadAndSave`):
1. **A login survives a restart:** log in against manager A (database file D),
   build manager B on the same D (a fresh process in effect), and a request
   with A's cookie is authenticated by B.
2. **Logout really ends it:** log out through A, and B rejects the old cookie.
3. **The token is not stored in the clear:** after login, the `sessions`
   table holds no row whose `token` equals the cookie value.
4. **A deleted user's surviving session is refused** (plan 052 still holds
   across a restart).
5. `InitSessionManager(nil)` still works for the existing tests. They pass
   unchanged apart from the mechanical `nil` argument.

**Verify**: the affected Go command → `ok`. `gofmt`/`vet` → clean.

### Step 3: Prove the tests can fail

One at a time, restoring after each:
1. Don't set `sessMgr.Store` (back to memory) → Step 2 test 1 fails.
2. Set `HashTokenInStore = false` → Step 2 test 3 fails.
3. Make `Find` ignore expiry → Step 1 test 4 fails.

Report all three.

### Step 4: Docs

Write Design 6–7 into the README, `docs/authentication.md` and `CLAUDE.md`
(see Scope). **Commit.** `git status --porcelain` is clean.

## Done criteria

- [ ] All tests pass. Step 3's mutations each failed, and were reverted.
- [ ] Migrations 1–4 are byte-identical (`git diff af17928..HEAD -- backend/store/store.go` shows only an appended entry and the cleanup wiring).
- [ ] `git diff --stat` lists only in-scope files.
- [ ] No new Go module dependency (`git diff af17928..HEAD -- backend/go.mod` is empty).

## STOP conditions

- scs v2.8.0's `Store` interface or `HashTokenInStore` differs from what Design
  1 and 3 assume. Report the actual signatures.
- The session store contends with the user queries badly enough that a test
  times out under `SetMaxOpenConns(1)`. Report it; don't raise the pool size
  (see CLAUDE.md for why).
- You're about to edit an existing migration.
- A verification fails twice after a reasonable fix attempt.

## Maintenance notes

- `garage-update` backs up `users.db` before every update. Those backups now
  contain session rows, but only token hashes, which can't be replayed. That's
  why `HashTokenInStore` is not optional.
- If the app ever supports several instances properly, sessions and users
  must move to a shared database **together**. A shared session store alone
  isn't enough.
