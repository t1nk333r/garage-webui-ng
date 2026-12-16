import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { CorsRule, CorsStatus } from "../../types";
import { corsFormSchema, corsRuleSchema } from "../schema";
import { corsRuleToForm } from "./cors";
import CorsRulesSection from "./cors-rules";

const mocks = vi.hoisted(() => ({
  status: undefined as unknown as CorsStatus,
  mutate: vi.fn(),
  canWrite: true,
}));

vi.mock("../context", () => ({
  useBucketContext: () => ({
    bucketName: "my-bucket",
    browseName: "my-bucket",
    bucket: { id: "b1" },
  }),
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ canWrite: mocks.canWrite }),
}));

vi.mock("../hooks", () => ({
  useCors: () => ({ data: mocks.status, isLoading: false, error: null }),
  useUpdateCors: () => ({ mutate: mocks.mutate, isPending: false }),
}));

const rule = (overrides: Partial<CorsRule> = {}): CorsRule => ({
  id: "web-app",
  allowedOrigins: ["https://app.example.com"],
  allowedMethods: ["GET", "HEAD"],
  allowedHeaders: ["*"],
  exposeHeaders: [],
  maxAgeSeconds: null,
  ...overrides,
});

const setRules = (...rules: CorsRule[]) => {
  mocks.status = { available: true, reason: "", rules };
};

const renderSection = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <CorsRulesSection />
      </MemoryRouter>
    </QueryClientProvider>
  );

/** The open rule dialog's submit button. */
const submitButton = () =>
  document.querySelector<HTMLButtonElement>("form button[type=submit]")!;

const originsBox = () => screen.getByLabelText("Allowed origins (one per line)");

describe("CorsRulesSection", () => {
  beforeEach(() => {
    mocks.mutate.mockReset();
    mocks.canWrite = true;
    setRules();
  });

  it("shows each rule's origins and methods", () => {
    setRules(
      rule(),
      rule({
        id: "uploads",
        allowedOrigins: ["https://one.example.com", "http://localhost:5173"],
        allowedMethods: ["GET", "PUT", "POST"],
      })
    );
    renderSection();

    expect(screen.getByText("https://app.example.com")).toBeTruthy();
    expect(screen.getByText("https://one.example.com")).toBeTruthy();
    expect(screen.getByText("http://localhost:5173")).toBeTruthy();
    // The closed dialog also has a box per method, so look in the table only.
    const table = within(screen.getByRole("table"));
    expect(table.getAllByText("GET")).toHaveLength(2);
    expect(table.getAllByText("HEAD")).toHaveLength(1);
    expect(table.getAllByText("PUT")).toHaveLength(1);
    expect(table.getAllByText("POST")).toHaveLength(1);
    expect(screen.getByText(/The console itself doesn't need this/)).toBeTruthy();
  });

  it("fills the form from the Browser uploads preset and sends the whole list", async () => {
    setRules(rule());
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Add rule" }));
    await userEvent.type(originsBox(), "http://localhost:5173");
    await userEvent.click(screen.getByRole("button", { name: "Browser uploads" }));

    // The preset keeps the origin that was typed and fills the rest.
    expect((originsBox() as HTMLTextAreaElement).value).toBe("http://localhost:5173");
    expect(mocks.mutate).not.toHaveBeenCalled();

    await userEvent.click(submitButton());
    expect(mocks.mutate).toHaveBeenCalledTimes(1);
    expect(mocks.mutate).toHaveBeenCalledWith([
      rule(),
      {
        id: "",
        allowedOrigins: ["http://localhost:5173"],
        allowedMethods: ["GET", "PUT", "POST", "HEAD"],
        allowedHeaders: ["*"],
        exposeHeaders: ["ETag"],
        maxAgeSeconds: 3600,
      },
    ]);
  });

  it("warns about origin * with a write method, and still saves", async () => {
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Add rule" }));
    expect(screen.queryByText(/Any website can send these requests/)).toBeNull();

    await userEvent.type(originsBox(), "*");
    // GET alone is not a write.
    expect(screen.queryByText(/Any website can send these requests/)).toBeNull();

    await userEvent.click(screen.getByRole("checkbox", { name: "PUT" }));
    expect(screen.getByText(/Any website can send these requests/)).toBeTruthy();

    await userEvent.click(submitButton());
    expect(mocks.mutate).toHaveBeenCalledTimes(1);
    expect(mocks.mutate.mock.calls[0][0]).toEqual([
      expect.objectContaining({
        allowedOrigins: ["*"],
        allowedMethods: ["GET", "PUT"],
      }),
    ]);
  });

  it("does not warn about a named origin with PUT", async () => {
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Add rule" }));
    await userEvent.type(originsBox(), "https://app.example.com");
    await userEvent.click(screen.getByRole("checkbox", { name: "PUT" }));
    expect(screen.queryByText(/Any website can send these requests/)).toBeNull();
  });

  it("removes the last rule by sending an empty list", async () => {
    setRules(rule());
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Remove web-app" }));
    expect(mocks.mutate).toHaveBeenCalledWith([]);
  });

  it("keeps the other rules when one is edited", async () => {
    const other = rule({ id: "other", allowedOrigins: ["https://other.example.com"] });
    setRules(rule(), other);
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Edit web-app" }));
    await userEvent.click(screen.getByRole("checkbox", { name: "PUT" }));
    await userEvent.click(submitButton());

    expect(mocks.mutate).toHaveBeenCalledWith([
      rule({ allowedMethods: ["GET", "PUT", "HEAD"] }),
      other,
    ]);
  });

  it("shows a viewer the rules and no controls", () => {
    mocks.canWrite = false;
    setRules(rule());
    renderSection();

    expect(screen.getByText("https://app.example.com")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /add rule/i })).toBeNull();
    expect(screen.queryByRole("button", { name: /^edit /i })).toBeNull();
    expect(screen.queryByRole("button", { name: /^remove /i })).toBeNull();
  });

  it("says why rules are unavailable and links to Permissions", () => {
    mocks.status = {
      available: false,
      reason: "no access key with Owner permission is assigned to bucket",
      rules: [],
    };
    renderSection();

    expect(screen.getByText(/no access key with Owner permission/)).toBeTruthy();
    const link = screen.getByRole("link", { name: "Open Permissions" });
    expect(link.getAttribute("href")).toContain("tab=permissions");
    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.queryByRole("button", { name: /add rule/i })).toBeNull();
  });

  it("refuses a form with no origin before sending anything", async () => {
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Add rule" }));
    await userEvent.click(submitButton());

    expect(
      await within(document.body).findByText("Add at least one origin")
    ).toBeTruthy();
    expect(mocks.mutate).not.toHaveBeenCalled();
  });

  it("refuses a form with no method before sending anything", async () => {
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Add rule" }));
    await userEvent.type(originsBox(), "https://app.example.com");
    await userEvent.click(screen.getByRole("checkbox", { name: "GET" }));
    await userEvent.click(submitButton());

    expect(
      await within(document.body).findByText("Choose at least one method")
    ).toBeTruthy();
    expect(mocks.mutate).not.toHaveBeenCalled();
  });
});

describe("CORS schemas", () => {
  const form = (overrides = {}) => ({ ...corsRuleToForm(rule()), ...overrides });

  it("accept the form a rule produces", () => {
    expect(corsFormSchema.safeParse(form()).success).toBe(true);
  });

  it("refuse a form with no origin or no method", () => {
    expect(corsFormSchema.safeParse(form({ origins: "  \n " })).success).toBe(false);
    expect(
      corsFormSchema.safeParse(
        form({ methods: { GET: false, PUT: false, POST: false, DELETE: false, HEAD: false } })
      ).success
    ).toBe(false);
  });

  it("refuse an origin without a scheme or with a path", () => {
    expect(corsFormSchema.safeParse(form({ origins: "example.com" })).success).toBe(false);
    expect(corsFormSchema.safeParse(form({ origins: "https://a.com/path" })).success).toBe(false);
    expect(corsFormSchema.safeParse(form({ origins: "https://*.*.a.com" })).success).toBe(false);
    expect(corsFormSchema.safeParse(form({ origins: "https://*.a.com\n*" })).success).toBe(true);
  });

  it("refuse a bad header name and a max age out of range", () => {
    expect(corsFormSchema.safeParse(form({ allowedHeaders: "bad header" })).success).toBe(false);
    expect(corsFormSchema.safeParse(form({ maxAge: "86401" })).success).toBe(false);
    expect(corsFormSchema.safeParse(form({ maxAge: "1.5" })).success).toBe(false);
    expect(corsFormSchema.safeParse(form({ maxAge: "0" })).success).toBe(true);
  });

  it("refuse a rule with no origin", () => {
    expect(corsRuleSchema.safeParse(rule({ allowedOrigins: [] })).success).toBe(false);
  });
});
