import { Suspense, useEffect, useRef } from "react";
import { Drawer } from "react-daisyui";
import { Outlet, useLocation } from "react-router-dom";
import UploadCard from "../containers/upload-card";
import RefinedPageHeader from "./refined-page-header";
import RefinedSidebar from "./refined-sidebar";
import RefinedTopBar from "./refined-top-bar";

type Props = {
  sidebar: { isOpen: boolean; onOpen: () => void; onClose: () => void };
};

const prefersReducedMotion = () =>
  typeof window.matchMedia === "function" &&
  window.matchMedia("(prefers-reduced-motion: reduce)").matches;

/**
 * The refined design's shell: the sidebar on the page ground, and the page on
 * an inset canvas with a hairline edge. The header and the page body share
 * one `.rf-wrap`, so their left and right edges line up.
 *
 * As in ModernLayout, the PageContext consumers are leaf components, so a
 * page's `<Page … />` update re-renders only the top bar and the header.
 */
const RefinedLayout = ({ sidebar }: Props) => {
  const { pathname } = useLocation();
  const mainRef = useRef<HTMLElement>(null);
  const bodyRef = useRef<HTMLDivElement>(null);

  // A new page arrives once: it rises 6px and fades in. This runs on the
  // element rather than by re-keying it, so the page is never remounted.
  useEffect(() => {
    mainRef.current?.scrollTo({ top: 0 });
    if (prefersReducedMotion() || !bodyRef.current?.animate) return;
    bodyRef.current.animate(
      [
        { opacity: 0, transform: "translateY(6px)" },
        { opacity: 1, transform: "none" },
      ],
      { duration: 260, easing: "cubic-bezier(0.22, 1, 0.36, 1)" }
    );
  }, [pathname]);

  return (
    <Drawer
      open={sidebar.isOpen}
      onClickOverlay={sidebar.onClose}
      className="md:drawer-open h-screen max-h-dvh"
      side={<RefinedSidebar />}
      contentClassName="flex flex-col overflow-hidden md:py-2 md:pr-2"
    >
      <div className="rf-canvas flex min-h-0 flex-1 flex-col overflow-hidden">
        <RefinedTopBar onSidebarOpen={sidebar.onOpen} />

        <main ref={mainRef} className="flex-1 overflow-y-auto">
          <div ref={bodyRef} className="rf-wrap pb-10">
            <RefinedPageHeader />
            <Suspense>
              <Outlet />
            </Suspense>
          </div>
        </main>
      </div>

      <UploadCard />
    </Drawer>
  );
};

export default RefinedLayout;
