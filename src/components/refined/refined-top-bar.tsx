import { PageContext } from "@/context/page-context";
import { ChevronRight, MenuIcon } from "lucide-react";
import { Fragment, useContext } from "react";
import { Link } from "react-router-dom";
import AppearanceMenu from "../modern/appearance-menu";
import { buildCrumbs } from "../modern/crumbs";

type Props = {
  onSidebarOpen: () => void;
};

/**
 * The refined top bar: the breadcrumb trail and the appearance menu. The
 * account moved to the foot of the sidebar, so the bar holds only where you
 * are and how the app looks.
 */
const RefinedTopBar = ({ onSidebarOpen }: Props) => {
  const page = useContext(PageContext);
  const crumbs = buildCrumbs(page?.title ?? null, page?.prev ?? null);

  return (
    <div className="flex h-12 shrink-0 items-center gap-2 border-b border-base-300 px-3 md:px-5">
      <button
        type="button"
        aria-label="Open navigation"
        className="btn btn-ghost btn-sm btn-square md:hidden"
        onClick={onSidebarOpen}
      >
        <MenuIcon size={18} />
      </button>

      <nav aria-label="Breadcrumb" className="min-w-0 flex-1">
        <ol className="flex min-w-0 items-center gap-1.5 text-[0.8125rem]">
          {crumbs.map((crumb, index) => (
            <Fragment key={index}>
              {index > 0 ? (
                <li aria-hidden="true" className="rf-muted shrink-0">
                  <ChevronRight size={14} />
                </li>
              ) : null}
              <li className="min-w-0">
                {crumb.to ? (
                  <Link
                    to={crumb.to}
                    className="rf-muted block truncate rounded-md px-1 py-0.5 transition-colors hover:text-base-content"
                  >
                    {crumb.label}
                  </Link>
                ) : (
                  <span
                    aria-current="page"
                    className="block truncate px-1 font-medium"
                  >
                    {crumb.label}
                  </span>
                )}
              </li>
            </Fragment>
          ))}
        </ol>
      </nav>

      <AppearanceMenu />
    </div>
  );
};

export default RefinedTopBar;
