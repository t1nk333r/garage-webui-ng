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
    expect(migrateAppState({ theme: "dracula" }, 0)).toEqual({
      theme: "dracula",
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
      migrateAppState({ theme: "nord", uiStyle: "classic" }, 1)
    ).toEqual({ theme: "nord", design: "refined" });
  });

  it("gives a version 2 state the default design and keeps its theme", () => {
    expect(migrateAppState({ theme: "winter" }, 2)).toEqual({
      theme: "winter",
      design: "refined",
    });
  });

  it("keeps a design that was chosen", () => {
    expect(migrateAppState({ theme: "dim", design: "original" }, 3)).toEqual({
      theme: "dim",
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
});
