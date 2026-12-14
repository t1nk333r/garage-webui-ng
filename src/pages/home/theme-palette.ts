import { Themes } from "@/app/themes";

// The theme's own colors, in the order the refined design's charts use them.
// They are daisyUI's variable names: primary, secondary, accent, info,
// success, warning, error.
const seriesVars = ["p", "s", "a", "in", "su", "wa", "er"] as const;

export type ThemePalette = { series: string[]; other: string };

/**
 * Reads a theme's colors for a chart. daisyUI stores each one as an OKLCH
 * triple ("0.8 0.1 50") that only the built stylesheet knows, so a hidden
 * element scoped with data-theme reports them, as in listing-theme.ts.
 * Returns null when they cannot be read (the stylesheet is not loaded, as in
 * jsdom); the caller then keeps the fixed categorical palette.
 */
export const readThemePalette = (theme: Themes): ThemePalette | null => {
  if (typeof document === "undefined") return null;
  const probe = document.createElement("div");
  probe.setAttribute("data-theme", theme);
  probe.hidden = true;
  document.body.appendChild(probe);
  try {
    const style = getComputedStyle(probe);
    const read = (key: string) => style.getPropertyValue(`--${key}`).trim();
    const series = seriesVars.map(read);
    const content = read("bc");
    if (!content || series.some((value) => !value)) return null;
    return {
      series: series.map((value) => `oklch(${value})`),
      // "Other" is the text color at low strength, so it never reads as a
      // series of its own.
      other: `oklch(${content} / 0.3)`,
    };
  } finally {
    probe.remove();
  }
};
