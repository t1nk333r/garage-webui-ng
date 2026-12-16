import { z } from "zod";
import { CORS_METHODS } from "../types";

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

// --- CORS rules ----------------------------------------------------------------

export const CORS_MAX_AGE_LIMIT = 86400;

const NO_ORIGIN = "Add at least one origin";
const NO_METHOD = "Choose at least one method";
const ORIGIN_MESSAGE =
  "Use * or an address like https://app.example.com (no path, one * at most)";
const HEADER_MESSAGE = "Use header names only, like Content-Type or *";
const MAX_AGE_MESSAGE = `Enter a whole number of seconds from 0 to ${CORS_MAX_AGE_LIMIT}`;

/** `*`, or scheme://host[:port] with at most one `*` and nothing after it. */
export const isCorsOrigin = (o: string) => {
  if (o === "*") return true;
  if (/\s/.test(o) || (o.match(/\*/g)?.length ?? 0) > 1) return false;
  const m = /^([A-Za-z][A-Za-z0-9+.-]*):\/\/(.+)$/.exec(o);
  return m !== null && !/[/?#@\\]/.test(m[2]);
};

/** An HTTP token, which includes the `*` wildcard. */
export const isHeaderName = (h: string) => /^[A-Za-z0-9!#$%&'*+.^_`|~-]+$/.test(h);

const isMaxAge = (n: number) =>
  Number.isInteger(n) && n >= 0 && n <= CORS_MAX_AGE_LIMIT;

/**
 * A rule as the API takes it. The backend checks the same things; this keeps a
 * bad rule from ever leaving the browser.
 */
export const corsRuleSchema = z
  .object({
    id: z.string().max(255, "A name can be at most 255 characters"),
    allowedOrigins: z.array(z.string()),
    allowedMethods: z.array(z.enum(CORS_METHODS)),
    allowedHeaders: z.array(z.string()),
    exposeHeaders: z.array(z.string()),
    maxAgeSeconds: z.number().nullable(),
  })
  .superRefine((r, ctx) => {
    const issue = (message: string) => ctx.addIssue({ code: "custom", message });
    if (r.allowedOrigins.length === 0) issue(NO_ORIGIN);
    if (r.allowedMethods.length === 0) issue(NO_METHOD);
    if (!r.allowedOrigins.every(isCorsOrigin)) issue(ORIGIN_MESSAGE);
    if (![...r.allowedHeaders, ...r.exposeHeaders].every(isHeaderName)) {
      issue(HEADER_MESSAGE);
    }
    if (r.maxAgeSeconds != null && !isMaxAge(r.maxAgeSeconds)) {
      issue(MAX_AGE_MESSAGE);
    }
  });

export const corsRulesSchema = z.array(corsRuleSchema).max(100);

/**
 * The Add / Edit rule form. Lists are one entry per line and the max age stays
 * text, so an empty box is "not set" rather than 0.
 */
export const corsFormSchema = z
  .object({
    origins: z.string(),
    methods: z.object({
      GET: z.boolean(),
      PUT: z.boolean(),
      POST: z.boolean(),
      DELETE: z.boolean(),
      HEAD: z.boolean(),
    }),
    allowedHeaders: z.string(),
    exposeHeaders: z.string(),
    maxAge: z.string().trim(),
  })
  .superRefine((v, ctx) => {
    const issue = (path: string[], message: string) =>
      ctx.addIssue({ code: "custom", path, message });
    const lines = (text: string) =>
      text.split("\n").map((l) => l.trim()).filter(Boolean);

    const origins = lines(v.origins);
    if (origins.length === 0) issue(["origins"], NO_ORIGIN);
    else if (!origins.every(isCorsOrigin)) issue(["origins"], ORIGIN_MESSAGE);

    if (!Object.values(v.methods).some(Boolean)) issue(["methods"], NO_METHOD);
    if (!lines(v.allowedHeaders).every(isHeaderName)) {
      issue(["allowedHeaders"], HEADER_MESSAGE);
    }
    if (!lines(v.exposeHeaders).every(isHeaderName)) {
      issue(["exposeHeaders"], HEADER_MESSAGE);
    }
    if (v.maxAge !== "" && !isMaxAge(Number(v.maxAge))) {
      issue(["maxAge"], MAX_AGE_MESSAGE);
    }
  });

export type CorsFormSchema = z.infer<typeof corsFormSchema>;
