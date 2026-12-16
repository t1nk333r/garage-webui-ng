# Plan 067: Add Mono and Drivetek color themes (light and dark of each)

> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving on. Touch
> only the files listed as in scope. If any STOP condition occurs, stop and
> report. Do **not** edit `plans/README.md`.
>
> **Drift check (run first)**:
> ```
> git diff --stat 3877dfb..HEAD -- tailwind.config.js src/app/themes.ts src/pages/settings/appearance-tab.tsx THIRD_PARTY_NOTICES.md README.md
> ```
> Then confirm the "Current state" excerpts match. On a mismatch, STOP.

## Status

- **Priority**: P3
- **Effort**: S
- **Risk**: LOW
- **Depends on**: —
- **Category**: feature (appearance)
- **Planned at**: commit `3877dfb`, 2026-12-17
- **Requested by**: the maintainer, 2026-12-17: the genebit fork's themes, and
  "colorscheme of drivetek not the whole brand".

## Why this matters

The maintainer asked for two new palettes, each as a light and a dark theme:

1. **Mono**: the monochrome look of the
   [genebit/s3-garagehq-webui](https://github.com/genebit/s3-garagehq-webui)
   fork (its "monochrome take on Coolify's design language", 2026-11-30). It
   uses neutral grays only, the accent is the foreground itself (near-black on
   light, near-white on dark), and red, green and amber appear only for real
   statuses.
2. **Drivetek**: the Drivetek **colors only**, navy `#0A1F44` and teal
   `#00B8A9`. "Not the whole brand" means: no fold-D mark, no DRIVETEK.
   wordmark, no favicon or manifest change, no font change, no "Drivetek
   Connect" text anywhere. The theme's name in the picker is the only place the
   word appears.

This plan covers **colors only**. genebit's other look changes (Geist fonts,
13 px type scale, tactile 2 px button edges, card-in-well surfaces) are
layout and typography. Our two designs (`refined`, `original`) own those, and
every theme shares pastel's shape tokens on purpose (see `tailwind.config.js`).
Don't port them.

## Current state

### `src/app/themes.ts`

```ts
export const themes = [
  "dark-pastel",
  "pastel",
  "dark",
  "dracula",
  ...
  "winter",
] as const;
...
export const DEFAULT_THEME: Themes = themes[0];
...
export const darkThemes: ReadonlySet<Themes> = new Set<Themes>([
  "dark-pastel",
  "dark",
  "dracula",
  "dim",
  "night",
]);
```

### `tailwind.config.js`

A local theme object `darkPastel` (daisyUI v4 color keys: `primary`,
`primary-content`, …, `base-100/200/300`, `base-content`, `info` … `error` and
their `-content`, plus `"color-scheme"`). Then:

```js
const themeConfig = themes.map((name) => ({
  [name]: {
    ...(name === "dark-pastel" ? darkPastel : colorsOnly(stockThemes[name])),
    ...pastelShape,
  },
}));
```

A name that isn't `dark-pastel` is looked up in daisyUI's stock themes, so a
new local theme needs a lookup table instead of that ternary.

### What reads themes (no change needed, but verify)

- `src/pages/settings/appearance-tab.tsx`: one swatch per entry in `themes`
  showing `primary`, `secondary`, `accent`, `neutral`.
- `darkThemes` picks the chart palette (`src/pages/home/chart-colors.ts`,
  `theme-palette.ts`).
- `src/lib/theme-color.ts`: the `<meta name="theme-color">` from base-100
  (refined) or base-200 (original).
- `src/pages/buckets/manage/overview/listing-theme.ts`: directory listing page
  colors, read off the compiled variables.
- `src/stores/app-store.ts`: persists the theme name. Adding names doesn't
  change the stored shape, so **no `migrateAppState` change** (an unknown name
  already falls back to the default).

## The palettes (decided; contrast already checked)

Contrast is WCAG 2 relative luminance. Every `*-content` on its fill is
**≥ 4.5:1**, and `base-content` on base-100 and base-200 is ≥ 11:1. Fills
whose `text-*` class the app also uses (`text-primary` ×7, `text-warning` ×14,
`text-secondary` ×2) are ≥ 4.5:1 on base-100 too. The exception is `accent`,
which is used only as a fill (`bg-accent text-accent-content` in
`icon-tile.tsx`).

### `mono` (light)

Values from genebit's `:root` tokens in `src/app/styles.css` (panel #fff,
canvas oklch 98.5%, border hsl 0 0% 89%, foreground hsl 0 0% 9%). Statuses
darkened to pass as text on white.

| key | value | content | ratio |
|---|---|---|---|
| base-100 / 200 / 300 | `#ffffff` / `#fafafa` / `#e3e3e3` | base-content `#171717` | 17.9 |
| primary | `#171717` | `#fafafa` | 17.2 |
| secondary | `#525252` | `#ffffff` | 7.8 |
| accent | `#ebebeb` | `#171717` | 15.0 |
| neutral | `#262626` | `#fafafa` | 14.5 |
| info | `#404040` | `#ffffff` | ≥ 7.8 |
| success | `#15803d` | `#ffffff` | 5.0 |
| warning | `#b45309` | `#ffffff` | 5.0 |
| error | `#c62828` | `#ffffff` | 5.6 |
| color-scheme | `light` | | |

### `dark-mono`

From genebit's `.dark` tokens (canvas #0a0a0a, panel #121212, border hsl 0 0%
14%, foreground hsl 0 0% 96%; statuses from `--ui-success/warning/error`,
approximated in hex).

| key | value | content | ratio |
|---|---|---|---|
| base-100 / 200 / 300 | `#121212` / `#0a0a0a` / `#242424` | base-content `#f5f5f5` | 17.2 |
| primary | `#f5f5f5` | `#0a0a0a` | 18.2 |
| secondary | `#a3a3a3` | `#0a0a0a` | 7.8 |
| accent | `#292929` | `#f5f5f5` | 13.3 |
| neutral | `#262626` | `#f5f5f5` | 13.9 |
| info | `#d4d4d4` | `#0a0a0a` | ≥ 7.8 |
| success | `#4ade80` | `#0a0a0a` | 11.4 |
| warning | `#facc15` | `#0a0a0a` | 12.9 |
| error | `#f87171` | `#0a0a0a` | 7.2 |
| color-scheme | `dark` | | |

### `drivetek` (light)

White surfaces with navy ink. Navy is the primary and teal the accent,
matching how the Drivetek apps use them (teal is "the accent color").

| key | value | content | ratio |
|---|---|---|---|
| base-100 / 200 / 300 | `#ffffff` / `#f3f6fa` / `#dce3ee` | base-content `#0a1f44` | 16.2 |
| primary | `#0a1f44` | `#ffffff` | 16.2 |
| secondary | `#1d3a6e` | `#ffffff` | 11.2 |
| accent | `#00b8a9` | `#0a1f44` | 6.5 |
| neutral | `#0a1f44` | `#ffffff` | 16.2 |
| info | `#1d4ed8` | `#ffffff` | 6.7 |
| success | `#15803d` | `#ffffff` | 5.0 |
| warning | `#b45309` | `#ffffff` | 5.0 |
| error | `#c62828` | `#ffffff` | 5.6 |
| color-scheme | `light` | | |

### `dark-drivetek`

Navy surfaces, with teal as the primary and accent. The page background
(base-200) is the brand navy itself.

| key | value | content | ratio |
|---|---|---|---|
| base-100 / 200 / 300 | `#102a57` / `#0a1f44` / `#1d3a6e` | base-content `#e6ecf5` | 11.9 |
| primary | `#00b8a9` | `#0a1f44` | 6.5 |
| secondary | `#93b4f0` | `#0a1f44` | 7.8 |
| accent | `#00b8a9` | `#0a1f44` | 6.5 |
| neutral | `#1d3a6e` | `#e6ecf5` | 9.4 |
| info | `#60a5fa` | `#0a1f44` | 6.4 |
| success | `#4ade80` | `#0a1f44` | 9.3 |
| warning | `#fbbf24` | `#0a1f44` | 9.7 |
| error | `#f87171` | `#0a1f44` | 5.9 |
| color-scheme | `dark` | | |

Names follow the existing `dark-pastel` / `pastel` pattern, so `themeLabel`
renders "Mono", "Dark Mono", "Drivetek", "Dark Drivetek" with no change.

## Commands you will need

| Purpose | Command | Expected |
|---|---|---|
| Affected tests | `pnpm exec vitest related --run src/app/themes.ts tailwind.config.js src/pages/settings/appearance-tab.tsx` | all pass |
| Typecheck / lint | `pnpm run typecheck && pnpm run lint` | clean, 0 warnings |
| Build (compiles the themes) | `pnpm run build` | exit 0 |

Run only the affected tests (user rule). No Go changes.

## Scope

**In scope:**
- `tailwind.config.js`: four local theme objects and a name → theme lookup
  replacing the `dark-pastel` ternary
- `src/app/themes.ts`: four names, two of them in `darkThemes`, and the
  header comment (local themes are now several, not just `dark-pastel`)
- `src/app/themes.test.ts` (new, small)
- `src/pages/settings/appearance-tab.test.tsx`: only if a count or a list
  assertion breaks
- `THIRD_PARTY_NOTICES.md`: a short entry crediting the Mono palette to
  genebit/s3-garagehq-webui. Its `LICENSE` is the same MIT text, © 2024 Khairul
  Hidayat, already reproduced in our `LICENSE`, so point at that rather than
  repeating it.
- `README.md` line 39: "Eleven light and dark themes" → "Fifteen", and name
  the two new pairs in a few words

**Out of scope — do NOT touch:**
- `DEFAULT_THEME` (stays `dark-pastel`), `migrateAppState`, the store shape
- `src/app/refined.css`, `src/components/refined/`, `src/components/modern/`,
  fonts, shapes (`pastelShape` still spreads over every theme)
- Any logo, icon, favicon, `public/site.webmanifest`, page title, or text
  containing "Drivetek" other than the theme name. The drivetek-brand skill's
  mark and wordmark are explicitly not part of this.
- `chart-colors.ts`: the dark categorical set is validated against a dark
  card and applies to both new dark themes through `darkThemes`. Check it in
  Step 4; don't change it.

## Git workflow

- Branch: `feat/mono-and-drivetek-themes` from `main`.
- One commit: `feat(themes): add Mono and Drivetek color themes`, ending with
  the session's attribution line.
- Do NOT push, open a PR, or merge.

---

## Steps

### Step 1: Theme objects

In `tailwind.config.js`, add `mono`, `darkMono`, `drivetek` and `darkDrivetek`
objects next to `darkPastel`, with exactly the values in the tables above.
Give each a one-line comment on its source (genebit's tokens, or the two
Drivetek colors), in the style of the `darkPastel` comment. Replace the
ternary with:

```js
const localThemes = {
  "dark-pastel": darkPastel,
  mono,
  "dark-mono": darkMono,
  drivetek,
  "dark-drivetek": darkDrivetek,
};
...
    ...(localThemes[name] ?? colorsOnly(stockThemes[name])),
```

### Step 2: Register the names

In `themes.ts`, insert after `"pastel"`: `"mono"`, `"dark-mono"`,
`"drivetek"`, `"dark-drivetek"`. Add `"dark-mono"` and `"dark-drivetek"` to
`darkThemes`. Update the header comment.

**Verify**: `pnpm run typecheck && pnpm run build` → exit 0, and
`grep -c 'data-theme=dark-drivetek' dist/assets/*.css` → ≥ 1 (daisyUI emits
`[data-theme=name]` selectors; adjust the grep to the exact emitted form if it
quotes the name).

### Step 3: Guard test

New `src/app/themes.test.ts`:
1. Every theme whose name starts with `dark-` is in `darkThemes`. That catches
   the next person who adds a dark theme and forgets the chart palette.
2. `themes[0]` is still `"dark-pastel"`.
3. `themeLabel("dark-drivetek") === "Dark Drivetek"`.

**Verify**: `pnpm exec vitest related --run src/app/themes.ts` → pass.

### Step 4: Look at it

Run `pnpm run dev:client` against any backend, or use the Vite preview of the
build. In Settings → Appearance, check each new theme in **both** designs
(refined and original):
- The swatch row shows four distinguishable colors (Mono's will be grays;
  that's intended).
- The sidebar's current-page marker, primary buttons, a warning alert, an
  error toast and a badge are all legible.
- The dashboard's usage chart on Dark Drivetek: series are distinguishable on
  the navy card. If two adjacent hues blur together, **report it**; don't
  change `chart-colors.ts`.
- The browser's top bar color follows the theme (`theme-color` meta).

Report what you checked, with a screenshot of the Appearance grid if you can
take one without extra tooling.

### Step 5: Notices and README

Add the `THIRD_PARTY_NOTICES.md` entry and the README sentence (see Scope).

### Step 6: Gates

`pnpm run typecheck && pnpm run lint`, then the affected-tests command → all
clean.

## Done criteria

- [ ] Four themes appear in Settings → Appearance with the labels above.
      Choosing one persists across reloads.
- [ ] `darkThemes` contains both new dark themes. `themes.test.ts` passes.
- [ ] `git diff --stat 3877dfb..HEAD` lists only in-scope files.
- [ ] `git grep -n -i drivetek -- src public index.html` matches only
      `src/app/themes.ts` (and its test).
- [ ] Typecheck, lint and build are clean.

## STOP conditions

- daisyUI rejects a value (it converts colors to OKLCH at build time, and all
  of these are plain hex, so this would be surprising). Report the error.
- A new theme makes text illegible somewhere the tables didn't foresee (for
  example, a component using `text-accent` on base-100). Report the component.
  Don't pick new values on your own.
- You're about to change a shared component, `refined.css`, or the shape
  tokens to make a theme look right.

## Maintenance notes

- A new local theme goes into `localThemes` in `tailwind.config.js` **and**
  `themes` in `themes.ts`, plus `darkThemes` if it's dark (the guard test
  enforces the last part for `dark-*` names).
- If Drivetek's colors change, update both Drivetek themes here. The source of
  truth is the maintainer's Drivetek brand kit (its "Colors" table).
