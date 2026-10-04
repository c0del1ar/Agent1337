import { describe, expect, it } from "vitest";
import {
  SLASH_COMMANDS,
  completeSlash,
  expandSlash,
  filterSlash,
  isSlashToken,
  parseSlash,
} from "../lib/slashCommands";

describe("parseSlash", () => {
  it("memisahkan nama dan argumen", () => {
    expect(parseSlash("/scan 10.0.0.0/24")).toEqual({ name: "scan", arg: "10.0.0.0/24" });
    expect(parseSlash("  /MODE  full ")).toEqual({ name: "mode", arg: "full" });
  });

  it("menolak input yang bukan perintah", () => {
    expect(parseSlash("scan 10.0.0.0")).toBeNull();
    expect(parseSlash("/")).toBeNull();
    expect(parseSlash("/1bad")).toBeNull();
    expect(parseSlash("/sc an")).toEqual({ name: "sc", arg: "an" });
    expect(parseSlash("/line\nbreak")).toBeNull();
  });
});

describe("filterSlash", () => {
  it("cocokkan prefix", () => {
    expect(filterSlash("/s").map((c) => c.name)).toEqual(["scan"]);
    expect(filterSlash("/").length).toBe(SLASH_COMMANDS.length);
    expect(filterSlash("/zzz")).toEqual([]);
  });
});

describe("isSlashToken", () => {
  it("hanya true selama belum ada argumen", () => {
    expect(isSlashToken("/sc")).toBe(true);
    expect(isSlashToken("/scan 10.0.0.0/24")).toBe(false);
    expect(isSlashToken("halo")).toBe(false);
  });
});

describe("completeSlash", () => {
  it("buka spasi hanya untuk perintah berargumen", () => {
    const scan = SLASH_COMMANDS.find((c) => c.name === "scan")!;
    const cancel = SLASH_COMMANDS.find((c) => c.name === "cancel")!;
    expect(completeSlash(scan)).toBe("/scan ");
    expect(completeSlash(cancel)).toBe("/cancel");
  });
});

describe("expandSlash", () => {
  it("/scan membangun prompt bertahap dan memvalidasi target", () => {
    const ok = expandSlash("scan", "10.0.0.0/24");
    expect(ok.kind).toBe("message");
    if (ok.kind === "message") {
      expect(ok.text).toContain("10.0.0.0/24");
      expect(ok.text).toContain("discover_hosts");
      expect(ok.text).toContain("port_scan");
    }
    expect(expandSlash("scan", "").kind).toBe("error");
    expect(expandSlash("scan", "jurnal").kind).toBe("error");
  });

  it("/cancel jadi aksi lokal, bukan pesan ke model", () => {
    expect(expandSlash("cancel", "")).toEqual({ kind: "stop" });
  });

  it("/report meminta ringkasan temuan tanpa mengarang", () => {
    const r = expandSlash("report", "");
    expect(r.kind).toBe("message");
    if (r.kind === "message") expect(r.text).toContain("Jangan mengarang");
  });

  it("/mode memvalidasi nama mode", () => {
    expect(expandSlash("mode", "full")).toEqual({ kind: "mode", mode: "full" });
    expect(expandSlash("mode", "yolo").kind).toBe("error");
    expect(expandSlash("mode", "").kind).toBe("error");
  });

  it("/help mendaftar semua perintah", () => {
    const h = expandSlash("help", "");
    expect(h.kind).toBe("message");
    if (h.kind === "message") {
      for (const c of SLASH_COMMANDS) expect(h.text).toContain("/" + c.name);
    }
  });

  it("perintah tak dikenal ditolak, bukan dikirim apa adanya", () => {
    const u = expandSlash("wat", "1.2.3.4");
    expect(u.kind).toBe("error");
    if (u.kind === "error") expect(u.text).toContain("/help");
  });
});
