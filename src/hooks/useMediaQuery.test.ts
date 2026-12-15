import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useMediaQuery } from "./useMediaQuery";

const realMatchMedia = window.matchMedia;

/** A matchMedia whose answer the test flips, firing "change" like a resize. */
const fakeMatchMedia = (initial: boolean) => {
  let matches = initial;
  const listeners = new Set<() => void>();
  window.matchMedia = vi.fn().mockImplementation((media: string) => ({
    media,
    get matches() {
      return matches;
    },
    addEventListener: (_: string, l: () => void) => listeners.add(l),
    removeEventListener: (_: string, l: () => void) => listeners.delete(l),
  }));
  return {
    set: (next: boolean) => {
      matches = next;
      listeners.forEach((l) => l());
    },
    listeners,
  };
};

describe("useMediaQuery", () => {
  afterEach(() => {
    window.matchMedia = realMatchMedia;
  });

  it("follows the query as it starts and stops matching", () => {
    const mq = fakeMatchMedia(true);
    const { result, unmount } = renderHook(() => useMediaQuery("(max-width: 767px)"));
    expect(result.current).toBe(true);

    act(() => mq.set(false));
    expect(result.current).toBe(false);

    unmount();
    expect(mq.listeners.size).toBe(0);
  });

  it("reports false without matchMedia", () => {
    // @ts-expect-error jsdom and old browsers have none
    window.matchMedia = undefined;
    const { result } = renderHook(() => useMediaQuery("(max-width: 767px)"));
    expect(result.current).toBe(false);
  });
});
