import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import BlockErrorsCard from "./block-errors-card";

const state = vi.hoisted(() => ({
  canWrite: true,
  retry: vi.fn(),
  purge: vi.fn(),
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ canWrite: state.canWrite }),
}));

vi.mock("@/pages/buckets/hooks", () => ({
  useBuckets: () => ({ data: [] }),
}));

vi.mock("../hooks", () => ({
  useBlockErrors: () => ({
    isLoading: false,
    error: null,
    data: {
      success: {
        n1: [
          { blockHash: "aaaa1111", refcount: 1, errorCount: 3, lastTrySecsAgo: 10, nextTryInSecs: 60 },
        ],
        n2: [
          { blockHash: "bbbb2222", refcount: 2, errorCount: 1, lastTrySecsAgo: 5, nextTryInSecs: 30 },
        ],
      },
      error: {},
    },
  }),
  useBlockInfo: () => ({ data: undefined, isLoading: false, error: null }),
  useRetryBlocks: () => ({ mutate: state.retry, isPending: false }),
  usePurgeBlocks: () => ({ mutate: state.purge, isPending: false }),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const renderCard = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <BlockErrorsCard node="*" hostnames={{ n1: "luna", n2: "mars" }} />
      </MemoryRouter>
    </QueryClientProvider>
  );

describe("BlockErrorsCard", () => {
  beforeEach(() => {
    state.canWrite = true;
    state.retry.mockClear();
    state.purge.mockClear();
  });

  it("retries every block on the node that reported it", async () => {
    const user = userEvent.setup();
    renderCard();
    await user.click(screen.getByRole("button", { name: /retry all 2/i }));
    const byNode = state.retry.mock.calls[0][0] as Map<string, string[]>;
    expect([...byNode]).toEqual([
      ["n1", ["aaaa1111"]],
      ["n2", ["bbbb2222"]],
    ]);
  });

  it("acts on the selection when there is one", async () => {
    const user = userEvent.setup();
    renderCard();
    await user.click(screen.getByLabelText(/select block bbbb2222/i));
    await user.click(screen.getByRole("button", { name: /retry 1 selected/i }));
    expect([...(state.retry.mock.calls[0][0] as Map<string, string[]>)]).toEqual([
      ["n2", ["bbbb2222"]],
    ]);
  });

  it("purges only after the phrase is typed", async () => {
    const user = userEvent.setup();
    renderCard();
    await user.click(screen.getByRole("button", { name: /purge all 2/i }));
    const confirm = screen.getByRole("button", { name: /purge and delete objects/i });
    expect(confirm).toBeDisabled();
    await user.type(screen.getByLabelText(/type purge to confirm/i), "purge");
    expect(confirm).toBeEnabled();
    await user.click(confirm);
    await waitFor(() => expect(state.purge).toHaveBeenCalledTimes(1));
    expect([...(state.purge.mock.calls[0][0] as Map<string, string[]>)]).toEqual([
      ["n1", ["aaaa1111"]],
      ["n2", ["bbbb2222"]],
    ]);
  });

  it("shows a viewer the errors without any action", () => {
    state.canWrite = false;
    renderCard();
    expect(screen.getByText("luna")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /retry/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /purge/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  });
});
