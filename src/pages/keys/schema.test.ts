import { describe, expect, it } from "vitest";
import { dayjs } from "@/lib/utils";
import { editKeyDefaults, editKeySchema, toUpdateKeyBody } from "./schema";
import { KeyInfo } from "./types";

const key: KeyInfo = {
  accessKeyId: "GK1",
  name: "backup",
  expiration: null,
  permissions: { createBucket: false },
};

describe("toUpdateKeyBody", () => {
  it("returns null when nothing changed", () => {
    expect(toUpdateKeyBody(key, editKeyDefaults(key))).toBeNull();
  });

  it("sends only the changed name", () => {
    const values = { ...editKeyDefaults(key), name: "backup-2" };
    expect(toUpdateKeyBody(key, values)).toEqual({ name: "backup-2" });
  });

  it("allows or denies bucket creation", () => {
    const allow = { ...editKeyDefaults(key), createBucket: true };
    expect(toUpdateKeyBody(key, allow)).toEqual({ allow: { createBucket: true } });
    const owner = { ...key, permissions: { createBucket: true } };
    const deny = { ...editKeyDefaults(owner), createBucket: false };
    expect(toUpdateKeyBody(owner, deny)).toEqual({ deny: { createBucket: true } });
  });

  it("sets an expiry as an absolute time", () => {
    const values = {
      ...editKeyDefaults(key),
      neverExpires: false,
      expiration: "2027-01-31T18:30",
    };
    expect(toUpdateKeyBody(key, values)).toEqual({
      expiration: dayjs("2027-01-31T18:30").toISOString(),
    });
  });

  it("clears an expiry with neverExpires", () => {
    const expiring = { ...key, expiration: "2027-01-31T15:30:00Z" };
    const values = { ...editKeyDefaults(expiring), neverExpires: true };
    expect(toUpdateKeyBody(expiring, values)).toEqual({ neverExpires: true });
  });

  it("leaves an unchanged expiry alone", () => {
    const expiring = { ...key, expiration: "2027-01-31T15:30:00Z" };
    const values = { ...editKeyDefaults(expiring), name: "renamed" };
    expect(toUpdateKeyBody(expiring, values)).toEqual({ name: "renamed" });
  });
});

describe("editKeySchema", () => {
  it("keeps an existing name the create form would refuse", () => {
    const schema = editKeySchema("old key");
    const values = { ...editKeyDefaults({ ...key, name: "old key" }) };
    expect(schema.safeParse(values).success).toBe(true);
  });

  it("applies the name rule to a new name", () => {
    const schema = editKeySchema("backup");
    const result = schema.safeParse({ ...editKeyDefaults(key), name: "new name" });
    expect(result.success).toBe(false);
  });

  it("requires a time when the key expires", () => {
    const schema = editKeySchema("backup");
    const result = schema.safeParse({
      ...editKeyDefaults(key),
      neverExpires: false,
      expiration: "",
    });
    expect(result.success).toBe(false);
  });
});
