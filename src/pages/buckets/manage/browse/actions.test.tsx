import { fireEvent, render, screen } from "@testing-library/react";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
  type MockInstance,
} from "vitest";
import Actions from "./actions";
import uploadQueue from "./upload-queue";
import { MAX_FILES_PER_UPLOAD } from "./upload-paths";

const mocks = vi.hoisted(() => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
}));

vi.mock("@/hooks/useAuth", () => ({ useAuth: () => ({ canWrite: true }) }));
vi.mock("../context", () => ({
  useBucketContext: () => ({ browseName: "photos" }),
}));
vi.mock("./hooks", () => ({
  usePutObject: () => ({ mutate: vi.fn(), isPending: false }),
}));
vi.mock("@tanstack/react-query", () => ({
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
}));
vi.mock("sonner", () => ({ toast: mocks.toast }));

const makeFile = (name: string, relativePath?: string) => {
  const file = new File(["x"], name);
  if (relativePath) {
    Object.defineProperty(file, "webkitRelativePath", { value: relativePath });
  }
  return file;
};

describe("Actions pickers", () => {
  let enqueue: MockInstance<typeof uploadQueue.enqueue>;
  let click: MockInstance<HTMLInputElement["click"]>;
  let picked: File[];
  let lastInput: HTMLInputElement | undefined;

  beforeEach(() => {
    mocks.toast.success.mockClear();
    mocks.toast.error.mockClear();
    mocks.toast.info.mockClear();
    enqueue = vi.spyOn(uploadQueue, "enqueue").mockImplementation(() => {});
    picked = [];
    lastInput = undefined;
    // Stands in for the file dialog: hands the chosen files to the input.
    const choose = (input: HTMLInputElement) => {
      lastInput = input;
      Object.defineProperty(input, "files", { value: picked });
      input.onchange?.({ target: input } as unknown as Event);
    };
    click = vi
      .spyOn(HTMLInputElement.prototype, "click")
      .mockImplementation(function (this: HTMLInputElement) {
        choose(this);
      });
  });

  afterEach(() => {
    enqueue.mockRestore();
    click.mockRestore();
  });

  it("picking a folder keeps the folder's own name in the keys", () => {
    picked = [
      makeFile("a.jpg", "album/a.jpg"),
      makeFile("b.jpg", "album/2026/b.jpg"),
    ];
    render(<Actions prefix="docs/" />);

    fireEvent.click(screen.getByTitle("Upload folder"));

    expect(lastInput?.webkitdirectory).toBe(true);
    expect(enqueue).toHaveBeenCalledTimes(1);
    const [bucket, prefix, entries] = enqueue.mock.calls[0];
    expect(bucket).toBe("photos");
    expect(prefix).toBe("docs/");
    expect(entries.map((e) => e.path)).toEqual([
      "album/a.jpg",
      "album/2026/b.jpg",
    ]);
    expect(mocks.toast.success).toHaveBeenCalledWith(
      "Uploading 2 files to docs/"
    );
  });

  it("picking files uploads them by name", () => {
    picked = [makeFile("a.txt")];
    render(<Actions prefix="" />);

    fireEvent.click(screen.getByTitle("Upload files"));

    expect(lastInput?.webkitdirectory).toBeFalsy();
    expect(enqueue.mock.calls[0][2].map((e) => e.path)).toEqual(
      ["a.txt"]
    );
    expect(mocks.toast.success).toHaveBeenCalledWith(
      "Uploading 1 file to the bucket root"
    );
  });

  it("refuses more files than the limit and queues nothing", () => {
    picked = Array.from({ length: MAX_FILES_PER_UPLOAD + 1 }, (_, i) =>
      makeFile(`f${i}.txt`)
    );
    render(<Actions prefix="" />);

    fireEvent.click(screen.getByTitle("Upload files"));

    expect(enqueue).not.toHaveBeenCalled();
    expect(mocks.toast.error).toHaveBeenCalledTimes(1);
    const message = mocks.toast.error.mock.calls[0][0] as string;
    expect(message).toContain("1001");
    expect(message).toContain("1000");
  });
});
