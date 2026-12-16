//

export type Key = {
  id: string;
  name: string;
};

/** GetKeyInfo / CreateKey / ImportKey; the secret only with showSecretKey. */
export type KeyInfo = {
  accessKeyId: string;
  name: string;
  secretAccessKey?: string | null;
};
