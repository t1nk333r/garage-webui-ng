import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
  type MockInstance,
} from "vitest";
import DropZone from "./drop-zone";
import uploadQueue from "./upload-queue";

// `vi.mock` is hoisted above the imports, so the mutable state it closes over
// has to be hoisted with it.
const mocks = vi.hoisted(() => ({
  canWrite: true,
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ canWrite: mocks.canWrite }),
}));
vi.mock("../context", () => ({
  useBucketContext: () => ({ browseName: "photos" }),
}));
vi.mock("sonner", () => ({ toast: mocks.toast }));

const makeFile = (name: string) => new File(["x"], name);

const fileEntry = (name: string) => ({
  isFile: true,
  isDirectory: false,
  name,
  file: (ok: (f: File) => void) => ok(makeFile(name)),
});

const dirEntry = (name: string, children: unknown[]) => ({
  isFile: false,
  isDirectory: true,
  name,
  createReader: () => {
    let done = false;
    return {
      readEntries: (ok: (e: unknown[]) => void) => {
        ok(done ? [] : children);
        done = true;
      },
    };
  },
});

const renderZone = (prefix = "docs/") =>
  render(
    <DropZone prefix={prefix}>
      <div data-testid="list">objects</div>
    </DropZone>
  );

describe("DropZone", () => {
  let enqueue: MockInstance<typeof uploadQueue.enqueue>;

  beforeEach(() => {
    mocks.canWrite = true;
    mocks.toast.success.mockClear();
    mocks.toast.error.mockClear();
    mocks.toast.info.mockClear();
    enqueue = vi.spyOn(uploadQueue, "enqueue").mockImplementation(() => {});
  });

  afterEach(() => {
    enqueue.mockRestore();
  });

  it("enqueues two dropped files under the current prefix and says so", async () => {
    renderZone("docs/");
    const files = [makeFile("a.txt"), makeFile("b.txt")];

    fireEvent.drop(screen.getByTestId("list"), {
      dataTransfer: {
        types: ["Files"],
        items: files.map((f) => ({
          kind: "file",
          webkitGetAsEntry: () => fileEntry(f.name),
        })),
        files,
      },
    });

    await waitFor(() => expect(enqueue).toHaveBeenCalledTimes(1));
    const [bucket, prefix, entries] = enqueue.mock.calls[0];
    expect(bucket).toBe("photos");
    expect(prefix).toBe("docs/");
    expect(entries.map((e) => e.path)).toEqual([
      "a.txt",
      "b.txt",
    ]);
    expect(mocks.toast.success).toHaveBeenCalledWith(
      "Uploading 2 files to docs/"
    );
  });

  it("enqueues a dropped folder with its name and structure kept", async () => {
    renderZone("docs/");
    const tree = dirEntry("folder", [
      fileEntry("top.txt"),
      dirEntry("sub", [fileEntry("deep.txt")]),
      dirEntry("empty", []),
    ]);

    fireEvent.drop(screen.getByTestId("list"), {
      dataTransfer: {
        types: ["Files"],
        items: [{ kind: "file", webkitGetAsEntry: () => tree }],
        files: [],
      },
    });

    await waitFor(() => expect(enqueue).toHaveBeenCalledTimes(1));
    const entries = enqueue.mock.calls[0][2];
    expect(entries.map((e) => "docs/" + e.path)).toEqual([
      "docs/folder/top.txt",
      "docs/folder/sub/deep.txt",
    ]);
    expect(mocks.toast.success).toHaveBeenCalledWith(
      "Uploading 2 files to docs/. Skipped 1 empty folder."
    );
  });

  it("ignores a drag that carries no files", async () => {
    renderZone();
    const zone = screen.getByTestId("list");
    const dataTransfer = {
      types: ["text/plain", "text/uri-list"],
      items: [{ kind: "string" }],
      files: [],
    };

    fireEvent.dragEnter(zone, { dataTransfer });
    expect(screen.queryByRole("status")).toBeNull();

    fireEvent.drop(zone, { dataTransfer });
    await new Promise((r) => setTimeout(r, 0));

    expect(enqueue).not.toHaveBeenCalled();
    expect(mocks.toast.success).not.toHaveBeenCalled();
  });

  it("shows the overlay while files are dragged over, and hides it after", () => {
    renderZone("docs/");
    const zone = screen.getByTestId("list");
    const dataTransfer = { types: ["Files"], items: [], files: [] };

    fireEvent.dragEnter(zone, { dataTransfer });
    expect(screen.getByRole("status").textContent).toBe(
      "Drop to upload to docs/"
    );

    fireEvent.dragLeave(zone, { dataTransfer });
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("names the bucket root when there is no prefix", () => {
    renderZone("");
    fireEvent.dragEnter(screen.getByTestId("list"), {
      dataTransfer: { types: ["Files"], items: [], files: [] },
    });
    expect(screen.getByRole("status").textContent).toBe(
      "Drop to upload to the bucket root"
    );
  });

  it("gives a viewer no overlay and no upload", async () => {
    mocks.canWrite = false;
    renderZone();
    const zone = screen.getByTestId("list");
    const dataTransfer = {
      types: ["Files"],
      items: [{ kind: "file", webkitGetAsEntry: () => fileEntry("a.txt") }],
      files: [makeFile("a.txt")],
    };

    fireEvent.dragEnter(zone, { dataTransfer });
    expect(screen.queryByRole("status")).toBeNull();

    fireEvent.drop(zone, { dataTransfer });
    await new Promise((r) => setTimeout(r, 0));

    expect(enqueue).not.toHaveBeenCalled();
  });
});
