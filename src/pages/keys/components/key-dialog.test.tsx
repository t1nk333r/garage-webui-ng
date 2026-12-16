import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import KeyDialog from "./key-dialog";
import { keyDialog } from "../stores";
import { KeyInfo } from "../types";

const state = vi.hoisted(() => ({
  canWrite: true,
  key: null as KeyInfo | null,
  mutate: vi.fn(),
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ canWrite: state.canWrite }),
}));

vi.mock("../hooks", () => ({
  useKeyInfo: () => ({ data: state.key, isLoading: false, error: null }),
  useUpdateKey: () => ({ mutate: state.mutate, isPending: false }),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const baseKey: KeyInfo = {
  accessKeyId: "GK123",
  name: "backup",
  created: "2026-01-02T03:04:05Z",
  expiration: null,
  expired: false,
  permissions: { createBucket: false },
  buckets: [
    {
      id: "b1",
      globalAliases: ["photos"],
      localAliases: [],
      permissions: { read: true, write: true, owner: false },
    },
  ],
};

const renderOpen = (key: KeyInfo) => {
  state.key = key;
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <KeyDialog />
      </MemoryRouter>
    </QueryClientProvider>
  );
  act(() => keyDialog.open({ id: key.accessKeyId }));
};

describe("KeyDialog", () => {
  beforeEach(() => {
    state.canWrite = true;
    state.mutate.mockClear();
    act(() => keyDialog.close());
  });

  it("shows the key's buckets with their permissions", () => {
    renderOpen(baseKey);
    expect(screen.getByRole("link", { name: "photos" })).toHaveAttribute(
      "href",
      "/buckets/b1"
    );
    expect(screen.getByText("read")).toBeInTheDocument();
    expect(screen.getByText("write")).toBeInTheDocument();
    expect(screen.queryByText("owner")).not.toBeInTheDocument();
  });

  it("sends only what changed", async () => {
    const user = userEvent.setup();
    renderOpen(baseKey);
    await user.click(screen.getByLabelText("Can create buckets"));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(state.mutate).toHaveBeenCalledWith({
        allow: { createBucket: true },
      })
    );
  });

  it("closes without a request when nothing changed", async () => {
    const user = userEvent.setup();
    renderOpen(baseKey);
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(keyDialog.store.getState().isOpen).toBe(false));
    expect(state.mutate).not.toHaveBeenCalled();
  });

  it("warns when the key has expired", () => {
    renderOpen({ ...baseKey, expired: true, expiration: "2026-01-01T00:00:00Z" });
    expect(screen.getByText(/this key has expired/i)).toBeInTheDocument();
    expect(screen.getByText(/expires at/i)).toBeInTheDocument();
    expect(
      document.querySelector('input[type="datetime-local"]')
    ).toBeInTheDocument();
  });

  it("is read-only for a viewer", () => {
    state.canWrite = false;
    renderOpen(baseKey);
    expect(screen.getByLabelText("Can create buckets")).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
  });
});
