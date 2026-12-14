// The look of the app's shell and controls, chosen separately from the color
// theme: every design draws its colors from the active daisyUI theme.
//
// "refined" is the current look. "original" is the layout that shipped up to
// 3.11, kept whole so anyone can switch back in Settings → Appearance or the
// top bar's appearance menu. The first entry is the default.

export const designs = ["refined", "original"] as const;

export type Design = (typeof designs)[number];

export const DEFAULT_DESIGN: Design = designs[0];

export const designInfo: Record<Design, { label: string; description: string }> = {
  refined: {
    label: "Refined",
    description: "Inter type, a quieter sidebar and denser tables",
  },
  original: {
    label: "Original",
    description: "The layout from 3.11 and earlier",
  },
};
