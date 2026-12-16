import { describe, expect, it } from "vitest";
import {
  compareWorkers,
  formatSecs,
  hashesByNode,
  nodeErrors,
  nodeLabel,
  nodeLabels,
  perNodeRows,
  purgePlan,
  workerStateLabel,
} from "./lib";
import { Worker } from "./types";

const worker = (over: Partial<Worker>): Worker => ({
  id: 1,
  name: "w",
  state: "idle",
  errors: 0,
  consecutiveErrors: 0,
  freeform: [],
  ...over,
});

describe("operations helpers", () => {
  it("labels nodes by hostname, else a short ID", () => {
    expect(nodeLabel("abc", { abc: "luna" })).toBe("luna");
    expect(nodeLabel("0123456789abcdef0123", {})).toBe("0123456789abcdef");
  });

  it("flattens per-node lists", () => {
    expect(
      perNodeRows({ success: { a: [1, 2], b: [3] }, error: {} })
    ).toEqual([
      { node: "a", item: 1 },
      { node: "a", item: 2 },
      { node: "b", item: 3 },
    ]);
    expect(perNodeRows(undefined)).toEqual([]);
  });

  it("reports nodes that failed even when the request succeeded", () => {
    expect(nodeErrors({ success: { a: 1 }, error: {} }, {})).toBeNull();
    expect(
      nodeErrors({ success: {}, error: { abc: "timeout" } }, { abc: "luna" })
    ).toBe("luna: timeout");
  });

  it("describes worker states", () => {
    expect(workerStateLabel("busy")).toBe("busy");
    expect(workerStateLabel({ throttled: { durationSecs: 1.26 } })).toBe(
      "throttled 1.3s"
    );
    expect(workerStateLabel({ throttled: { durationSecs: 0.04 } })).toBe(
      "throttled"
    );
  });

  it("sorts busy workers first, then failing ones, then by name", () => {
    const list = [
      worker({ name: "c" }),
      worker({ name: "b", consecutiveErrors: 2 }),
      worker({ name: "a", state: "busy" }),
      worker({ name: "d", state: { throttled: { durationSecs: 1 } } }),
    ];
    expect(list.sort(compareWorkers).map((w) => w.name)).toEqual([
      "a",
      "d",
      "b",
      "c",
    ]);
  });

  it("formats durations", () => {
    expect(formatSecs(5)).toBe("5 s");
    expect(formatSecs(300)).toBe("5 min");
    expect(formatSecs(7200)).toBe("2 h");
    expect(formatSecs(172800)).toBe("2 d");
  });

  it("purges each block once, on the first node that reported it", () => {
    const plan = purgePlan([
      { node: "a", hash: "h1" },
      { node: "b", hash: "h1" },
      { node: "b", hash: "h2" },
      { node: "c", hash: "h2" },
    ]);
    expect([...plan]).toEqual([
      ["a", ["h1"]],
      ["b", ["h2"]],
    ]);
  });

  it("adds an ID to hostnames that repeat", () => {
    expect(
      nodeLabels([
        { id: "aaaaaaaa11", hostname: "luna" },
        { id: "bbbbbbbb22", hostname: "luna" },
        { id: "cccccccc33", hostname: "mars" },
        { id: "dddddddd44", hostname: null },
      ])
    ).toEqual({
      aaaaaaaa11: "luna (aaaaaaaa)",
      bbbbbbbb22: "luna (bbbbbbbb)",
      cccccccc33: "mars",
      dddddddd44: undefined,
    });
  });

  it("groups block hashes by the node that reported them", () => {
    const map = hashesByNode([
      { node: "a", hash: "h1" },
      { node: "b", hash: "h2" },
      { node: "a", hash: "h3" },
    ]);
    expect([...map]).toEqual([
      ["a", ["h1", "h3"]],
      ["b", ["h2"]],
    ]);
  });
});
