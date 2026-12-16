import { CORS_METHODS, CorsMethod, CorsRule } from "../../types";
import { CorsFormSchema } from "../schema";

const lines = (text: string) =>
  text
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);

export const emptyCorsRule = (): CorsRule => ({
  id: "",
  allowedOrigins: [],
  allowedMethods: ["GET"],
  allowedHeaders: ["*"],
  exposeHeaders: ["ETag"],
  maxAgeSeconds: null,
});

const methodFlags = (methods: CorsMethod[]): CorsFormSchema["methods"] => ({
  GET: methods.includes("GET"),
  PUT: methods.includes("PUT"),
  POST: methods.includes("POST"),
  DELETE: methods.includes("DELETE"),
  HEAD: methods.includes("HEAD"),
});

export const corsRuleToForm = (rule: CorsRule): CorsFormSchema => ({
  origins: rule.allowedOrigins.join("\n"),
  methods: methodFlags(rule.allowedMethods),
  allowedHeaders: rule.allowedHeaders.join("\n"),
  exposeHeaders: rule.exposeHeaders.join("\n"),
  maxAge: rule.maxAgeSeconds != null ? String(rule.maxAgeSeconds) : "",
});

/**
 * The form's values as a rule, keeping the name of the rule being edited. Call
 * it only with values the schema accepted.
 */
export const corsFormToRule = (v: CorsFormSchema, id: string): CorsRule => ({
  id,
  allowedOrigins: lines(v.origins),
  allowedMethods: CORS_METHODS.filter((m) => v.methods[m]),
  allowedHeaders: lines(v.allowedHeaders),
  exposeHeaders: lines(v.exposeHeaders),
  maxAgeSeconds: v.maxAge === "" ? null : Number(v.maxAge),
});

/** Shortcuts that fill the form. They never save anything. */
export type CorsPreset = {
  name: string;
  /** Null keeps the origins already typed. */
  origins: string | null;
  methods: CorsMethod[];
  allowedHeaders: string;
  exposeHeaders: string;
  maxAge: string;
};

export const CORS_PRESETS: CorsPreset[] = [
  {
    name: "Browser uploads",
    origins: null,
    methods: ["GET", "PUT", "POST", "HEAD"],
    allowedHeaders: "*",
    exposeHeaders: "ETag",
    maxAge: "3600",
  },
  {
    name: "Read from any site",
    origins: "*",
    methods: ["GET", "HEAD"],
    allowedHeaders: "*",
    exposeHeaders: "",
    maxAge: "86400",
  },
];

/** Methods that change the bucket when sent from a page. */
const WRITE_METHODS: CorsMethod[] = ["PUT", "POST", "DELETE"];

/** Whether any website could send a write: origin `*` with PUT, POST or DELETE. */
export const allowsAnySiteToWrite = (
  origins: string[],
  methods: CorsMethod[]
): boolean =>
  origins.includes("*") && methods.some((m) => WRITE_METHODS.includes(m));

/** The allowed-origins text, split into entries. */
export const originsOf = (text: string) => lines(text);
