import { describe, expect, it } from "vitest";
import { counterActivity, orderMetricKeys } from "./metrics";

describe("counterActivity", () => {
  it("turns running totals into the change per sample", () => {
    const history = [
      { t: 1, requests: 10 },
      { t: 2, requests: 14 },
      { t: 3, requests: 14 },
      { t: 4, requests: 20 },
    ];

    expect(counterActivity(history, "requests")).toEqual([
      { t: 2, value: 4 },
      { t: 3, value: 0 },
      { t: 4, value: 6 },
    ]);
  });

  it("counts a counter that went down (a Garage restart) as no activity", () => {
    const history = [
      { t: 1, requests: 500 },
      { t: 2, requests: 3 },
    ];

    expect(counterActivity(history, "requests")).toEqual([{ t: 2, value: 0 }]);
  });

  it("has nothing to show from a single sample", () => {
    expect(counterActivity([{ t: 1, requests: 5 }], "requests")).toEqual([]);
  });
});

describe("orderMetricKeys", () => {
  it("puts known metrics first in their set order, then the rest", () => {
    expect(
      orderMetricKeys([
        "zeta_counter",
        "block_bytes_written",
        "api_s3_error_counter",
        "alpha_counter",
        "api_s3_request_counter",
      ])
    ).toEqual([
      "api_s3_request_counter",
      "api_s3_error_counter",
      "block_bytes_written",
      "alpha_counter",
      "zeta_counter",
    ]);
  });
});
