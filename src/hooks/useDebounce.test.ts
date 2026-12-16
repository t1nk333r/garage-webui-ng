import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useDebounce } from "./useDebounce";

describe("useDebounce", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("calls once, after the delay, with the last arguments", () => {
    const fn = vi.fn();
    const { result } = renderHook(() => useDebounce(fn, 100));
    act(() => {
      result.current("a");
      result.current("b");
    });
    expect(fn).not.toHaveBeenCalled();
    act(() => vi.advanceTimersByTime(100));
    expect(fn).toHaveBeenCalledTimes(1);
    expect(fn).toHaveBeenCalledWith("b");
  });

  it("keeps its identity across renders and calls the latest callback", () => {
    const first = vi.fn();
    const second = vi.fn();
    const { result, rerender } = renderHook(
      ({ fn }) => useDebounce(fn, 100),
      { initialProps: { fn: first } }
    );
    const debounced = result.current;
    rerender({ fn: second });
    expect(result.current).toBe(debounced);
    act(() => {
      debounced("x");
      vi.advanceTimersByTime(100);
    });
    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledWith("x");
  });

  it("still runs a pending call after unmount", () => {
    const fn = vi.fn();
    const { result, unmount } = renderHook(() => useDebounce(fn, 100));
    act(() => result.current());
    unmount();
    vi.advanceTimersByTime(100);
    expect(fn).toHaveBeenCalledTimes(1);
  });
});
