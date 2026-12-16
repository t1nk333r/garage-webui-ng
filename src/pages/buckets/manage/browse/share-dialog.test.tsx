import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ShareDialog from "./share-dialog";
import { shareDialog } from "./stores";

const BUCKET_ID = "cd".repeat(32);

const mockApi = vi.hoisted(() => ({ get: vi.fn() }));

vi.mock("@/lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api")>();
  return { ...actual, default: { ...actual.default, get: mockApi.get } };
});

const mockContext = vi.hoisted(() => ({
  value: undefined as unknown,
}));

vi.mock("../context", () => ({
  useBucketContext: () => mockContext.value,
}));

// A website URL is buildable for any bucket that has a global alias.
vi.mock("@/hooks/useConfig", () => ({
  useConfig: () => ({
    data: {
      sharing: true,
      s3_web: { public_url: "https://{bucket}.sites.example.com" },
    },
  }),
}));

const renderDialog = () => {
  act(() => shareDialog.open({ key: "photo.png", prefix: "" }));
  return render(
    <MemoryRouter>
      <QueryClientProvider client={new QueryClient()}>
        <ShareDialog />
      </QueryClientProvider>
    </MemoryRouter>
  );
};

describe("ShareDialog", () => {
  beforeEach(() => {
    mockApi.get.mockReset();
    mockApi.get.mockResolvedValue({
      url: "https://s3.example.com/signed",
      expiresSeconds: 3600,
    });
  });

  it("offers a private link, but no website URL, for a bucket without a global alias", async () => {
    mockContext.value = {
      bucket: { id: BUCKET_ID, websiteAccess: true },
      bucketName: "",
      browseName: BUCKET_ID,
      refetch: vi.fn(),
    };
    renderDialog();

    await userEvent.click(screen.getByRole("button", { name: "Generate link" }));

    await waitFor(() =>
      expect(mockApi.get).toHaveBeenCalledWith(`/share/${BUCKET_ID}/photo.png`, {
        params: { expires: 3600 },
      })
    );
    expect(await screen.findByDisplayValue("https://s3.example.com/signed")).toBeTruthy();
    // No public link, and nothing that spells the bucket id as a website host.
    expect(screen.queryByText("Public link (no expiry)")).toBeNull();
    expect(document.body.innerHTML).not.toContain("sites.example.com");
  });

  it("still offers the website URL when the bucket has a global alias", () => {
    mockContext.value = {
      bucket: { id: BUCKET_ID, websiteAccess: true },
      bucketName: "photos",
      browseName: "photos",
      refetch: vi.fn(),
    };
    renderDialog();

    expect(screen.getByText("Public link (no expiry)")).toBeTruthy();
    expect(
      screen.getByDisplayValue("https://photos.sites.example.com/photo.png")
    ).toBeTruthy();
  });
});
