import { z } from "zod";

export const addAliasSchema = z.object({
  alias: z.string().min(1, "Alias is required"),
});

export type AddAliasSchema = z.infer<typeof addAliasSchema>;

export const websiteConfigSchema = z.object({
  websiteAccess: z.boolean(),
  websiteConfig: z
    .object({ indexDocument: z.string(), errorDocument: z.string() })
    .nullish(),
});

export type WebsiteConfigSchema = z.infer<typeof websiteConfigSchema>;

export const quotaSchema = z.object({
  enabled: z.boolean(),
  maxObjects: z.coerce.number<number>().nullish(),
  maxSize: z.coerce.number<number>().nullish(),
});

export type QuotaSchema = z.infer<typeof quotaSchema>;

export const allowKeysSchema = z.object({
  keys: z
    .object({
      checked: z.boolean(),
      keyId: z.string(),
      name: z.string(),
      read: z.boolean(),
      write: z.boolean(),
      owner: z.boolean(),
    })
    .array(),
});

export type AllowKeysSchema = z.infer<typeof allowKeysSchema>;

// --- Lifecycle rules -----------------------------------------------------------

/** Garage's own ceiling for a number of days. */
export const LIFECYCLE_MAX_DAYS = 36500;
export const BYTES_PER_MB = 1024 * 1024;

const isDays = (n: number) =>
  Number.isInteger(n) && n >= 1 && n <= LIFECYCLE_MAX_DAYS;
const daysMessage = `Enter a whole number of days from 1 to ${LIFECYCLE_MAX_DAYS}`;
const NO_ACTION =
  "Choose what this rule does: delete objects or abort unfinished uploads";

const isCalendarDate = (value: string) => {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const d = new Date(`${value}T00:00:00Z`);
  return !Number.isNaN(d.getTime()) && d.toISOString().startsWith(value);
};

/**
 * A rule as the API takes it. The backend checks the same things; this keeps a
 * bad rule from ever leaving the browser.
 */
export const lifecycleRuleSchema = z
  .object({
    id: z.string().max(255, "A name can be at most 255 characters"),
    enabled: z.boolean(),
    prefix: z.string(),
    sizeGreaterThan: z.number().min(0).nullable(),
    sizeLessThan: z.number().min(0).nullable(),
    expirationDays: z.number().nullable(),
    expirationDate: z.string().nullable(),
    abortUploadsAfterDays: z.number().nullable(),
  })
  .superRefine((r, ctx) => {
    const issue = (message: string) => ctx.addIssue({ code: "custom", message });
    if (
      r.expirationDays == null &&
      r.expirationDate == null &&
      r.abortUploadsAfterDays == null
    ) {
      issue(NO_ACTION);
    }
    if (r.expirationDays != null && r.expirationDate != null) {
      issue("Delete objects after a number of days or on a date, not both");
    }
    if (r.expirationDays != null && !isDays(r.expirationDays)) issue(daysMessage);
    if (r.abortUploadsAfterDays != null && !isDays(r.abortUploadsAfterDays)) {
      issue(daysMessage);
    }
    if (r.expirationDate != null && !isCalendarDate(r.expirationDate)) {
      issue("Enter the date as YYYY-MM-DD");
    }
    if (
      r.sizeGreaterThan != null &&
      r.sizeLessThan != null &&
      r.sizeGreaterThan >= r.sizeLessThan
    ) {
      issue("The minimum size must be smaller than the maximum size");
    }
  });

export const lifecycleRulesSchema = z.array(lifecycleRuleSchema).max(1000);

/**
 * The Add / Edit rule form. Numbers stay text until the form is valid, so an
 * empty box is "not set" rather than 0.
 */
export const lifecycleFormSchema = z
  .object({
    id: z.string().trim().max(255, "A name can be at most 255 characters"),
    enabled: z.boolean(),
    prefix: z.string(),
    minSizeMB: z.string().trim(),
    maxSizeMB: z.string().trim(),
    expiration: z.enum(["none", "days", "date"]),
    expirationDays: z.string().trim(),
    expirationDate: z.string().trim(),
    abort: z.boolean(),
    abortDays: z.string().trim(),
  })
  .superRefine((v, ctx) => {
    const issue = (path: string, message: string) =>
      ctx.addIssue({ code: "custom", path: [path], message });

    if (v.expiration === "none" && !v.abort) issue("expiration", NO_ACTION);
    if (v.expiration === "days" && !isDays(Number(v.expirationDays))) {
      issue("expirationDays", daysMessage);
    }
    if (v.expiration === "date" && !isCalendarDate(v.expirationDate)) {
      issue("expirationDate", "Pick a date");
    }
    if (v.abort && !isDays(Number(v.abortDays))) issue("abortDays", daysMessage);

    const size = (path: string, text: string) => {
      if (text === "") return null;
      const n = Number(text);
      if (!Number.isFinite(n) || n < 0) {
        issue(path, "Enter a size of 0 or more");
        return null;
      }
      return n;
    };
    const min = size("minSizeMB", v.minSizeMB);
    const max = size("maxSizeMB", v.maxSizeMB);
    if (min != null && max != null && min >= max) {
      issue("maxSizeMB", "The maximum size must be larger than the minimum");
    }
  });

export type LifecycleFormSchema = z.infer<typeof lifecycleFormSchema>;
