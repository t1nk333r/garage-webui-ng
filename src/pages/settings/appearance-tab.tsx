import { Design, designInfo, designs } from "@/app/designs";
import { themeLabel, themes } from "@/app/themes";
import { cn } from "@/lib/utils";
import appStore from "@/stores/app-store";
import { Check } from "lucide-react";
import { Card } from "react-daisyui";
import { useStore } from "zustand";

/**
 * A thumbnail of each design's shell, drawn in the current theme's colors:
 * the refined canvas inset beside a quiet sidebar, or the original's solid
 * active pill and full-height page.
 */
const DesignPreview = ({ design }: { design: Design }) =>
  design === "refined" ? (
    <span aria-hidden="true" className="flex h-20 gap-1.5 rounded-[10px] bg-base-200 p-1.5">
      <span className="flex w-1/4 flex-col gap-1 pt-1">
        <span className="h-1.5 w-3/4 rounded-full bg-base-content/20" />
        <span className="relative mt-1 h-2.5 rounded bg-base-content/10">
          <span className="absolute inset-y-0.5 left-0 w-0.5 rounded-full bg-primary" />
        </span>
        <span className="h-2.5 rounded bg-transparent">
          <span className="block h-1 w-2/3 translate-y-[3px] rounded-full bg-base-content/15" />
        </span>
        <span className="h-2.5 rounded bg-transparent">
          <span className="block h-1 w-1/2 translate-y-[3px] rounded-full bg-base-content/15" />
        </span>
      </span>
      <span className="flex flex-1 flex-col gap-1.5 rounded-md border border-base-content/10 bg-base-100 p-2">
        <span className="h-1.5 w-1/3 rounded-full bg-base-content/40" />
        <span className="flex flex-1 gap-1">
          <span className="flex-1 rounded border border-base-content/10" />
          <span className="flex-1 rounded border border-base-content/10" />
          <span className="flex-1 rounded border border-base-content/10" />
        </span>
      </span>
    </span>
  ) : (
    <span aria-hidden="true" className="flex h-20 overflow-hidden rounded-[10px] bg-base-200">
      <span className="flex w-1/4 flex-col gap-1 border-r border-base-content/10 p-1.5 pt-2.5">
        <span className="h-2.5 rounded-full bg-primary" />
        <span className="ml-1 h-1 w-2/3 rounded-full bg-base-content/15" />
        <span className="ml-1 h-1 w-1/2 rounded-full bg-base-content/15" />
      </span>
      <span className="flex flex-1 flex-col gap-1.5 p-2">
        <span className="h-1.5 w-1/3 rounded-full bg-base-content/40" />
        <span className="flex flex-1 gap-1">
          <span className="flex-1 rounded-md bg-base-100" />
          <span className="flex-1 rounded-md bg-base-100" />
          <span className="flex-1 rounded-md bg-base-100" />
        </span>
      </span>
    </span>
  );

/**
 * The design and theme, stored in this browser only (localStorage) — they
 * are per-device preferences, not account settings.
 */
const AppearanceTab = () => {
  const theme = useStore(appStore, (s) => s.theme);
  const design = useStore(appStore, (s) => s.design);

  return (
    <div className="space-y-4 max-w-3xl">
      <Card className="bg-base-100" bordered>
        <Card.Body>
          <Card.Title tag="h2">Design</Card.Title>
          <p className="text-sm text-base-content/60">
            Original is the layout from 3.11 and earlier. Switching back takes
            effect at once and keeps your theme.
          </p>
          <div
            role="radiogroup"
            aria-label="Design"
            className="grid grid-cols-1 gap-3 sm:grid-cols-2"
          >
            {designs.map((name) => {
              const selected = design === name;
              return (
                <button
                  key={name}
                  type="button"
                  role="radio"
                  aria-checked={selected}
                  onClick={() => appStore.setDesign(name)}
                  className={cn(
                    "rounded-box border bg-base-100 p-3 text-left transition-colors",
                    selected
                      ? "border-transparent ring-2 ring-primary ring-offset-2 ring-offset-base-100"
                      : "border-base-300 hover:border-base-content/30"
                  )}
                >
                  <DesignPreview design={name} />
                  <span className="mt-3 flex items-center justify-between gap-2 text-sm font-medium">
                    {designInfo[name].label}
                    {selected ? <Check size={16} /> : null}
                  </span>
                  <span className="mt-0.5 block text-xs text-base-content/60">
                    {designInfo[name].description}
                  </span>
                </button>
              );
            })}
          </div>
        </Card.Body>
      </Card>

      <Card className="bg-base-100" bordered>
        <Card.Body>
          <Card.Title tag="h2">Theme</Card.Title>
          <div
            role="radiogroup"
            aria-label="Theme"
            className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4"
          >
            {themes.map((name) => {
              const selected = theme === name;
              return (
                // data-theme scopes daisyUI's colors to the swatch, so each
                // one previews its own theme whatever the page is using.
                <button
                  key={name}
                  type="button"
                  role="radio"
                  aria-checked={selected}
                  data-theme={name}
                  onClick={() => appStore.setTheme(name)}
                  className={cn(
                    "rounded-box border bg-base-100 p-3 text-left text-base-content",
                    selected
                      ? "border-transparent ring-2 ring-primary ring-offset-2 ring-offset-base-100"
                      : "border-base-300"
                  )}
                >
                  <span className="flex items-center justify-between gap-2 text-sm font-medium">
                    {themeLabel(name)}
                    {selected ? <Check size={16} /> : null}
                  </span>
                  <span className="mt-2 flex gap-1" aria-hidden="true">
                    <span className="h-4 flex-1 rounded-badge bg-primary" />
                    <span className="h-4 flex-1 rounded-badge bg-secondary" />
                    <span className="h-4 flex-1 rounded-badge bg-accent" />
                    <span className="h-4 flex-1 rounded-badge bg-neutral" />
                  </span>
                </button>
              );
            })}
          </div>
        </Card.Body>
      </Card>
    </div>
  );
};

export default AppearanceTab;
