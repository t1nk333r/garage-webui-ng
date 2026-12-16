import { Bucket } from "./types";

type Named = Pick<Bucket, "id" | "globalAliases" | "localAliases">;

/** Every alias of a bucket, global ones first. */
export const bucketAliases = (bucket: Named): string[] => [
  ...(bucket.globalAliases || []),
  ...(bucket.localAliases?.map((l) => l.alias) || []),
];

/**
 * The name to show for a bucket: its first alias, or a shortened id for a
 * bucket that has none. Such a bucket can still be browsed, by its id (see
 * `browseName` in manage/context.ts).
 */
export const bucketDisplayName = (bucket: Named): string =>
  bucketAliases(bucket)[0] ?? `${bucket.id.slice(0, 12)}…`;
