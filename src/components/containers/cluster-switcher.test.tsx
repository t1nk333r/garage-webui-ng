import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import clusterStore from "@/stores/cluster-store";
import type { ClusterInfo } from "@/hooks/useClusters";
import ClusterSwitcher from "./cluster-switcher";

// Node 26 defines a global localStorage that is undefined without
// --localstorage-file, and the persisted cluster store needs one before the
// imports run — hence vi.hoisted.
vi.hoisted(() => {
  if (globalThis.localStorage) return;
  const data = new Map<string, string>();
  Object.defineProperty(globalThis, "localStorage", {
    configurable: true,
    value: {
      getItem: (key: string) => data.get(key) ?? null,
      setItem: (key: string, value: string) => void data.set(key, String(value)),
      removeItem: (key: string) => void data.delete(key),
      clear: () => data.clear(),
      key: (index: number) => [...data.keys()][index] ?? null,
      get length() {
        return data.size;
      },
    },
  });
});

const mockClusters = vi.hoisted(() => ({
  data: undefined as ClusterInfo[] | undefined,
}));

vi.mock("@/hooks/useClusters", () => ({
  useClusters: () => ({ data: mockClusters.data }),
}));

const two: ClusterInfo[] = [
  { id: "default", name: "Mars", primary: true },
  { id: "qassim", name: "Qassim", primary: false },
];

const Where = () => <p data-testid="where">{useLocation().pathname}</p>;

const renderAt = (path: string) =>
  render(
    <MemoryRouter initialEntries={[path]}>
      <ClusterSwitcher />
      <Routes>
        <Route path="*" element={<Where />} />
      </Routes>
    </MemoryRouter>
  );

describe("ClusterSwitcher", () => {
  beforeEach(() => {
    mockClusters.data = two;
    clusterStore.setCluster(null);
  });

  afterEach(() => {
    clusterStore.setCluster(null);
  });

  it("renders nothing for a single cluster", () => {
    mockClusters.data = [two[0]];
    renderAt("/");
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
  });

  it("names every cluster and selects the primary by default", () => {
    renderAt("/");
    const select = screen.getByRole("combobox", { name: "Cluster" });
    expect(select).toHaveValue("default");
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual([
      "Mars",
      "Qassim",
    ]);
  });

  it("switches cluster and returns to the dashboard", () => {
    renderAt("/buckets/abc123");
    fireEvent.change(screen.getByRole("combobox", { name: "Cluster" }), {
      target: { value: "qassim" },
    });
    expect(clusterStore.getState().id).toBe("qassim");
    expect(screen.getByTestId("where")).toHaveTextContent(/^\/$/);
  });

  it("stores the primary as null", () => {
    clusterStore.setCluster("qassim");
    renderAt("/");
    fireEvent.change(screen.getByRole("combobox", { name: "Cluster" }), {
      target: { value: "default" },
    });
    expect(clusterStore.getState().id).toBeNull();
  });

  it("forgets a stored cluster the server no longer lists", () => {
    clusterStore.setCluster("gone");
    mockClusters.data = [two[0]];
    renderAt("/");
    expect(clusterStore.getState().id).toBeNull();
  });
});
