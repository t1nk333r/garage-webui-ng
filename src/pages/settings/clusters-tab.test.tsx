import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ManagedCluster, ProbeResult } from "./clusters-schema";
import ClustersTab from "./clusters-tab";

const m = vi.hoisted(() => ({
  role: "admin" as string | undefined,
  clusters: [] as ManagedCluster[],
  probe: { admin: "ok", s3: "ok", garageVersion: "v2.6.0" } as ProbeResult,
  testCalls: [] as unknown[],
  createCalls: [] as unknown[],
  updateCalls: [] as unknown[],
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ role: m.role, isLoading: false, username: "alice" }),
}));

vi.mock("./clusters-hooks", () => ({
  useManagedClusters: () => ({ data: m.clusters, isLoading: false }),
  useClusterStatus: () => ({ data: m.probe, isLoading: false }),
  useTestCluster: (opts: { onSuccess: (p: ProbeResult, v: unknown) => void }) => ({
    isPending: false,
    mutate: (vars: unknown) => {
      m.testCalls.push(vars);
      opts.onSuccess(m.probe, vars);
    },
  }),
  useCreateCluster: () => ({ isPending: false, mutate: (v: unknown) => m.createCalls.push(v) }),
  useUpdateCluster: () => ({ isPending: false, mutate: (v: unknown) => m.updateCalls.push(v) }),
  useDeleteCluster: () => ({ isPending: false, mutate: vi.fn() }),
}));

const primary: ManagedCluster = {
  id: "default", name: "Mars", source: "primary", editable: false,
  adminUrl: "http://127.0.0.1:3903", s3Url: "http://127.0.0.1:3900", s3Region: "garage", s3PublicUrl: "", webPublicUrl: "",
};
const qassim: ManagedCluster = {
  id: "qassim", name: "Qassim", source: "settings", editable: true,
  adminUrl: "http://10.10.10.9:3903", s3Url: "http://10.10.10.9:3900", s3Region: "garage", s3PublicUrl: "", webPublicUrl: "",
  updatedAt: "2026-12-15T12:00:00Z", updatedBy: "alice",
};

const type = (label: RegExp | string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

// react-hook-form validates and submits asynchronously.
const settle = () => new Promise((r) => setTimeout(r, 0));

describe("ClustersTab", () => {
  beforeEach(() => {
    m.role = "admin";
    m.clusters = [primary, qassim];
    m.probe = { admin: "ok", s3: "ok", garageVersion: "v2.6.0" };
    m.testCalls = [];
    m.createCalls = [];
    m.updateCalls = [];
  });

  it("tells a viewer it is admin-only", () => {
    m.role = "viewer";
    render(<ClustersTab />);
    expect(screen.getByText("Administrator access required")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /add cluster/i })).not.toBeInTheDocument();
  });

  it("lists the main cluster read-only and an added one editable", () => {
    render(<ClustersTab />);
    const rows = screen.getAllByRole("row");
    const mars = rows.find((r) => within(r).queryByText("Mars"))!;
    const q = rows.find((r) => within(r).queryByText("Qassim"))!;
    expect(within(mars).getByText("Read-only")).toBeInTheDocument();
    expect(within(q).getByRole("button", { name: "Edit Qassim" })).toBeInTheDocument();
    expect(within(q).getByText(/Online · v2.6.0/)).toBeInTheDocument();
  });

  it("shows why an added cluster is not loaded", () => {
    m.clusters = [primary, { ...qassim, problem: "the token was sealed with a different key" }];
    render(<ClustersTab />);
    expect(screen.getByText("Not loaded")).toHaveAttribute("title", expect.stringContaining("different key"));
  });

  it("adds a cluster only after the connection test passes", async () => {
    render(<ClustersTab />);
    fireEvent.click(screen.getByRole("button", { name: /add cluster/i }));
    const dialog = screen.getByRole("dialog", { hidden: true });

    type("Name", "Off Site");
    type("Admin API URL", "http://10.0.0.9:3903");
    type("Admin token", "Zm9vYmFyYmF6#");
    expect(within(dialog).getByText(/Tokens don't contain "#"/)).toBeInTheDocument();
    expect(screen.getByLabelText("ID")).toHaveValue("off-site");
    expect(screen.getByLabelText("S3 API URL")).toHaveValue("http://10.0.0.9:3900");

    const save = within(dialog).getByRole("button", { name: "Add cluster", hidden: true });
    expect(save).toBeDisabled();

    type("Admin token", "Zm9vYmFyYmF6");
    fireEvent.click(within(dialog).getByRole("button", { name: "Test connection", hidden: true }));
    await settle();
    expect(m.testCalls).toEqual([
      { id: undefined, adminUrl: "http://10.0.0.9:3903", adminToken: "Zm9vYmFyYmF6", s3Url: "http://10.0.0.9:3900" },
    ]);
    expect(within(dialog).getByText(/accepted the token \(Garage v2.6.0\)/)).toBeInTheDocument();
    expect(save).toBeEnabled();

    // Changing what was tested takes the approval away again.
    type("Admin API URL", "http://10.0.0.10:3903");
    expect(save).toBeDisabled();
    type("Admin API URL", "http://10.0.0.9:3903");
    expect(save).toBeEnabled();

    fireEvent.click(save);
    await settle();
    expect(m.createCalls).toEqual([
      expect.objectContaining({ id: "off-site", name: "Off Site", adminToken: "Zm9vYmFyYmF6", s3Url: "http://10.0.0.9:3900" }),
    ]);
  });

  it("keeps a refused token from being saved", async () => {
    m.probe = { admin: "token_refused", adminStatus: 403, s3: "ok" };
    render(<ClustersTab />);
    fireEvent.click(screen.getByRole("button", { name: /add cluster/i }));
    const dialog = screen.getByRole("dialog", { hidden: true });
    type("Name", "Lab");
    type("Admin API URL", "http://10.0.0.9:3903");
    type("Admin token", "bad");
    fireEvent.click(within(dialog).getByRole("button", { name: "Test connection", hidden: true }));
    await settle();
    expect(within(dialog).getByText(/refused the token \(HTTP 403\)/)).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Add cluster", hidden: true })).toBeDisabled();
  });

  it("edits without retyping the token, testing with the stored one", async () => {
    render(<ClustersTab />);
    fireEvent.click(screen.getByRole("button", { name: "Edit Qassim" }));
    const dialog = screen.getByRole("dialog", { hidden: true });
    expect(screen.getByLabelText("ID")).toBeDisabled();
    type("Name", "Qassim (TrueNAS)");
    fireEvent.click(within(dialog).getByRole("button", { name: "Test connection", hidden: true }));
    await settle();
    expect(m.testCalls).toEqual([
      { id: "qassim", adminUrl: "http://10.10.10.9:3903", adminToken: "", s3Url: "http://10.10.10.9:3900" },
    ]);
    fireEvent.click(within(dialog).getByRole("button", { name: "Save", hidden: true }));
    await settle();
    expect(m.updateCalls).toEqual([expect.objectContaining({ id: "qassim", name: "Qassim (TrueNAS)", adminToken: "" })]);
  });
});
