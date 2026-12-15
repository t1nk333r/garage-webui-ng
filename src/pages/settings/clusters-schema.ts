import { z } from "zod";

/**
 * One row of GET /admin/clusters. There is no token field of any kind: the
 * server never sends one back, sealed or not.
 */
export type ManagedCluster = {
  id: string;
  name: string;
  /** primary: garage.toml and the environment; file: CLUSTERS_FILE; settings: added here. */
  source: "primary" | "file" | "settings";
  editable: boolean;
  adminUrl: string;
  s3Url: string;
  s3Region: string;
  s3PublicUrl: string;
  webPublicUrl: string;
  /** Why a cluster added here is not loaded, such as a token that no longer opens. */
  problem?: string;
  createdAt?: string;
  updatedAt?: string;
  updatedBy?: string;
};

/** POST /admin/clusters/test, mirroring utils.ProbeResult. */
export type ProbeResult = {
  admin: "ok" | "unreachable" | "token_refused" | "error";
  adminStatus?: number;
  s3: "ok" | "unreachable";
  garageVersion?: string;
  health?: string;
  connectedNodes?: number;
  knownNodes?: number;
};

export const probeOk = (p?: ProbeResult) => p?.admin === "ok" && p?.s3 === "ok";

/** Mirrors utils.clusterIDPattern. */
export const clusterIdPattern = /^[a-z0-9][a-z0-9-]{0,31}$/;

/** A cluster ID made from a name: "Qassim (TrueNAS)" becomes "qassim-truenas". */
export const slugify = (name: string) =>
  name
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 32)
    .replace(/-+$/, "");

/**
 * Characters a Garage admin token does not contain. Tokens are base64 or hex;
 * anything else, typically a shell prompt's "#" or "%" copied along with it,
 * means the paste picked up something extra.
 */
export const strayTokenCharacters = (token: string) => {
  const stray = token.trim().replace(/[A-Za-z0-9+/=_-]/g, "");
  return [...new Set(stray)];
};

const url = (label: string) =>
  z
    .string()
    .trim()
    .min(1, `${label} is required`)
    .regex(/^https?:\/\/[^/\s]+/, `${label} must start with http:// or https://`);

const optionalUrl = (label: string) =>
  z
    .string()
    .trim()
    .refine((v) => v === "" || /^https?:\/\/[^/\s]+/.test(v), `${label} must start with http:// or https://`);

/**
 * The add and edit form. The server checks everything again; this only spares
 * a round trip. adminToken is required when adding, and optional when editing
 * (empty keeps the stored one), which the tab enforces.
 */
export const clusterFormSchema = z.object({
  name: z.string().trim().min(1, "Name is required").max(64, "64 characters at most"),
  id: z
    .string()
    .trim()
    .regex(clusterIdPattern, "Lower-case letters, digits and dashes, up to 32")
    .refine((v) => v !== "default", "default is the primary cluster's ID"),
  adminUrl: url("Admin API URL"),
  adminToken: z.string(),
  s3Url: url("S3 API URL"),
  s3Region: z.string().trim(),
  s3PublicUrl: optionalUrl("Public S3 URL"),
  webPublicUrl: z.string().trim(),
});

export type ClusterForm = z.infer<typeof clusterFormSchema>;

/**
 * Suggests the S3 URL from the admin URL: the same host on Garage's default
 * S3 port. Returns "" when the admin URL is not a URL yet.
 */
export const suggestS3Url = (adminUrl: string) => {
  try {
    const u = new URL(adminUrl.trim());
    if (u.protocol !== "http:" && u.protocol !== "https:") return "";
    // hostname keeps an IPv6 address's brackets.
    return `${u.protocol}//${u.hostname}:3900`;
  } catch {
    return "";
  }
};

/** What a failed check means, in words an operator can act on. */
export const describeProbe = (p: ProbeResult) => {
  const lines: { ok: boolean; text: string }[] = [];
  switch (p.admin) {
    case "ok":
      lines.push({
        ok: true,
        text:
          "Admin API accepted the token" +
          (p.garageVersion ? ` (Garage ${p.garageVersion}` : "") +
          (p.garageVersion && p.knownNodes ? `, ${p.connectedNodes}/${p.knownNodes} nodes` : "") +
          (p.garageVersion ? ")" : ""),
      });
      break;
    case "token_refused":
      lines.push({
        ok: false,
        text: `Admin API refused the token (HTTP ${p.adminStatus}). Copy admin_token from that cluster's garage.toml again.`,
      });
      break;
    case "unreachable":
      lines.push({
        ok: false,
        text: "Admin API did not answer. Check the URL, and that port 3903 is reachable from this server.",
      });
      break;
    default:
      lines.push({ ok: false, text: `Admin API answered HTTP ${p.adminStatus}. Is this the admin port?` });
  }
  lines.push(
    p.s3 === "ok"
      ? { ok: true, text: "S3 API answered" }
      : { ok: false, text: "S3 API did not answer. Check the URL, and that port 3900 is reachable from this server." }
  );
  return lines;
};
