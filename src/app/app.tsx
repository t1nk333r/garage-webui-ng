import { PageContextProvider } from "@/context/page-context";
import Router from "./router";
import { Toaster } from "sonner";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import ThemeProvider from "@/components/containers/theme-provider";
import ErrorBoundary from "@/components/containers/error-boundary";
import { installPreloadRecovery } from "@/lib/preload-recovery";
// Inter is used only by the refined design; the browser fetches the font
// files only when a rule names the face.
import "@fontsource-variable/inter";
import "./styles.css";

// Recover once from chunk hashes left stale by an upgrade. Installed at module
// scope so it is listening before any lazy route is requested.
installPreloadRecovery();

const App = () => {
  const [queryClient] = useState(() => new QueryClient());

  return (
    <PageContextProvider>
      <QueryClientProvider client={queryClient}>
        <ErrorBoundary>
          <Router />
        </ErrorBoundary>
      </QueryClientProvider>
      <Toaster richColors />
      <ThemeProvider />
    </PageContextProvider>
  );
};

export default App;
