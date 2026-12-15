import { useAuth } from "@/hooks/useAuth";
import appStore from "@/stores/app-store";
import { Navigate, Outlet } from "react-router-dom";
import { useStore } from "zustand";

const AuthLayout = () => {
  const auth = useAuth();
  const design = useStore(appStore, (s) => s.design);

  if (auth.isLoading) {
    return null;
  }

  // A fresh instance has no account to sign in with, so /auth/login bounces to
  // the first-run wizard.
  if (auth.needsSetup) {
    return <Navigate to="/setup" replace />;
  }

  if (auth.isAuthenticated) {
    return <Navigate to="/" replace />;
  }

  // The refined login lays out the whole screen itself.
  if (design !== "original") {
    return <Outlet />;
  }

  return (
    <div className="min-h-svh flex items-center justify-center">
      <Outlet />
    </div>
  );
};

export default AuthLayout;
