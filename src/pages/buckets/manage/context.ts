import { createContext, useContext } from "react";
import { Bucket } from "../types";

export const BucketContext = createContext<{
  bucket: Bucket;
  refetch: () => void;
  /**
   * The bucket's global alias, or "" when it has none. Everything that is
   * served as a website (website URLs, public access, directory listings)
   * needs a global alias and must use this, so it disappears with no alias.
   */
  bucketName: string;
  /**
   * What to put in the {bucket} segment of a data-plane route (browse, search,
   * share, multipart): the global alias, or the bucket's id when it has none.
   */
  browseName: string;
} | null>(null);

export const useBucketContext = () => {
  const bucket = useContext(BucketContext);
  if (!bucket) {
    throw new Error(
      "BucketContext must be used within a BucketContextProvider"
    );
  }

  return bucket;
};
