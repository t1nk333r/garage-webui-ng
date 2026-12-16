import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { LifecycleRule, LifecycleStatus } from "../../types";
import { lifecycleFormSchema, lifecycleRuleSchema } from "../schema";
import { ruleToForm } from "./lifecycle";
import LifecycleRulesSection from "./lifecycle-rules";

const mocks = vi.hoisted(() => ({
  status: undefined as unknown as LifecycleStatus,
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
  useLifecycle: () => ({ data: mocks.status, isLoading: false, error: null }),
  useUpdateLifecycle: () => ({ mutate: mocks.mutate, isPending: false }),
}));

const rule = (overrides: Partial<LifecycleRule> = {}): LifecycleRule => ({
  id: "logs-90d",
  enabled: true,
  prefix: "logs/",
  sizeGreaterThan: null,
  sizeLessThan: null,
  expirationDays: 90,
  expirationDate: null,
  abortUploadsAfterDays: null,
  ...overrides,
});

const abortOnly = rule({
  id: "stale-uploads",
  prefix: "",
  expirationDays: null,
  abortUploadsAfterDays: 7,
});

const renderSection = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <LifecycleRulesSection />
      </MemoryRouter>
    </QueryClientProvider>
  );

/** The open rule dialog's submit button. */
const submitButton = () =>
  document.querySelector<HTMLButtonElement>("form button[type=submit]")!;

/**
 * Whether the confirm dialog is showing. A closed daisyUI modal stays in the
 * DOM, so finding its text proves nothing: look for the open class.
 */
const confirmShowing = () =>
  [...document.querySelectorAll("dialog.modal-open")].some((d) =>
    d.textContent?.includes("Delete objects automatically?")
  );

const setRules = (...rules: LifecycleRule[]) => {
  mocks.status = { available: true, reason: "", rules };
};

describe("LifecycleRulesSection", () => {
  beforeEach(() => {
    mocks.mutate.mockReset();
    mocks.canWrite = true;
    setRules();
  });

  it("describes what each rule applies to and does", () => {
    setRules(
      rule(),
      rule({
        id: "big-tmp",
        prefix: "tmp/",
        sizeGreaterThan: 1024 * 1024,
        sizeLessThan: 1024 ** 3,
        expirationDays: null,
        expirationDate: "2026-12-31",
        abortUploadsAfterDays: 7,
      }),
      abortOnly
    );
    renderSection();

    expect(screen.getByText("Names starting with logs/")).toBeTruthy();
    expect(screen.getByText("Delete objects 90 days after upload")).toBeTruthy();
    expect(
      screen.getByText(
        "Names starting with tmp/, Larger than 1.0 MB and smaller than 1.0 GB"
      )
    ).toBeTruthy();
    expect(screen.getByText("Delete objects on 2026-12-31")).toBeTruthy();
    expect(screen.getAllByText("Abort unfinished uploads after 7 days")).toHaveLength(2);
    expect(screen.getByText("Whole bucket")).toBeTruthy();
    expect(screen.getByText(/once a day at midnight/)).toBeTruthy();
  });

  it("asks before saving a rule that deletes, then sends the whole list", async () => {
    setRules(abortOnly);
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Add rule" }));
    await userEvent.type(screen.getByLabelText("Names starting with"), "logs/");
    // A new rule starts as "delete after 30 days".
    await userEvent.click(submitButton());

    expect(mocks.mutate).not.toHaveBeenCalled();
    expect(confirmShowing()).toBe(true);
    // It names the rule's scope and what happens to it.
    expect(screen.getByText(/Delete objects 30 days after upload/)).toBeTruthy();
    expect(screen.getByText("Names starting with logs/")).toBeTruthy();

    await userEvent.click(screen.getByRole("button", { name: "Save rules" }));
    expect(mocks.mutate).toHaveBeenCalledTimes(1);
    const sent = mocks.mutate.mock.calls[0][0] as LifecycleRule[];
    expect(sent).toHaveLength(2);
    expect(sent[0]).toEqual(abortOnly);
    expect(sent[1]).toMatchObject({
      id: "",
      enabled: true,
      prefix: "logs/",
      expirationDays: 30,
      expirationDate: null,
      abortUploadsAfterDays: null,
    });
  });

  it("saves a rule that only aborts uploads without asking", async () => {
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Add rule" }));
    await userEvent.selectOptions(screen.getByLabelText("Delete objects"), "none");
    await userEvent.click(screen.getByRole("checkbox", { name: "Abort unfinished uploads" }));
    await userEvent.click(submitButton());

    expect(confirmShowing()).toBe(false);
    expect(mocks.mutate).toHaveBeenCalledTimes(1);
    expect(mocks.mutate.mock.calls[0][0]).toEqual([
      expect.objectContaining({
        expirationDays: null,
        expirationDate: null,
        abortUploadsAfterDays: 7,
      }),
    ]);
  });

  it("sends the whole list with a rule's enabled flag flipped", async () => {
    // Both rules are off after the flip, so there is nothing to confirm.
    setRules(rule({ enabled: true }), abortOnly);
    renderSection();

    await userEvent.click(screen.getByRole("checkbox", { name: "Enable logs-90d" }));
    // The other rule still only aborts uploads, so no confirm is needed.
    expect(mocks.mutate).toHaveBeenCalledWith([
      { ...rule(), enabled: false },
      abortOnly,
    ]);
  });

  it("does not ask again when a save adds no new deletion", async () => {
    // An existing deleting rule stays as it is; disabling the other rule and
    // removing one must not ask about the rule that was already saved.
    setRules(rule(), abortOnly);
    renderSection();

    await userEvent.click(
      screen.getByRole("checkbox", { name: "Enable stale-uploads" })
    );
    expect(confirmShowing()).toBe(false);
    expect(mocks.mutate).toHaveBeenCalledWith([
      rule(),
      { ...abortOnly, enabled: false },
    ]);

    mocks.mutate.mockReset();
    await userEvent.click(
      screen.getByRole("button", { name: "Remove stale-uploads" })
    );
    expect(confirmShowing()).toBe(false);
    expect(mocks.mutate).toHaveBeenCalledWith([rule()]);
  });

  it("asks when a deleting rule is turned back on", async () => {
    setRules(rule({ enabled: false }));
    renderSection();

    await userEvent.click(screen.getByRole("checkbox", { name: "Enable logs-90d" }));
    expect(confirmShowing()).toBe(true);
    expect(mocks.mutate).not.toHaveBeenCalled();
  });

  it("removes the last rule by sending an empty list", async () => {
    setRules(rule({ expirationDays: null, abortUploadsAfterDays: 3 }));
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Remove logs-90d" }));
    expect(mocks.mutate).toHaveBeenCalledWith([]);
  });

  it("shows a viewer the rules and no controls", () => {
    mocks.canWrite = false;
    setRules(rule(), abortOnly);
    renderSection();

    expect(screen.getByText("Names starting with logs/")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /add rule/i })).toBeNull();
    expect(screen.queryByRole("button", { name: /^edit /i })).toBeNull();
    expect(screen.queryByRole("button", { name: /^remove /i })).toBeNull();
    expect(screen.queryByRole("checkbox")).toBeNull();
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

  it("refuses a rule with no action before sending anything", async () => {
    renderSection();

    await userEvent.click(screen.getByRole("button", { name: "Add rule" }));
    await userEvent.selectOptions(screen.getByLabelText("Delete objects"), "none");
    await userEvent.click(submitButton());

    expect(
      await within(document.body).findByText(/Choose what this rule does/)
    ).toBeTruthy();
    expect(mocks.mutate).not.toHaveBeenCalled();
  });
});

describe("lifecycle schemas", () => {
  const form = (overrides = {}) => ({
    ...ruleToForm(rule()),
    ...overrides,
  });

  it("refuse a form with no action", () => {
    const r = lifecycleFormSchema.safeParse(
      form({ expiration: "none", abort: false })
    );
    expect(r.success).toBe(false);
  });

  it("refuse a rule with both days and a date", () => {
    const r = lifecycleRuleSchema.safeParse(
      rule({ expirationDays: 3, expirationDate: "2026-12-31" })
    );
    expect(r.success).toBe(false);
    expect(JSON.stringify(r.error?.issues)).toContain("not both");
  });

  it("refuse days out of range and a bad date", () => {
    expect(lifecycleFormSchema.safeParse(form({ expirationDays: "0" })).success).toBe(false);
    expect(lifecycleFormSchema.safeParse(form({ expirationDays: "36501" })).success).toBe(false);
    expect(
      lifecycleFormSchema.safeParse(
        form({ expiration: "date", expirationDate: "2026-02-30" })
      ).success
    ).toBe(false);
    expect(lifecycleFormSchema.safeParse(form()).success).toBe(true);
  });

  it("refuse a minimum size that is not below the maximum", () => {
    expect(
      lifecycleFormSchema.safeParse(form({ minSizeMB: "5", maxSizeMB: "5" })).success
    ).toBe(false);
  });
});
