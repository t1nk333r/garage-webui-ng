import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import appStore from "@/stores/app-store";
import { APIError } from "@/lib/api";
import LoginPage from "./login";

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

// `vi.mock` is hoisted above the imports, so the state it closes over has to
// be hoisted with it.
const mockAuth = vi.hoisted(() => ({
  oidc: { enabled: false, name: "single sign-on" },
}));
const mockLogin = vi.hoisted(() => ({
  state: { mutate: () => {}, isPending: false, error: null as Error | null },
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ oidc: mockAuth.oidc }),
}));

vi.mock("./hooks", () => ({
  useLogin: () => mockLogin.state,
}));

const renderAt = (path: string) =>
  render(
    <MemoryRouter initialEntries={[path]}>
      <LoginPage />
    </MemoryRouter>
  );

beforeEach(() => {
  mockAuth.oidc = { enabled: false, name: "single sign-on" };
  mockLogin.state = { mutate: vi.fn(), isPending: false, error: null };
});

afterEach(() => {
  appStore.setDesign("refined");
});

describe.each([
  { design: "refined" as const, submit: "Sign in" },
  { design: "original" as const, submit: "Login" },
])("LoginPage single sign-on ($design design)", ({ design, submit }) => {
  beforeEach(() => {
    appStore.setDesign(design);
  });

  it("offers no provider button while single sign-on is off", () => {
    renderAt("/auth/login");

    expect(screen.queryByRole("link", { name: /sign in with/i })).toBeNull();
    expect(screen.getByRole("button", { name: submit })).toBeInTheDocument();
  });

  it("links to the server's sign-in route, named after the provider", () => {
    mockAuth.oidc = { enabled: true, name: "Pocket ID" };
    renderAt("/auth/login");

    const link = screen.getByRole("link", { name: "Sign in with Pocket ID" });
    expect(link).toHaveAttribute("href", "/api/auth/oidc/login");
    // Password sign-in stays available beside it.
    expect(screen.getByRole("button", { name: submit })).toBeInTheDocument();
  });

  it("explains a refused sign-in from the callback's error code", () => {
    mockAuth.oidc = { enabled: true, name: "Pocket ID" };
    renderAt("/auth/login?error=no_account");

    expect(screen.getByRole("alert")).toHaveTextContent(
      "No account here matches your Pocket ID sign-in."
    );
  });

  it("falls back to a generic message for an unknown code", () => {
    mockAuth.oidc = { enabled: true, name: "Pocket ID" };
    renderAt("/auth/login?error=something-new");

    expect(screen.getByRole("alert")).toHaveTextContent(
      "Sign-in with Pocket ID failed."
    );
  });
});

describe("LoginPage refined design", () => {
  it("labels both fields and asks the browser for saved credentials", () => {
    renderAt("/auth/login");

    expect(screen.getByLabelText("Username")).toHaveAttribute(
      "autocomplete",
      "username"
    );
    expect(screen.getByLabelText("Password")).toHaveAttribute(
      "autocomplete",
      "current-password"
    );
  });

  it("shows and hides the password", () => {
    renderAt("/auth/login");
    const password = screen.getByLabelText("Password");
    expect(password).toHaveAttribute("type", "password");

    fireEvent.click(screen.getByRole("button", { name: "Show password" }));
    expect(password).toHaveAttribute("type", "text");

    fireEvent.click(screen.getByRole("button", { name: "Hide password" }));
    expect(password).toHaveAttribute("type", "password");
  });

  it("says a wrong password under the form", () => {
    mockLogin.state.error = new APIError("invalid username or password", 401);
    renderAt("/auth/login");

    expect(screen.getByRole("alert")).toHaveTextContent(
      "The username or password is wrong."
    );
  });

  it("warns while Caps Lock is on", () => {
    renderAt("/auth/login");
    const password = screen.getByLabelText("Password");

    fireEvent.keyUp(password, { key: "a", modifierCapsLock: true });
    expect(screen.getByText("Caps Lock is on.")).toBeInTheDocument();

    fireEvent.keyUp(password, { key: "a" });
    expect(screen.queryByText("Caps Lock is on.")).toBeNull();
  });
});
