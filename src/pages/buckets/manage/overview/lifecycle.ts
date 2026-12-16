import { readableBytes } from "@/lib/utils";
import { LifecycleRule } from "../../types";
import { BYTES_PER_MB, LifecycleFormSchema } from "../schema";

const days = (n: number) => `${n} day${n === 1 ? "" : "s"}`;

/** What a rule applies to: a prefix, a size range, or the whole bucket. */
export const describeScope = (rule: LifecycleRule): string => {
  const parts: string[] = [];
  if (rule.prefix) parts.push(`Names starting with ${rule.prefix}`);
  if (rule.sizeGreaterThan != null && rule.sizeLessThan != null) {
    parts.push(
      `Larger than ${readableBytes(rule.sizeGreaterThan)} and smaller than ${readableBytes(rule.sizeLessThan)}`
    );
  } else if (rule.sizeGreaterThan != null) {
    parts.push(`Larger than ${readableBytes(rule.sizeGreaterThan)}`);
  } else if (rule.sizeLessThan != null) {
    parts.push(`Smaller than ${readableBytes(rule.sizeLessThan)}`);
  }
  return parts.length ? parts.join(", ") : "Whole bucket";
};

/** The deletion half of a rule, or null when it only aborts uploads. */
export const describeExpiration = (rule: LifecycleRule): string | null => {
  if (rule.expirationDays != null) {
    return `Delete objects ${days(rule.expirationDays)} after upload`;
  }
  if (rule.expirationDate != null) {
    return `Delete objects on ${rule.expirationDate}`;
  }
  return null;
};

/** Everything a rule does, one line each. */
export const describeActions = (rule: LifecycleRule): string[] => {
  const lines: string[] = [];
  const expiration = describeExpiration(rule);
  if (expiration) lines.push(expiration);
  if (rule.abortUploadsAfterDays != null) {
    lines.push(
      `Abort unfinished uploads after ${days(rule.abortUploadsAfterDays)}`
    );
  }
  return lines;
};

/** The rules that will delete objects: enabled, with an expiration. */
export const deletingRules = (rules: LifecycleRule[]): LifecycleRule[] =>
  rules.filter((r) => r.enabled && describeExpiration(r) !== null);

const sameRule = (a: LifecycleRule, b: LifecycleRule) =>
  a.id === b.id &&
  a.enabled === b.enabled &&
  a.prefix === b.prefix &&
  a.sizeGreaterThan === b.sizeGreaterThan &&
  a.sizeLessThan === b.sizeLessThan &&
  a.expirationDays === b.expirationDays &&
  a.expirationDate === b.expirationDate &&
  a.abortUploadsAfterDays === b.abortUploadsAfterDays;

/**
 * The deleting rules in `next` that are not already saved exactly as they are:
 * added, edited or turned back on. Only these need confirming; removing or
 * disabling a rule, or editing one that never deletes, deletes nothing new.
 */
export const newDeletingRules = (
  next: LifecycleRule[],
  saved: LifecycleRule[]
): LifecycleRule[] =>
  deletingRules(next).filter((r) => !saved.some((s) => sameRule(r, s)));

export const emptyRule = (): LifecycleRule => ({
  id: "",
  enabled: true,
  prefix: "",
  sizeGreaterThan: null,
  sizeLessThan: null,
  expirationDays: 30,
  expirationDate: null,
  abortUploadsAfterDays: null,
});

const mb = (bytes: number | null) =>
  bytes == null ? "" : String(Number((bytes / BYTES_PER_MB).toFixed(6)));

export const ruleToForm = (rule: LifecycleRule): LifecycleFormSchema => ({
  id: rule.id,
  enabled: rule.enabled,
  prefix: rule.prefix,
  minSizeMB: mb(rule.sizeGreaterThan),
  maxSizeMB: mb(rule.sizeLessThan),
  expiration:
    rule.expirationDays != null
      ? "days"
      : rule.expirationDate != null
        ? "date"
        : "none",
  expirationDays: rule.expirationDays != null ? String(rule.expirationDays) : "30",
  expirationDate: rule.expirationDate ?? "",
  abort: rule.abortUploadsAfterDays != null,
  abortDays:
    rule.abortUploadsAfterDays != null ? String(rule.abortUploadsAfterDays) : "7",
});

/** The form's values as a rule. Call it only with values the schema accepted. */
export const formToRule = (v: LifecycleFormSchema): LifecycleRule => {
  const bytes = (text: string) =>
    text === "" ? null : Math.round(Number(text) * BYTES_PER_MB);
  return {
    id: v.id.trim(),
    enabled: v.enabled,
    prefix: v.prefix,
    sizeGreaterThan: bytes(v.minSizeMB),
    sizeLessThan: bytes(v.maxSizeMB),
    expirationDays: v.expiration === "days" ? Number(v.expirationDays) : null,
    expirationDate: v.expiration === "date" ? v.expirationDate : null,
    abortUploadsAfterDays: v.abort ? Number(v.abortDays) : null,
  };
};
