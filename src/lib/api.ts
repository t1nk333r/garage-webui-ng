import * as utils from "@/lib/utils";
import clusterStore from "@/stores/cluster-store";
import { BASE_PATH } from "./consts";

type FetchOptions = Omit<RequestInit, "headers" | "body"> & {
  params?: Record<string, unknown>;
  headers?: Record<string, string>;
  /** A FormData or string goes as is; anything else is sent as JSON. */
  body?: unknown;
};

export const API_URL = BASE_PATH + "/api";

/**
 * Paths about this web UI itself rather than a Garage cluster: the session,
 * first-run setup, accounts, the cluster list and self-update. They are never
 * sent to a cluster, so a stored cluster that no longer exists cannot lock the
 * browser out of signing in.
 */
const GLOBAL_PATHS = ["/auth", "/setup", "/admin", "/clusters", "/update", "/update-check"];

const isGlobalPath = (path: string) =>
  GLOBAL_PATHS.some(
    (p) => path === p || path.startsWith(p + "/") || path.startsWith(p + "?")
  );

/**
 * Prefixes an API path with the selected cluster (/c/<id>), which the backend
 * strips before routing (backend/middleware/cluster.go). The primary cluster
 * takes no prefix.
 */
export const clusterPath = (path: string) => {
  const id = clusterStore.getState().id;
  if (!id || isGlobalPath(path)) return path;
  return `/c/${encodeURIComponent(id)}${path}`;
};

/**
 * Percent-encodes an object key for use in a `/browse/...` path.
 *
 * Each path segment is encoded individually so that `/` separators — which
 * delimit S3 "directories" — stay literal, while `?`, `#`, `%`, spaces, and
 * other structural characters inside a segment are escaped.
 *
 * The Go backend's counterpart is `browseObjectURL` in
 * `backend/router/browse.go`. `encodeURIComponent` and Go's `url.PathEscape`
 * are not byte-identical (they differ on `!'()*`), but both round-trip
 * correctly through the server's `r.PathValue`, which is the only property
 * that matters — do not try to make the two byte-identical.
 */
export const encodeObjectPath = (key: string) =>
  key
    .split("/")
    .map((segment) => encodeURIComponent(segment))
    .join("/");

/**
 * Reads a cookie by name. Only used for the CSRF token, which is hex and so
 * needs no decoding.
 */
const readCookie = (name: string) =>
  document.cookie
    .split("; ")
    .find((c) => c.startsWith(name + "="))
    ?.split("=")[1];

/**
 * Name of the double-submit CSRF cookie/header pair. The server issues the
 * cookie (deliberately not HttpOnly) on any read and requires the header on
 * every write except `POST /auth/login` and `POST /setup`.
 *
 * Kept in sync with `backend/middleware/csrf.go`.
 */
const CSRF_COOKIE_NAME = "csrf_token";
const CSRF_HEADER_NAME = "X-CSRF-Token";

/**
 * Root-relative URL for an API path on the selected cluster, for links the
 * browser follows itself (opening, viewing and downloading objects), which
 * cannot go through `api.fetch`.
 */
export const apiPath = (path: string) => API_URL + clusterPath(path);

/**
 * Absolute URL for an API path, honoring BASE_PATH and the selected cluster —
 * the same resolution `api.fetch` performs. Exported for the upload
 * transport, which has to use XMLHttpRequest (fetch cannot report upload
 * progress) and therefore cannot go through `api.fetch`.
 */
export const apiUrl = (path: string) =>
  new URL(apiPath(path), window.location.origin).toString();

/**
 * The CSRF header pair every write must carry. `middleware.CSRF` exempts only
 * `POST /auth/login` and `POST /setup`; anything else without this is 403.
 */
export const csrfHeader = (): Record<string, string> => ({
  [CSRF_HEADER_NAME]: readCookie(CSRF_COOKIE_NAME) ?? "",
});

export class APIError extends Error {
  status!: number;

  constructor(message: string, status: number = 400) {
    super(message);
    this.name = "APIError";
    this.status = status;
  }
}

const api = {
  async fetch<T = unknown>(url: string, options?: Partial<FetchOptions>) {
    // Sent on every request, reads included: it is harmless where the server
    // does not check it, and attaching it in one place means no caller can
    // forget it on a write.
    const headers: Record<string, string> = { ...csrfHeader() };
    const _url = new URL(apiPath(url), window.location.origin);

    if (options?.params) {
      Object.entries(options.params).forEach(([key, value]) => {
        _url.searchParams.set(key, String(value));
      });
    }

    const { body: rawBody, ...init } = options ?? {};
    let body: BodyInit | null | undefined;
    if (
      typeof rawBody === "object" &&
      rawBody !== null &&
      !(rawBody instanceof FormData)
    ) {
      body = JSON.stringify(rawBody);
      headers["Content-Type"] = "application/json";
    } else {
      body = rawBody as BodyInit | null | undefined;
    }

    const res = await fetch(_url, {
      ...init,
      body,
      credentials: "include",
      headers: { ...headers, ...(options?.headers || {}) },
    });

    const isJson = res.headers
      .get("Content-Type")
      ?.includes("application/json");
    const data = isJson ? await res.json() : await res.text();

    if (res.status === 401 && !url.startsWith("/auth")) {
      window.location.href = utils.url("/auth/login");
      throw new APIError("unauthorized", res.status);
    }

    if (!res.ok) {
      const message = isJson
        ? data?.message
        : typeof data === "string"
        ? data
        : res.statusText;
      throw new APIError(message, res.status);
    }

    return data as unknown as T;
  },

  async get<T = unknown>(url: string, options?: Partial<FetchOptions>) {
    return this.fetch<T>(url, {
      ...options,
      method: "GET",
    });
  },

  async post<T = unknown>(url: string, options?: Partial<FetchOptions>) {
    return this.fetch<T>(url, {
      ...options,
      method: "POST",
    });
  },

  async put<T = unknown>(url: string, options?: Partial<FetchOptions>) {
    return this.fetch<T>(url, {
      ...options,
      method: "PUT",
    });
  },

  async delete<T = unknown>(url: string, options?: Partial<FetchOptions>) {
    return this.fetch<T>(url, {
      ...options,
      method: "DELETE",
    });
  },
};

export default api;
