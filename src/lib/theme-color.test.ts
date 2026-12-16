import { readFileSync } from "node:fs";
import path from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { applyThemeColor, oklchTripleToHex } from "./theme-color";

describe("oklchTripleToHex", () => {
  it("converts daisyUI triples to sRGB hex", () => {
    expect(oklchTripleToHex("100% 0 0")).toBe("#ffffff");
    expect(oklchTripleToHex("0% 0 0")).toBe("#000000");
    // Dark Pastel's base-100, #24273a, as daisyUI compiles it.
    expect(oklchTripleToHex("27.8808% .035341 276.936817")).toBe("#24273a");
  });

  it("rejects anything else", () => {
    expect(oklchTripleToHex("")).toBeNull();
    expect(oklchTripleToHex("#24273a")).toBeNull();
    expect(oklchTripleToHex("oklch(0.5 0.1 20)")).toBeNull();
  });
});

describe("applyThemeColor", () => {
  afterEach(() => {
    document.documentElement.style.removeProperty("--b1");
    document.documentElement.style.removeProperty("--b2");
    document.head.querySelector('meta[name="theme-color"]')?.remove();
  });

  const meta = () =>
    document.head.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
      ?.content;

  it("uses base-100 in the refined design and base-200 in the original", () => {
    document.documentElement.style.setProperty("--b1", "100% 0 0");
    document.documentElement.style.setProperty("--b2", "0% 0 0");
    applyThemeColor("refined");
    expect(meta()).toBe("#ffffff");
    applyThemeColor("original");
    expect(meta()).toBe("#000000");
  });

  it("leaves the meta alone when the variables are missing", () => {
    applyThemeColor("refined");
    expect(document.head.querySelector('meta[name="theme-color"]')).toBeNull();
  });
});

describe("site.webmanifest", () => {
  const manifest = JSON.parse(
    readFileSync(path.resolve(__dirname, "../../public/site.webmanifest"), "utf8")
  );

  // A root-relative URL would point outside the app when it is mounted under
  // BASE_PATH; relative ones resolve against the manifest's own URL.
  it("uses only relative URLs", () => {
    const urls = [
      manifest.start_url,
      manifest.scope,
      ...manifest.icons.map((icon: { src: string }) => icon.src),
    ];
    for (const url of urls) {
      expect(url).not.toMatch(/^(\/|[a-z]+:)/);
    }
  });

  // "id" resolves against the origin, not the manifest, so "./" would name
  // the origin root under BASE_PATH. Left out, the id is start_url.
  it("leaves id to default to start_url", () => {
    expect(manifest.id).toBeUndefined();
  });

  it("names an icon for every file it lists", () => {
    for (const icon of manifest.icons) {
      expect(() =>
        readFileSync(path.resolve(__dirname, "../../public", icon.src))
      ).not.toThrow();
    }
  });
});
