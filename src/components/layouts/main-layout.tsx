import { useEffect } from "react";
import { Navigate, useLocation } from "react-router-dom";
import { useDisclosure } from "@/hooks/useDisclosure";
import { useAuth } from "@/hooks/useAuth";
import appStore from "@/stores/app-store";
import { useStore } from "zustand";
import ModernLayout from "../modern/modern-layout";
import RefinedLayout from "../refined/refined-layout";

const MainLayout = () => {
  const sidebar = useDisclosure();
  const { pathname } = useLocation();
  const auth = useAuth();
  const design = useStore(appStore, (s) => s.design);

  // Close the phone sidebar on every navigation. onClose keeps its identity,
  // and closing an already closed sidebar does not re-render.
  const closeSidebar = sidebar.onClose;
  useEffect(() => {
    closeSidebar();
  }, [pathname, closeSidebar]);

  if (auth.isLoading) {
    return null;
  }

  // Before the login check: on an instance with no users there is nobody to
  // log in as, so a login form would be a dead end.
  if (auth.needsSetup) {
    return <Navigate to="/setup" replace />;
  }

  if (!auth.isAuthenticated) {
    return <Navigate to="/auth/login" />;
  }

  return design === "original" ? (
    <ModernLayout sidebar={sidebar} />
  ) : (
    <RefinedLayout sidebar={sidebar} />
  );
};

export default MainLayout;
