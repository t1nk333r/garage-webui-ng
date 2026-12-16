//

export type GetBucketRes = Bucket[];

export type Bucket = {
  id: string;
  globalAliases: string[];
  localAliases: LocalAlias[];
  websiteAccess: boolean;
  websiteConfig?: WebsiteConfig | null;
  keys: Key[];
  objects: number;
  bytes: number;
  unfinishedUploads: number;
  unfinishedMultipartUploads: number;
  unfinishedMultipartUploadParts: number;
  unfinishedMultipartUploadBytes: number;
  quotas: Quotas;
  /** RFC 3339 creation time, from ListBuckets; treat empty or absent as unknown. */
  created?: string;
};

export type LocalAlias = {
  accessKeyId: string;
  alias: string;
};

export type Key = {
  accessKeyId: string;
  name: string;
  permissions: Permissions;
  bucketLocalAliases: string[];
};

export type Permissions = {
  read: boolean;
  write: boolean;
  owner: boolean;
};

export type WebsiteConfig = {
  indexDocument: string;
  errorDocument: string;
};

export type Quotas = {
  maxSize: number | null;
  maxObjects: number | null;
};

/** GET /listing/{bucket}: generated directory-listing pages for a website bucket. */
export type DirectoryListingStatus = {
  /** The bucket's root index document exists and was written by this tool. */
  enabled: boolean;
  /** The root index document exists but someone else wrote it. */
  conflict: boolean;
  websiteAccess: boolean;
  indexDocument: string;
  /** False when listing cannot be checked at all; `reason` says why. */
  available: boolean;
  reason?: string;
  /** A refresh is queued or running. */
  pending: boolean;
  lastSync: DirectoryListingSync | null;
  /** Web UI theme the pages use; "" is the built-in light/dark palette. */
  theme: string;
};

/**
 * Colors for the generated pages, taken from one of the web UI's themes:
 * daisyUI's resolved variables b1, b2, b3 (base surfaces), bc (base content)
 * and p (primary), each an OKLCH triple "L% C H". An empty name is the
 * built-in palette and carries no colors.
 */
export type DirectoryListingTheme = {
  name: string;
  scheme?: "light" | "dark";
  colors?: Record<string, string>;
};

export type DirectoryListingSync = {
  at: string;
  folders: number;
  objects: number;
  written: number;
  unchanged: number;
  deleted: number;
  userPages: number;
  unlisted: number;
  partial: boolean;
  error?: string;
};

/**
 * One lifecycle rule, as GET/PUT /lifecycle/{bucket} carry it. A rule with no
 * prefix and no sizes covers the whole bucket. At least one action is set, and
 * the two expirations never both.
 */
export type LifecycleRule = {
  /** The rule's name. Empty on a new rule: the server names it. */
  id: string;
  enabled: boolean;
  prefix: string;
  /** Bytes; matches objects strictly larger than this. */
  sizeGreaterThan: number | null;
  /** Bytes; matches objects strictly smaller than this. */
  sizeLessThan: number | null;
  /** Delete objects this many days after upload. */
  expirationDays: number | null;
  /** Delete objects on this day, "YYYY-MM-DD" (midnight UTC). */
  expirationDate: string | null;
  /** Abort unfinished multipart uploads this many days after they started. */
  abortUploadsAfterDays: number | null;
};

/** GET /lifecycle/{bucket}. Always 200; `available` is false with a `reason`. */
export type LifecycleStatus = {
  available: boolean;
  reason?: string;
  rules: LifecycleRule[];
};

/** The methods a CORS rule can allow from this UI. */
export const CORS_METHODS = ["GET", "PUT", "POST", "DELETE", "HEAD"] as const;
export type CorsMethod = (typeof CORS_METHODS)[number];

/**
 * One CORS rule, as GET/PUT /cors/{bucket} carry it. Origins and headers may
 * hold `*` wildcards.
 */
export type CorsRule = {
  /** The rule's name. Empty on a new rule: the server names it. */
  id: string;
  allowedOrigins: string[];
  allowedMethods: CorsMethod[];
  allowedHeaders: string[];
  exposeHeaders: string[];
  /** How long a browser may cache a preflight answer; null leaves it unset. */
  maxAgeSeconds: number | null;
};

/** GET /cors/{bucket}. Always 200; `available` is false with a `reason`. */
export type CorsStatus = {
  available: boolean;
  reason?: string;
  rules: CorsRule[];
};
