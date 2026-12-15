import { PageContextProvider } from "@/context/page-context";
import Router from "./router";
import { Toaster } from "sonner";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ReactNode, useState } from "react";
import { useStore } from "zustand";
import clusterStore from "@/stores/cluster-store";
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

/** One query cache per cluster, so no page can show another cluster's data. */
const ClusterQueryClient = ({ children }: { children: ReactNode }) => {
  const [queryClient] = useState(() => new QueryClient());
  return <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>;
};

const App = () => {
  // Switching clusters remounts everything below with an empty cache: every
  // query, form and open dialog belonged to the cluster just left.
  const cluster = useStore(clusterStore, (s) => s.id);

  return (
    <PageContextProvider>
      <ClusterQueryClient key={cluster ?? ""}>
        <ErrorBoundary>
          <Router />
        </ErrorBoundary>
      </ClusterQueryClient>
      <Toaster richColors />
      <ThemeProvider />
    </PageContextProvider>
  );
};

export default App;
