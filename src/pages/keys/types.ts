//

/** One row of ListKeys. */
export type Key = {
  id: string;
  name: string;
  /** RFC 3339; absent on keys created by Garage versions that did not record it. */
  created?: string | null;
  /** RFC 3339, or null for a key that never expires. */
  expiration?: string | null;
  expired?: boolean;
};

/** A bucket the key can reach, as GetKeyInfo lists it. */
export type KeyBucket = {
  id: string;
  globalAliases: string[];
  localAliases: string[];
  permissions: { read?: boolean; write?: boolean; owner?: boolean };
};

/** GetKeyInfo / CreateKey / ImportKey / UpdateKey; the secret only with showSecretKey. */
export type KeyInfo = {
  accessKeyId: string;
  name: string;
  secretAccessKey?: string | null;
  created?: string | null;
  expiration?: string | null;
  expired?: boolean;
  permissions?: { createBucket?: boolean };
  buckets?: KeyBucket[];
};

/** The UpdateKey body. Every field is optional; an absent one is left as is. */
export type UpdateKeyBody = {
  name?: string;
  allow?: { createBucket: true };
  deny?: { createBucket: true };
  expiration?: string;
  neverExpires?: true;
};
