import { z } from "zod";
import { dayjs } from "@/lib/utils";
import { KeyInfo, UpdateKeyBody } from "./types";

const KEY_NAME = /^[a-zA-Z0-9_-]+$/;
const KEY_NAME_MESSAGE = "Use only letters, digits, hyphens and underscores";

export const createKeySchema = z
  .object({
    name: z
      .string()
      .min(1, "Key name is required")
      .regex(KEY_NAME, KEY_NAME_MESSAGE),
    isImport: z.boolean().nullish(),
    accessKeyId: z.string().nullish(),
    secretAccessKey: z.string().nullish(),
  })
  .refine(
    (v) => !v.isImport || (v.accessKeyId != null && v.accessKeyId.length > 0),
    { message: "Access key ID is required", path: ["accessKeyId"] }
  )
  .refine(
    (v) =>
      !v.isImport ||
      (v.secretAccessKey != null && v.secretAccessKey.length > 0),
    { message: "Secret access key is required", path: ["secretAccessKey"] }
  );

export type CreateKeySchema = z.infer<typeof createKeySchema>;

/**
 * The edit form. A key made outside this UI may have a name the create form
 * would refuse, so the name rule applies only when the name is changed:
 * renaming is never forced just to change the expiry or permission.
 */
export const editKeySchema = (currentName: string) =>
  z
    .object({
      name: z.string().trim().min(1, "Key name is required"),
      neverExpires: z.boolean(),
      /** A datetime-local value, "YYYY-MM-DDTHH:mm", in the browser's zone. */
      expiration: z.string(),
      createBucket: z.boolean(),
    })
    .refine((v) => v.name === currentName || KEY_NAME.test(v.name), {
      message: KEY_NAME_MESSAGE,
      path: ["name"],
    })
    .refine((v) => v.neverExpires || dayjs(v.expiration).isValid(), {
      message: "Pick a date and time",
      path: ["expiration"],
    });

export type EditKeySchema = z.infer<ReturnType<typeof editKeySchema>>;

const LOCAL_FORMAT = "YYYY-MM-DDTHH:mm";

/** The form's starting values for a key. */
export const editKeyDefaults = (key: KeyInfo): EditKeySchema => ({
  name: key.name,
  neverExpires: !key.expiration,
  expiration: key.expiration ? dayjs(key.expiration).format(LOCAL_FORMAT) : "",
  createBucket: !!key.permissions?.createBucket,
});

/**
 * The UpdateKey body for what the form changed, or null when nothing did.
 * Only changed fields are sent, so a save cannot undo a change someone else
 * made to another field in the meantime.
 */
export const toUpdateKeyBody = (
  key: KeyInfo,
  values: EditKeySchema
): UpdateKeyBody | null => {
  const before = editKeyDefaults(key);
  const body: UpdateKeyBody = {};

  if (values.name !== before.name) body.name = values.name;

  if (values.createBucket !== before.createBucket) {
    if (values.createBucket) body.allow = { createBucket: true };
    else body.deny = { createBucket: true };
  }

  if (values.neverExpires) {
    if (!before.neverExpires) body.neverExpires = true;
  } else if (before.neverExpires || values.expiration !== before.expiration) {
    body.expiration = dayjs(values.expiration).toISOString();
  }

  return Object.keys(body).length ? body : null;
};
