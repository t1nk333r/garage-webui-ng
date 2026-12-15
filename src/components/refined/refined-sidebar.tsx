import garageLogo from "@/assets/garage-logo.svg";
import { useAuth } from "@/hooks/useAuth";
import { useConfig } from "@/hooks/useConfig";
import { PROJECT_URL } from "@/lib/consts";
import { cn } from "@/lib/utils";
import { useNodeInfo } from "@/pages/cluster/hooks";
import { BookOpen, Github, Settings } from "lucide-react";
import { Link, useLocation } from "react-router-dom";
import ClusterSwitcher from "../containers/cluster-switcher";
import LogoutButton from "../containers/logout-button";
import { isNavItemActive, navGroups } from "../modern/nav";

const footerLink =
  "rf-muted inline-flex min-h-8 items-center gap-1.5 rounded-md px-2 text-xs transition-colors hover:bg-base-content/5 hover:text-base-content";

/**
 * The refined sidebar: quiet nav on the page ground with a primary bar on the
 * current page, and the signed-in account at its foot (Settings and Logout),
 * which the original design keeps in the top bar.
 */
const RefinedSidebar = () => {
  const { pathname } = useLocation();
  const { data: config } = useConfig();
  const { data: node } = useNodeInfo();
  const { username, role } = useAuth();
  const settingsActive = pathname.startsWith("/settings");

  return (
    <aside className="flex h-full w-[80%] max-w-72 flex-col bg-base-200 md:w-60">
      <Link
        to="/"
        className="mx-2 mt-2 flex h-12 shrink-0 items-center gap-2.5 rounded-btn px-3 transition-colors hover:bg-base-content/5"
      >
        <img src={garageLogo} alt="" className="h-6 w-auto" />
        <span className="text-[0.9375rem] font-semibold tracking-[-0.01em]">
          Garage
          <span className="rf-muted ml-1.5 font-medium">WebUI-NG</span>
        </span>
      </Link>

      <ClusterSwitcher className="mx-2 mt-2" />

      <nav aria-label="Main" className="flex-1 space-y-5 overflow-y-auto px-2 py-4">
        {navGroups.map((group, index) => (
          <div key={group.label ?? index}>
            {group.label ? <p className="rf-nav-label">{group.label}</p> : null}
            <ul className="space-y-px">
              {group.items.map((item) => {
                const active = isNavItemActive(item, pathname);
                return (
                  <li key={item.path}>
                    <Link
                      to={item.path}
                      aria-current={active ? "page" : undefined}
                      className="rf-nav-link"
                    >
                      <item.icon size={16} aria-hidden="true" />
                      {item.title}
                    </Link>
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </nav>

      <div className="space-y-2 px-2 pb-3">
        <div className="flex flex-wrap items-center gap-0.5 px-1">
          <a
            href="https://garagehq.deuxfleurs.fr/documentation/"
            target="_blank"
            rel="noreferrer"
            className={footerLink}
          >
            <BookOpen size={14} aria-hidden="true" />
            Garage docs
          </a>
          <a href={PROJECT_URL} target="_blank" rel="noreferrer" className={footerLink}>
            <Github size={14} aria-hidden="true" />
            Project
          </a>
        </div>

        <div className="flex items-center gap-2 rounded-box border border-base-300 bg-base-100 p-1.5 pl-2">
          <span
            aria-hidden="true"
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-full bg-primary text-[0.8125rem] font-semibold uppercase text-primary-content"
          >
            {username?.charAt(0) || "?"}
          </span>
          <div className="min-w-0 flex-1 leading-tight">
            <p className="truncate text-[0.8125rem] font-medium">{username ?? "…"}</p>
            <p className="rf-muted truncate text-xs capitalize">{role ?? ""}</p>
          </div>
          <Link
            to="/settings"
            aria-label="Settings"
            title="Settings"
            className={cn(
              "btn btn-ghost btn-sm btn-square",
              settingsActive && "btn-active"
            )}
          >
            <Settings size={16} />
          </Link>
          <LogoutButton iconOnly className="btn-ghost btn-sm btn-square" />
        </div>

        {config?.version || node?.garageVersion ? (
          <p className="rf-muted flex items-center justify-center gap-1.5 text-[0.6875rem]">
            {config?.version ? <span>UI {config.version}</span> : null}
            {config?.version && node?.garageVersion ? (
              <span className="opacity-40">•</span>
            ) : null}
            {node?.garageVersion ? <span>Garage {node.garageVersion}</span> : null}
          </p>
        ) : null}
      </div>
    </aside>
  );
};

export default RefinedSidebar;
