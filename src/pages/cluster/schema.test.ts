import { describe, expect, it } from "vitest";
import { calculateCapacity, parseCapacity } from "./schema";

describe("parseCapacity", () => {
  it.each([
    [1_800_000_000_000, 1.8, "TB"],
    [900_000_000_000, 900, "GB"],
    [1_234_567_000_000, 1234.567, "GB"],
    [500_000_000, 500, "MB"],
    [1e12, 1, "TB"],
    // Exact in no unit to three decimals: rounded in the largest unit >= 1.
    [999_999_999_999, 1000, "GB"],
    [1_234_567_890_123, 1.235, "TB"],
    // Below 1 MB it still has a unit.
    [500_000, 0.5, "MB"],
    [123_456, 0.123, "MB"],
  ])("shows %d bytes as %d %s", (bytes, value, unit) => {
    expect(parseCapacity(bytes)).toEqual({ value, unit });
  });

  it.each([0, null, undefined])("leaves %s empty", (bytes) => {
    expect(parseCapacity(bytes)).toEqual({ value: 0, unit: undefined });
  });

  it("round-trips any size to within rounding, as whole bytes", () => {
    for (let n = 0; n < 200; n++) {
      const bytes = Math.floor(1e6 + Math.random() * (1e14 - 1e6));
      const parsed = parseCapacity(bytes);
      const size = 1000 ** (["MB", "GB", "TB"].indexOf(parsed.unit!) + 2);
      const back = calculateCapacity(parsed.value, parsed.unit);

      expect(Number.isInteger(back)).toBe(true);
      expect(Math.abs(back - bytes)).toBeLessThanOrEqual(0.0005 * size);
    }
  });
});

describe("calculateCapacity", () => {
  it("returns whole bytes for a decimal value", () => {
    expect(calculateCapacity(1.8, "TB")).toBe(1_800_000_000_000);
    expect(calculateCapacity(1234.567, "GB")).toBe(1_234_567_000_000);
  });

  it("is 0 without a value or unit", () => {
    expect(calculateCapacity(0, "GB")).toBe(0);
    expect(calculateCapacity(5, undefined)).toBe(0);
  });
});
