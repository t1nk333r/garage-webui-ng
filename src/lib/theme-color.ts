import { Design } from "@/app/designs";

/**
 * Converts a daisyUI OKLCH triple ("25.3% 0.0159 252.4", the form daisyUI
 * keeps in its `--b1`-style variables) to an sRGB hex color. Browsers differ
 * on which color syntaxes `<meta name="theme-color">` accepts, and hex is the
 * one they all read. Returns null for anything that is not such a triple.
 */
export const oklchTripleToHex = (triple: string): string | null => {
  const match = /^([\d.]+)(%?)\s+([\d.]+)\s+([\d.]+)$/.exec(triple.trim());
  if (!match) return null;
  const L = Number(match[1]) / (match[2] ? 100 : 1);
  const C = Number(match[3]);
  const h = (Number(match[4]) * Math.PI) / 180;
  if (![L, C, h].every(Number.isFinite)) return null;

  const a = C * Math.cos(h);
  const b = C * Math.sin(h);
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
  const linear = [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ];

  return (
    "#" +
    linear
      .map((c) => {
        const v = Math.min(1, Math.max(0, c));
        const encoded =
          v <= 0.0031308 ? 12.92 * v : 1.055 * v ** (1 / 2.4) - 0.055;
        return Math.round(encoded * 255)
          .toString(16)
          .padStart(2, "0");
      })
      .join("")
  );
};

/**
 * Points `<meta name="theme-color">` at the color the current theme paints
 * behind the top bar on a phone: base-100 in the refined design, base-200 in
 * the original one. An installed app colors its title bar or status bar with
 * it, so it follows the theme and design the user picked rather than the
 * manifest's fixed Dark Pastel. Does nothing when the stylesheet's variables
 * cannot be read (jsdom).
 */
export const applyThemeColor = (design: Design) => {
  const variable = design === "original" ? "--b2" : "--b1";
  const value = getComputedStyle(document.documentElement)
    .getPropertyValue(variable)
    .trim();
  const hex = value ? oklchTripleToHex(value) : null;
  if (!hex) return;

  let meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]');
  if (!meta) {
    meta = document.createElement("meta");
    meta.name = "theme-color";
    document.head.appendChild(meta);
  }
  meta.content = hex;
};
