import { PageContext } from "@/context/page-context";
import { useContext } from "react";
import IconTile from "../modern/icon-tile";

/**
 * The refined title block, filled from PageContext like the original
 * PageHeader. It sits inside the page's `.rf-wrap`, so the title starts on
 * the same line as the content under it.
 */
const RefinedPageHeader = () => {
  const page = useContext(PageContext);
  if (!page?.title) return <div className="h-6" />;

  const { title, subtitle, icon, actions } = page;

  return (
    <header className="flex flex-col gap-4 pb-6 pt-7 sm:flex-row sm:items-center sm:justify-between">
      <div className="flex min-w-0 items-center gap-3.5">
        {icon ? <IconTile icon={icon} size="lg" /> : null}
        <div className="min-w-0">
          <h1 className="truncate text-[1.375rem] font-semibold leading-tight tracking-[-0.015em]">
            {title}
          </h1>
          {subtitle ? (
            <div className="rf-muted mt-1 text-[0.8125rem]">{subtitle}</div>
          ) : null}
        </div>
      </div>
      {actions ? (
        <div className="flex shrink-0 items-center gap-2">{actions}</div>
      ) : null}
    </header>
  );
};

export default RefinedPageHeader;
