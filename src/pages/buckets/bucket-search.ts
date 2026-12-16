/** Sorts buckets by their first global alias; an unnamed bucket sorts first. */
export const compareByFirstAlias = (
  a: { aliases: string[] },
  b: { aliases: string[] }
) => (a.aliases[0] ?? "").localeCompare(b.aliases[0] ?? "");

/** Whether a bucket's ID or any of its aliases contains the query, ignoring case. */
export const matchesBucketSearch = (
  bucket: { id: string; aliases: string[] },
  query: string
) => {
  const q = query.toLowerCase();
  return (
    bucket.id.toLowerCase().includes(q) ||
    bucket.aliases.some((alias) => alias.toLowerCase().includes(q))
  );
};
