import { useCallback, useEffect, useRef } from "react";

/**
 * Returns a debounced version of `fn`. The returned function keeps its
 * identity for as long as `delay` does, and always calls the `fn` of the
 * latest render, so an effect can list it as a dependency without running on
 * every render. A pending call still runs after unmount, so an auto-save
 * typed just before leaving the page is not lost.
 */
export const useDebounce = <A extends unknown[]>(
  fn: (...args: A) => void,
  delay: number = 500
) => {
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const fnRef = useRef(fn);

  useEffect(() => {
    fnRef.current = fn;
  });

  return useCallback(
    (...args: A) => {
      if (timerRef.current) {
        clearTimeout(timerRef.current);
      }
      timerRef.current = setTimeout(() => fnRef.current(...args), delay);
    },
    [delay]
  );
};
