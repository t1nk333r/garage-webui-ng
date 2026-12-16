import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { Bucket } from "../types";
import BucketTable from "./bucket-table";

vi.mock("@/hooks/useConfig", () => ({
  useConfig: () => ({ data: undefined }),
}));

const bucket = (overrides: Partial<Bucket>): Bucket & { aliases: string[] } => {
  const merged: Bucket = {
    id: "ef".repeat(32),
    globalAliases: [],
    localAliases: [],
    websiteAccess: false,
    websiteConfig: null,
    keys: [],
    objects: 0,
    bytes: 0,
    unfinishedUploads: 0,
    unfinishedMultipartUploads: 0,
    unfinishedMultipartUploadParts: 0,
    unfinishedMultipartUploadBytes: 0,
    quotas: { maxSize: null, maxObjects: null },
    ...overrides,
  };
  return {
    ...merged,
    aliases: [
      ...merged.globalAliases,
      ...merged.localAliases.map((l) => l.alias),
    ],
  };
};

const renderTable = (items: ReturnType<typeof bucket>[]) =>
  render(
    <MemoryRouter>
      <BucketTable
        items={items}
        isLoading={false}
        error={null}
        onRetry={vi.fn()}
        isFiltered={false}
      />
    </MemoryRouter>
  );

describe("BucketTable", () => {
  it("links Browse for a bucket with only a local alias, to its id", () => {
    const local = bucket({
      localAliases: [{ accessKeyId: "GKapp", alias: "only-local" }],
    });
    renderTable([local]);

    const link = screen.getByRole("link", { name: "Browse only-local" });
    expect(link.getAttribute("href")).toBe(`/buckets/${local.id}?tab=browse`);
  });

  it("links Browse for a bucket with no alias at all, naming it by its id", () => {
    const bare = bucket({});
    renderTable([bare]);

    const link = screen.getByRole("link", { name: `Browse ${bare.id}` });
    expect(link.getAttribute("href")).toBe(`/buckets/${bare.id}?tab=browse`);
  });

  it("links Browse for a bucket with a global alias, as before", () => {
    const global = bucket({ globalAliases: ["photos"] });
    renderTable([global]);

    const link = screen.getByRole("link", { name: "Browse photos" });
    expect(link.getAttribute("href")).toBe(`/buckets/${global.id}?tab=browse`);
  });
});
