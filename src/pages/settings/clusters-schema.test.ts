import { describe, expect, it } from "vitest";
import { describeProbe, probeOk, slugify, strayTokenCharacters, suggestS3Url } from "./clusters-schema";

describe("cluster form helpers", () => {
  it("makes an ID from a name", () => {
    expect(slugify("Qassim (TrueNAS)")).toBe("qassim-truenas");
    expect(slugify("  Off-site #2 ")).toBe("off-site-2");
    expect(slugify("Ünïcode Ørbit")).toBe("unicode-rbit");
    expect(slugify("a".repeat(40))).toHaveLength(32);
  });

  it("spots what a shell prompt adds to a pasted token", () => {
    expect(strayTokenCharacters("Zm9vYmFy+/=")).toEqual([]);
    expect(strayTokenCharacters("  abc123==\n")).toEqual([]);
    expect(strayTokenCharacters("abc123==#")).toEqual(["#"]);
    expect(strayTokenCharacters("abc 123%%")).toEqual([" ", "%"]);
  });

  it("suggests the S3 URL on the admin host", () => {
    expect(suggestS3Url("http://10.10.10.9:3903")).toBe("http://10.10.10.9:3900");
    expect(suggestS3Url("https://garage.example.com:3903/")).toBe("https://garage.example.com:3900");
    expect(suggestS3Url("http://[fd00::9]:3903")).toBe("http://[fd00::9]:3900");
    expect(suggestS3Url("10.10.10.9:3903")).toBe("");
    expect(suggestS3Url("")).toBe("");
  });

  it("explains each probe outcome", () => {
    const ok = { admin: "ok", s3: "ok", garageVersion: "v2.6.0", knownNodes: 1, connectedNodes: 1 } as const;
    expect(probeOk(ok)).toBe(true);
    expect(describeProbe(ok)[0].text).toBe("Admin API accepted the token (Garage v2.6.0, 1/1 nodes)");

    const refused = describeProbe({ admin: "token_refused", adminStatus: 403, s3: "ok" });
    expect(refused[0]).toEqual({ ok: false, text: expect.stringContaining("refused the token (HTTP 403)") });
    expect(probeOk({ admin: "token_refused", s3: "ok" })).toBe(false);

    expect(describeProbe({ admin: "unreachable", s3: "unreachable" }).map((l) => l.text).join(" ")).toMatch(
      /port 3903.*port 3900/
    );
  });
});
