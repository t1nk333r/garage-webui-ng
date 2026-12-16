import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { PageContextProvider } from "@/context/page-context";
import { Bucket } from "../types";
import ManageBucketPage from "./page";

// A Garage bucket id: 64 lowercase hex characters.
const BUCKET_ID = "ab".repeat(32);

const mockApi = vi.hoisted(() => ({
  bucket: undefined as unknown,
  get: vi.fn(),
}));

vi.mock("@/lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api")>();
  return { ...actual, default: { ...actual.default, get: mockApi.get } };
});

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ canWrite: true }),
}));

vi.mock("@/hooks/useConfig", () => ({
  useConfig: () => ({ data: undefined }),
}));

const bucketWith = (overrides: Partial<Bucket>): Bucket => ({
  id: BUCKET_ID,
  globalAliases: [],
  localAliases: [{ accessKeyId: "GKapp", alias: "only-local" }],
  websiteAccess: false,
  websiteConfig: null,
  // The Browse tab waits for a key with read and write access.
  keys: [
    {
      accessKeyId: "GKapp",
      name: "app",
      permissions: { read: true, write: true, owner: false },
      bucketLocalAliases: ["only-local"],
    },
  ],
  objects: 0,
  bytes: 0,
  unfinishedUploads: 0,
  unfinishedMultipartUploads: 0,
  unfinishedMultipartUploadParts: 0,
  unfinishedMultipartUploadBytes: 0,
  quotas: { maxSize: null, maxObjects: null },
  ...overrides,
});

const renderPage = (tab = "browse") => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <PageContextProvider>
        <MemoryRouter initialEntries={[`/buckets/${BUCKET_ID}?tab=${tab}`]}>
          <Routes>
            <Route path="/buckets/:id" element={<ManageBucketPage />} />
          </Routes>
        </MemoryRouter>
      </PageContextProvider>
    </QueryClientProvider>
  );
};

const browsedPaths = () =>
  mockApi.get.mock.calls
    .map((call) => call[0] as string)
    .filter((path) => path.startsWith("/browse/"));

describe("ManageBucketPage", () => {
  beforeEach(() => {
    mockApi.get.mockReset();
    mockApi.get.mockImplementation(async (path: string) => {
      if (path === "/v2/GetBucketInfo") return mockApi.bucket;
      if (path.startsWith("/browse/")) {
        return { prefixes: [], objects: [], prefix: "", nextToken: null };
      }
      return {};
    });
  });

  it("browses a bucket that has no global alias, by its id", async () => {
    mockApi.bucket = bucketWith({ globalAliases: [] });
    renderPage();

    await waitFor(() => expect(browsedPaths()).toContain(`/browse/${BUCKET_ID}`));
    // The old warning said the bucket could not be browsed at all.
    expect(screen.queryByText(/cannot be browsed/i)).toBeNull();
    expect(screen.getByText(/You can browse it/i)).toBeTruthy();
    expect(screen.getByText(/directory listings/i)).toBeTruthy();
  });

  it("browses a bucket that has a global alias by that alias, with no note", async () => {
    mockApi.bucket = bucketWith({ globalAliases: ["photos"] });
    renderPage();

    await waitFor(() => expect(browsedPaths()).toContain("/browse/photos"));
    expect(browsedPaths()).not.toContain(`/browse/${BUCKET_ID}`);
    expect(screen.queryByText(/This bucket has no global alias/i)).toBeNull();
  });
});
