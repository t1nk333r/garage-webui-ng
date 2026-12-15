import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import appStore from "@/stores/app-store";
import { APIError } from "@/lib/api";
import { asSentence } from "@/lib/utils";
import SetupPage from "./page";

// Node 26 defines an experimental global `localStorage` that is undefined
// unless --localstorage-file is given, and it shadows jsdom's. The persisted
// store captures its storage when the module loads, so a working one has to
// exist before the imports run — hence vi.hoisted.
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

const mockSetup = vi.hoisted(() => ({
  state: { mutate: () => {}, isPending: false, error: null as Error | null },
  options: undefined as unknown,
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ isLoading: false, needsSetup: true }),
}));

vi.mock("./hooks", () => ({
  useSetup: (options?: unknown) => {
    mockSetup.options = options;
    return mockSetup.state;
  },
}));

const renderSetup = () =>
  render(
    <MemoryRouter initialEntries={["/setup"]}>
      <SetupPage />
    </MemoryRouter>
  );

beforeEach(() => {
  mockSetup.state = { mutate: vi.fn(), isPending: false, error: null };
  mockSetup.options = undefined;
});

afterEach(() => {
  appStore.setDesign("refined");
});

describe("SetupPage refined design", () => {
  beforeEach(() => {
    appStore.setDesign("refined");
  });

  it("asks for new credentials with labeled fields", () => {
    renderSetup();

    expect(
      screen.getByRole("heading", { name: "Set up Garage WebUI-NG" })
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Username")).toHaveAttribute(
      "autocomplete",
      "username"
    );
    expect(screen.getByLabelText("Password")).toHaveAttribute(
      "autocomplete",
      "new-password"
    );
    expect(screen.getByLabelText("Password")).toHaveAccessibleDescription(
      "At least 10 characters."
    );
    expect(screen.getByLabelText("Confirm password")).toHaveAttribute(
      "autocomplete",
      "new-password"
    );
    expect(
      screen.getByRole("button", { name: "Create administrator" })
    ).toBeInTheDocument();
  });

  it("says a refused setup under the form instead of a toast", () => {
    mockSetup.state.error = new APIError("passwords do not match", 400);
    renderSetup();

    expect(screen.getByRole("alert")).toHaveTextContent("Passwords do not match.");
    expect(mockSetup.options).toHaveProperty("onError");
  });
});

describe("SetupPage original design", () => {
  it("keeps the card and the toast", () => {
    appStore.setDesign("original");
    renderSetup();

    expect(
      screen.getByRole("heading", { name: "Set up Garage WebUI-NG" })
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Show password" })).toBeNull();
    expect(mockSetup.options).toBeUndefined();
  });
});

describe("asSentence", () => {
  it("capitalizes a server message and ends it with a period", () => {
    expect(asSentence("passwords do not match")).toBe("Passwords do not match.");
    expect(asSentence("Already done!")).toBe("Already done!");
    expect(asSentence("  ")).toBe("");
  });
});
