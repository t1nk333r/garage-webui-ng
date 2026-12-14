import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import LoginPage from "./login";

// `vi.mock` is hoisted above the imports, so the state it closes over has to
// be hoisted with it.
const mockAuth = vi.hoisted(() => ({
  oidc: { enabled: false, name: "single sign-on" },
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ oidc: mockAuth.oidc }),
}));

vi.mock("./hooks", () => ({
  useLogin: () => ({ mutate: vi.fn(), isPending: false }),
}));

const renderAt = (path: string) =>
  render(
    <MemoryRouter initialEntries={[path]}>
      <LoginPage />
    </MemoryRouter>
  );

describe("LoginPage single sign-on", () => {
  beforeEach(() => {
    mockAuth.oidc = { enabled: false, name: "single sign-on" };
  });

  it("offers no provider button while single sign-on is off", () => {
    renderAt("/auth/login");

    expect(screen.queryByRole("link", { name: /sign in with/i })).toBeNull();
    expect(screen.getByRole("button", { name: "Login" })).toBeInTheDocument();
  });

  it("links to the server's sign-in route, named after the provider", () => {
    mockAuth.oidc = { enabled: true, name: "Pocket ID" };
    renderAt("/auth/login");

    const link = screen.getByRole("link", { name: "Sign in with Pocket ID" });
    expect(link).toHaveAttribute("href", "/api/auth/oidc/login");
    // Password sign-in stays available beside it.
    expect(screen.getByRole("button", { name: "Login" })).toBeInTheDocument();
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
