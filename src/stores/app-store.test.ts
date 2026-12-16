import { describe, expect, it } from "vitest";
import { migrateAppState } from "./app-store";

describe("migrateAppState", () => {
  it("moves the old default theme to dark-pastel", () => {
    expect(migrateAppState({ theme: "pastel" }, 0)).toEqual({
      theme: "dark-pastel",
      design: "refined",
    });
  });

  it("keeps a theme that was picked by hand", () => {
    expect(migrateAppState({ theme: "mono" }, 0)).toEqual({
      theme: "mono",
      design: "refined",
    });
  });

  it("keeps pastel once the user chooses it under the new schema", () => {
    expect(migrateAppState({ theme: "pastel" }, 1)).toEqual({
      theme: "pastel",
      design: "refined",
    });
  });

  it("drops the removed layout choice and keeps the theme", () => {
    expect(
      migrateAppState({ theme: "drivetek", uiStyle: "classic" }, 1)
    ).toEqual({ theme: "drivetek", design: "refined" });
  });

  it("gives a version 2 state the default design and keeps its theme", () => {
    expect(migrateAppState({ theme: "dark-mono" }, 2)).toEqual({
      theme: "dark-mono",
      design: "refined",
    });
  });

  it("keeps a design that was chosen", () => {
    expect(migrateAppState({ theme: "dark-drivetek", design: "original" }, 3)).toEqual({
      theme: "dark-drivetek",
      design: "original",
    });
  });

  it("falls back to the default for unknown or missing values", () => {
    expect(migrateAppState({ theme: "no-such-theme" }, 0)).toEqual({
      theme: "dark-pastel",
      design: "refined",
    });
    expect(migrateAppState({ design: "no-such-design" }, 3)).toEqual({
      theme: "dark-pastel",
      design: "refined",
    });
    expect(migrateAppState(undefined, 0)).toEqual({
      theme: "dark-pastel",
      design: "refined",
    });
  });

  it("moves a retired theme to the kept theme closest to it", () => {
    expect(migrateAppState({ theme: "dracula", design: "original" }, 3)).toEqual({
      theme: "dark-pastel",
      design: "original",
    });
    expect(migrateAppState({ theme: "night" }, 3).theme).toBe("dark-drivetek");
    expect(migrateAppState({ theme: "winter" }, 3).theme).toBe("drivetek");
    expect(migrateAppState({ theme: "nord" }, 2).theme).toBe("pastel");
  });

  it("does not treat a retired theme from version 0 as the old default", () => {
    // Version 0 moved a stored "pastel" to the new default; "cupcake" maps to
    // pastel but was picked by hand, so it must stay pastel.
    expect(migrateAppState({ theme: "cupcake" }, 0).theme).toBe("pastel");
  });

  it("ignores a stored value that only matches an object property", () => {
    expect(migrateAppState({ theme: "toString" }, 3).theme).toBe("dark-pastel");
    expect(migrateAppState({ theme: 42 }, 3).theme).toBe("dark-pastel");
  });
});
