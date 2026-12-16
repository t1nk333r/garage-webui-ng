import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AssignNodeDialog from "./assign-node-dialog";
import { assignNodeDialog } from "../stores";

const mockMutation = vi.hoisted(() => ({
  mutate: vi.fn(),
  isPending: false,
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ canWrite: true }),
}));

vi.mock("../hooks", () => ({
  useAssignNode: () => mockMutation,
  useClusterStatus: () => ({ data: { nodes: [] } }),
  useClusterLayout: () => ({ data: { roles: [], stagedRoleChanges: [] } }),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const NODE_ID = "a".repeat(64);

const openFor = async (capacity: number | null) => {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AssignNodeDialog />
    </QueryClientProvider>
  );
  act(() => {
    assignNodeDialog.open({
      nodeId: NODE_ID,
      zone: "dc1",
      capacity,
      tags: ["old"],
    });
  });
  await screen.findByText("Assign node");
};

// The tags field is the second react-select (the first is the zone).
const addTag = async (user: ReturnType<typeof userEvent.setup>, tag: string) => {
  const inputs = document.querySelectorAll<HTMLInputElement>(
    'input[role="combobox"]'
  );
  await user.type(inputs[1], `${tag}{Enter}`);
};

const capacityInput = () =>
  screen.getByRole<HTMLInputElement>("spinbutton");
const unitSelect = () => screen.getByDisplayValue(/^(MB|GB|TB)$/);

describe("AssignNodeDialog capacity", () => {
  beforeEach(() => {
    mockMutation.mutate.mockClear();
    act(() => assignNodeDialog.close());
  });

  it("shows 1.8 TB for a 1.8 TB node, and the input takes decimals", async () => {
    await openFor(1_800_000_000_000);

    await waitFor(() => expect(capacityInput().value).toBe("1.8"));
    expect((unitSelect() as HTMLSelectElement).value).toBe("TB");
    expect(capacityInput().step).toBe("any");
    expect(capacityInput().min).toBe("0");
  });

  it("keeps the capacity when only a tag changes", async () => {
    const user = userEvent.setup();
    await openFor(1_800_000_000_000);
    await waitFor(() => expect(capacityInput().value).toBe("1.8"));

    await addTag(user, "new");
    await user.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(mockMutation.mutate).toHaveBeenCalledTimes(1));
    expect(mockMutation.mutate).toHaveBeenCalledWith({
      id: NODE_ID,
      zone: "dc1",
      capacity: 1_800_000_000_000,
      tags: ["old", "new"],
    });
  });

  it("sends the original bytes when the shown value is rounded", async () => {
    const user = userEvent.setup();
    await openFor(1_234_567_890_123);
    await waitFor(() => expect(capacityInput().value).toBe("1.235"));

    await addTag(user, "new");
    await user.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(mockMutation.mutate).toHaveBeenCalledTimes(1));
    expect(mockMutation.mutate.mock.calls[0][0].capacity).toBe(
      1_234_567_890_123
    );
  });

  it("sends a typed decimal as whole bytes", async () => {
    const user = userEvent.setup();
    await openFor(1_800_000_000_000);
    await waitFor(() => expect(capacityInput().value).toBe("1.8"));

    await user.clear(capacityInput());
    await user.type(capacityInput(), "1.5");
    await user.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(mockMutation.mutate).toHaveBeenCalledTimes(1));
    expect(mockMutation.mutate.mock.calls[0][0].capacity).toBe(
      1_500_000_000_000
    );
  });

  it("still sends capacity null for a gateway node", async () => {
    const user = userEvent.setup();
    await openFor(null);
    await waitFor(() => expect(screen.queryByRole("spinbutton")).toBeNull());

    await user.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(mockMutation.mutate).toHaveBeenCalledTimes(1));
    expect(mockMutation.mutate.mock.calls[0][0].capacity).toBeNull();
  });
});
