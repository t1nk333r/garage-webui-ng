const stockThemes = require("daisyui/src/theming/themes");
const { themes } = require("./src/app/themes");

// Every theme shares pastel's element shapes (pill buttons, soft tab corners);
// only colors vary between themes. A stock theme's own `--*` shape tokens are
// dropped so corporate or nord cannot reintroduce square corners.
const pastelShape = Object.fromEntries(
  Object.entries(stockThemes.pastel).filter(([key]) => key.startsWith("--"))
);

const colorsOnly = (theme) =>
  Object.fromEntries(
    Object.entries(theme).filter(([key]) => !key.startsWith("--"))
  );

// A dark surface with pastel accents (Catppuccin Macchiato hues). Content
// colors on the accents are the dark base, since pastel fills are light.
const darkPastel = {
  "color-scheme": "dark",
  primary: "#f5a97f",
  "primary-content": "#1e2030",
  secondary: "#f5bde6",
  "secondary-content": "#1e2030",
  accent: "#8bd5ca",
  "accent-content": "#1e2030",
  neutral: "#494d64",
  "neutral-content": "#cad3f5",
  "base-100": "#24273a",
  "base-200": "#1e2030",
  "base-300": "#363a4f",
  "base-content": "#cad3f5",
  info: "#8aadf4",
  "info-content": "#1e2030",
  success: "#a6da95",
  "success-content": "#1e2030",
  warning: "#eed49f",
  "warning-content": "#1e2030",
  error: "#ed8796",
  "error-content": "#1e2030",
};

// Neutral grays with the foreground as the accent (near-black on light); red,
// green and amber only for statuses. After the monochrome palette of
// genebit/s3-garagehq-webui, with statuses darkened to pass as text on white.
// daisyUI's stock Pastel keeps its fills, but its primary and status colors
// are too pale to read on white. Each is darkened in OKLCH at its own hue
// until it passes: primary 3:1 (icons, focus outlines, chart lines), the
// status colors 4.5:1 as text. Warning moves from yellow to amber, which
// stays readable.
const pastel = {
  ...colorsOnly(stockThemes.pastel),
  primary: "#a286ac",
  "primary-content": "#161616",
  info: "#077cb0",
  "info-content": "#ffffff",
  success: "#038656",
  "success-content": "#ffffff",
  warning: "#b06100",
  "warning-content": "#ffffff",
  error: "#db3344",
  "error-content": "#ffffff",
};

const mono = {
  "color-scheme": "light",
  primary: "#171717",
  "primary-content": "#fafafa",
  secondary: "#525252",
  "secondary-content": "#ffffff",
  accent: "#ebebeb",
  "accent-content": "#171717",
  neutral: "#262626",
  "neutral-content": "#fafafa",
  "base-100": "#ffffff",
  "base-200": "#fafafa",
  "base-300": "#e3e3e3",
  "base-content": "#171717",
  info: "#404040",
  "info-content": "#ffffff",
  success: "#15803d",
  "success-content": "#ffffff",
  warning: "#b45309",
  "warning-content": "#ffffff",
  error: "#c62828",
  "error-content": "#ffffff",
};

// The dark side of Mono: near-white accent on near-black surfaces. After the
// `.dark` tokens of genebit/s3-garagehq-webui, statuses approximated in hex.
const darkMono = {
  "color-scheme": "dark",
  primary: "#f5f5f5",
  "primary-content": "#0a0a0a",
  secondary: "#a3a3a3",
  "secondary-content": "#0a0a0a",
  accent: "#292929",
  "accent-content": "#f5f5f5",
  neutral: "#262626",
  "neutral-content": "#f5f5f5",
  "base-100": "#121212",
  "base-200": "#0a0a0a",
  "base-300": "#242424",
  "base-content": "#f5f5f5",
  info: "#d4d4d4",
  "info-content": "#0a0a0a",
  success: "#4ade80",
  "success-content": "#0a0a0a",
  warning: "#facc15",
  "warning-content": "#0a0a0a",
  error: "#f87171",
  "error-content": "#0a0a0a",
};

// White surfaces with navy ink; navy #0a1f44 is the primary and teal #00b8a9
// the accent. Colors only, nothing else of the Drivetek brand.
const drivetek = {
  "color-scheme": "light",
  primary: "#0a1f44",
  "primary-content": "#ffffff",
  secondary: "#1d3a6e",
  "secondary-content": "#ffffff",
  accent: "#00b8a9",
  "accent-content": "#0a1f44",
  neutral: "#0a1f44",
  "neutral-content": "#ffffff",
  "base-100": "#ffffff",
  "base-200": "#f3f6fa",
  "base-300": "#dce3ee",
  // A shade darker than the brand navy (#0a1f44, still the primary), so that
  // muted text, base-content at 60%, reaches 4.5:1 on white.
  "base-content": "#081a3a",
  info: "#1d4ed8",
  "info-content": "#ffffff",
  success: "#15803d",
  "success-content": "#ffffff",
  warning: "#b45309",
  "warning-content": "#ffffff",
  error: "#c62828",
  "error-content": "#ffffff",
};

// Navy surfaces (the page background is the brand navy itself, with the brand
// kit's dark ground gradient in styles.css) with teal as the primary and
// accent; cards #102a5c, borders #26467d, text #f4f8ff (brand kit).
const darkDrivetek = {
  "color-scheme": "dark",
  primary: "#00b8a9",
  "primary-content": "#0a1f44",
  secondary: "#a9bddb",
  "secondary-content": "#0a1f44",
  accent: "#00b8a9",
  "accent-content": "#0a1f44",
  neutral: "#17386f",
  "neutral-content": "#f4f8ff",
  "base-100": "#102a5c",
  "base-200": "#0a1f44",
  "base-300": "#26467d",
  "base-content": "#f4f8ff",
  info: "#60a5fa",
  "info-content": "#0a1f44",
  success: "#4ade80",
  "success-content": "#0a1f44",
  warning: "#fbbf24",
  "warning-content": "#0a1f44",
  error: "#f87171",
  "error-content": "#0a1f44",
};

// Every offered theme is defined here.
const localThemes = {
  "dark-pastel": darkPastel,
  pastel,
  mono,
  "dark-mono": darkMono,
  drivetek,
  "dark-drivetek": darkDrivetek,
};

const themeConfig = themes.map((name) => ({
  [name]: {
    ...localThemes[name],
    ...pastelShape,
  },
}));

/** @type {import('tailwindcss').Config} */
export default {
  content: [
    "./index.html",
    "./src/**/*.{js,ts,jsx,tsx}",
    "node_modules/daisyui/dist/**/*.js",
    "node_modules/react-daisyui/dist/**/*.js",
  ],
  theme: {
    extend: {
      // Mirrors src/lib/z-layers.ts — keep the two in lockstep so a class and
      // an inline style never disagree about stacking order.
      zIndex: {
        dropdown: "1000",
        popover: "1100",
        tooltip: "1200",
        toast: "1300",
      },
    },
  },
  plugins: [require("daisyui")],
  daisyui: {
    themes: themeConfig,
  },
};
