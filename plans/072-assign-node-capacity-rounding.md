# Plan 072: Stop Assign Node from rounding a node's capacity down

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Drift check (run first)**:
> ```
> git diff --stat af17928..HEAD -- src/pages/cluster/
> ```
> Then confirm the "Current state" excerpts match. On a mismatch, STOP.

## Status

- **Priority**: P1 (saving the dialog unchanged can shrink a node's share of
  the cluster)
- **Effort**: S
- **Risk**: LOW
- **Depends on**: —
- **Category**: bug
- **Planned at**: commit `af17928` (v4.3.0), 2026-12-17
- **Source**: upstream issue khairul169/garage-webui#41. Still reproducible
  here.

## Why this matters

Open **Assign Node** on a node whose capacity is 1.8 TB, and the form shows
**1 TB**. If the operator changes anything else (a tag, the zone) and saves,
the node is written back to the layout as **1 TB**. Garage then rebalances
data away from it. The value is truncated, not rounded: `Math.floor`.

The input also can't hold a decimal reliably: a 1.5 TB disk has to be typed as
1500 GB.

## Current state

### `src/pages/cluster/schema.ts`

```ts
export const capacityUnits = ["MB", "GB", "TB"] as const;
...
export const calculateCapacity = (
  value?: number | null,
  unit?: (typeof capacityUnits)[number]
) => {
  if (!value || !unit) return 0;
  return value * 1000 ** (capacityUnits.indexOf(unit) + 2);
};

export const parseCapacity = (value?: number | null) => {
  if (!value) {
    return { value: 0, unit: undefined };
  }

  for (let i = capacityUnits.length - 1; i >= 0; i--) {
    if (value >= 1000 ** (i + 2)) {
      return {
        value: Math.floor(value / 1000 ** (i + 2)),
        unit: capacityUnits[i],
      };
    }
  }

  return { value, unit: undefined };
};
```

The schema field is `capacity: z.coerce.number<number>().nullish()`.

### `src/pages/cluster/components/assign-node-dialog.tsx`

It fills the form from `parseCapacity(data.capacity)` (around line 58) and
submits `calculateCapacity(values.capacity, values.capacityUnit)` (around line
108). Read the capacity input's markup to see whether it sets `step`. A
`type="number"` input without `step` rejects `1.8` in browser validation.

### Garage

A layout role's `capacity` is an integer number of **bytes**.

## Design (decided — do not reopen)

1. **Pick the unit that shows the value exactly, with at most 3 decimals.**
   `parseCapacity` tries TB, then GB, then MB, and uses the largest unit where
   `value / unitSize` has at most three decimal places. Otherwise it uses the
   largest unit ≥ 1, rounded to 3 decimals. Examples:
   - `1_800_000_000_000` → `{1.8, "TB"}`
   - `900_000_000_000` → `{900, "GB"}`
   - `1_234_567_000_000` → `{1.234567, ...}` → `{1234.567, "GB"}`, which is
     exact
   - `500_000_000` → `{500, "MB"}`
   - below 1 MB → `{value in MB, rounded to 3 decimals, "MB"}`, never
     `unit: undefined`
2. **No silent shrink.** `calculateCapacity` returns `Math.round(value *
   unitSize)`: an integer number of bytes. If the form's capacity and unit are
   unchanged from what was loaded, the dialog sends the **original byte
   value**, not the round-tripped one. That way a 1.2345678 TB node stays
   exactly that many bytes when only a tag changed. Implement it by keeping the
   loaded bytes and comparing the parsed pair on submit.
3. **The input accepts decimals:** `step="any"` and `min` 0 on the capacity
   input.
4. Gateway nodes (`capacity === null`) keep working exactly as now.

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected tests | `pnpm exec vitest related --run src/pages/cluster/schema.ts src/pages/cluster/components/assign-node-dialog.tsx` | pass |
| Typecheck / lint | `pnpm run typecheck && pnpm run lint` | clean |

Use `npx --yes pnpm@9.15.9` if `pnpm` isn't on PATH. Run only the affected
tests.

## Scope

**In scope:** `src/pages/cluster/schema.ts`,
`src/pages/cluster/components/assign-node-dialog.tsx`, and their tests (new
`schema.test.ts` if none exists, and a dialog test).

**Out of scope:** `nodes-list.tsx`'s capacity display (the decimal vs binary
divider note in `plans/README.md` "considered and rejected" stays rejected),
the backend, and any other layout action.

## Git workflow

- Branch: `fix/assign-node-capacity` from `main`.
- One commit: `fix(cluster): keep a node's capacity exact in Assign Node`,
  ending with the session's attribution line.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: The two functions

Implement Design 1–2 in `schema.ts`. Tests (`schema.test.ts`):
1. `parseCapacity` table, covering every example in Design 1, plus:
   - `0` and `null` → `{0, undefined}` (unchanged)
   - `1e12` → `{1, "TB"}`
   - `999_999_999_999` → `{1000, "GB"}`. It's exact in no unit to 3
     decimals, so the fallback rounds 999.999999999 GB. Design 2 is what keeps
     the original bytes when this is saved unchanged.
2. **Round trip:** for 200 random byte values between 1 MB and 100 TB,
   `calculateCapacity(parseCapacity(b))` is within `0.0005 × unitSize` of `b`
   and is an integer.
3. `calculateCapacity(1.8, "TB")` === `1_800_000_000_000`.

**Verify**: `pnpm exec vitest related --run src/pages/cluster/schema.ts` → pass.

### Step 2: The dialog

Design 2's "unchanged sends the original" rule, and Design 3's input
attributes. Tests (mock the layout mutation the way the other cluster tests do;
check `src/pages/cluster/` for an existing pattern):
1. A node of `1_800_000_000_000` opens showing `1.8` and `TB`.
2. Changing only a tag and saving sends capacity `1_800_000_000_000`.
3. A node of `1_234_567_890_123` with only a tag changed sends exactly
   `1_234_567_890_123`.
4. Typing `1.5` TB sends `1_500_000_000_000`.
5. A gateway node still sends `capacity: null`.

**Verify**: typecheck, lint and the affected tests → clean.

### Step 3: Prove the tests can fail

One at a time, restoring after each:
1. Put `Math.floor` back in `parseCapacity` → Step 2 test 1 fails.
2. Always send the round-tripped value → Step 2 test 3 fails.

Report both, then **commit**. `git status --porcelain` is clean.

## Done criteria

- [ ] All tests pass. Step 3's mutations each failed, and were reverted.
- [ ] `grep -n "Math.floor" src/pages/cluster/schema.ts` → empty.
- [ ] `git diff --stat` lists only in-scope files.

## STOP conditions

- The layout request shape differs from what the dialog builds today (for
  example, capacity sent as a string). Report it.
- A verification fails twice after a reasonable fix attempt.

## Maintenance notes

- Capacity is decimal (1 TB = 10¹² bytes) here and in Garage's CLI. Keep it
  that way. Switching to binary units would silently change every number an
  operator types.
