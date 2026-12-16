import { describe, expect, it } from "vitest";
import { darkThemes, themeLabel, themes } from "./themes";

describe("themes", () => {
  it("lists every dark-* theme in darkThemes so charts use the dark palette", () => {
    const missing = themes.filter(
      (name) => name.startsWith("dark-") && !darkThemes.has(name)
    );
    expect(missing).toEqual([]);
  });

  it("keeps dark-pastel as the default", () => {
    expect(themes[0]).toBe("dark-pastel");
  });

  it("labels a theme from its name", () => {
    expect(themeLabel("dark-drivetek")).toBe("Dark Drivetek");
  });
});
