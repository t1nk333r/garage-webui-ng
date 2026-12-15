import { createStore } from "zustand";
import { persist } from "zustand/middleware";

type ClusterState = {
  /**
   * The cluster every Garage request goes to, as its ID from GET /clusters.
   * null is the primary cluster, which is also what a single-cluster install
   * always uses.
   */
  id: string | null;
};

/**
 * The selected cluster, kept per browser apart from appStore: it says where
 * requests go rather than how the UI looks, and resetting it must not touch
 * the theme or design.
 */
const store = createStore(
  persist<ClusterState>(() => ({ id: null }), {
    name: "cluster",
    version: 1,
  })
);

const clusterStore = {
  ...store,
  setCluster: (id: string | null) => store.setState({ id }),
};

export default clusterStore;
