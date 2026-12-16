// https://daisyui.com/docs/themes/
//
// The first entry is the default. Three palettes, each in light and dark:
// Pastel, Mono and Drivetek, all set in tailwind.config.js ("pastel" starts
// from daisyUI's stock theme). Every theme takes pastel's shape tokens, so
// only the colors differ.
//
// Each theme meets these against base-100: text and muted text (base-content
// at 60%) 4.5:1, every status color as text 4.5:1, and primary 3:1, since it
// marks icons, focus outlines and chart lines. A new theme should too.

export const themes = [
  "dark-pastel",
  "pastel",
  "mono",
  "dark-mono",
  "drivetek",
  "dark-drivetek",
] as const;

export type Themes = (typeof themes)[number];

export const DEFAULT_THEME: Themes = themes[0];

// Themes rendered on a dark surface. Charts pick their palette from this, so a
// new dark theme must be added here or its chart colors will be the light set.
export const darkThemes: ReadonlySet<Themes> = new Set<Themes>([
  "dark-pastel",
  "dark-mono",
  "dark-drivetek",
]);

/**
 * Stock daisyUI themes that were offered until 4.3, each mapped to the kept
 * theme closest to it in color, so a browser that chose one keeps a similar
 * look. They went because their muted or status text failed contrast, and
 * most were near copies of a kept theme.
 */
export const retiredThemes: Readonly<Record<string, Themes>> = {
  dark: "dark-pastel",
  dim: "dark-pastel",
  dracula: "dark-pastel",
  night: "dark-drivetek",
  cupcake: "pastel",
  corporate: "pastel",
  nord: "pastel",
  valentine: "pastel",
  winter: "drivetek",
};

/** Display name for a theme: "dark-pastel" → "Dark Pastel". */
export const themeLabel = (theme: Themes) =>
  theme
    .split("-")
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(" ");
