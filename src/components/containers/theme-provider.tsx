import appStore from "@/stores/app-store";
import { useEffect } from "react";
import { useStore } from "zustand";

/**
 * Mirrors the stored theme and design onto <html>: daisyUI reads
 * `data-theme`, and every rule in refined.css is scoped to
 * `data-design="refined"`, so switching design back to "original" removes
 * the whole redesign at once.
 */
const ThemeProvider = () => {
  const theme = useStore(appStore, (i) => i.theme);
  const design = useStore(appStore, (i) => i.design);

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
  }, [theme]);

  useEffect(() => {
    document.documentElement.setAttribute("data-design", design);
  }, [design]);

  return null;
};

export default ThemeProvider;
