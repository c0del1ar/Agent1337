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
  it("splits name and argument", () => {
    expect(parseSlash("/scan 10.0.0.0/24")).toEqual({ name: "scan", arg: "10.0.0.0/24" });
    expect(parseSlash("  /MODE  full ")).toEqual({ name: "mode", arg: "full" });
  });

  it("rejects input that is not a command", () => {
    expect(parseSlash("scan 10.0.0.0")).toBeNull();
    expect(parseSlash("/")).toBeNull();
    expect(parseSlash("/1bad")).toBeNull();
    expect(parseSlash("/sc an")).toEqual({ name: "sc", arg: "an" });
    expect(parseSlash("/line\nbreak")).toBeNull();
  });
});

describe("filterSlash", () => {
  it("matches by prefix", () => {
    expect(filterSlash("/s").map((c) => c.name)).toEqual(["scan"]);
    expect(filterSlash("/").length).toBe(SLASH_COMMANDS.length);
    expect(filterSlash("/zzz")).toEqual([]);
  });
});

describe("isSlashToken", () => {
  it("is true only while there is no argument yet", () => {
    expect(isSlashToken("/sc")).toBe(true);
    expect(isSlashToken("/scan 10.0.0.0/24")).toBe(false);
    expect(isSlashToken("halo")).toBe(false);
  });
});

describe("completeSlash", () => {
  it("opens a space only for commands that take arguments", () => {
    const scan = SLASH_COMMANDS.find((c) => c.name === "scan")!;
    const cancel = SLASH_COMMANDS.find((c) => c.name === "cancel")!;
    expect(completeSlash(scan)).toBe("/scan ");
    expect(completeSlash(cancel)).toBe("/cancel");
  });
});

describe("expandSlash", () => {
  it("/scan builds a staged prompt and validates targets", () => {
    const ok = expandSlash("scan", "10.0.0.0/24");
    expect(ok.kind).toBe("message");
    if (ok.kind === "message") {
      expect(ok.text).toContain("10.0.0.0/24");
      expect(ok.text).toContain("discover_hosts");
      expect(ok.text).toContain("port_scan");
    }
    expect(expandSlash("scan", "").kind).toBe("error");
    expect(expandSlash("scan", "journal").kind).toBe("error");
  });

  it("/scan @file references an attached target list", () => {
    const ok = expandSlash("scan", "@targets.txt");
    expect(ok.kind).toBe("message");
    if (ok.kind === "message") {
      expect(ok.text).toContain("targets.txt");
      expect(ok.text).toContain("hostlist");
      expect(ok.text).toContain("discover_hosts");
    }
    // "@" with nothing after it is an error, not a scan.
    expect(expandSlash("scan", "@").kind).toBe("error");
  });

  it("/cancel is a local action, not a message to the model", () => {
    expect(expandSlash("cancel", "")).toEqual({ kind: "stop" });
  });

  it("/report asks for a findings summary without inventing", () => {
    const r = expandSlash("report", "");
    expect(r.kind).toBe("message");
    if (r.kind === "message") expect(r.text).toContain("Do not invent");
  });

  it("/mode validates the mode name", () => {
    expect(expandSlash("mode", "full")).toEqual({ kind: "mode", mode: "full" });
    expect(expandSlash("mode", "yolo").kind).toBe("error");
    expect(expandSlash("mode", "").kind).toBe("error");
  });

  it("/help lists every command", () => {
    const h = expandSlash("help", "");
    expect(h.kind).toBe("message");
    if (h.kind === "message") {
      for (const c of SLASH_COMMANDS) expect(h.text).toContain("/" + c.name);
    }
  });

  it("unknown commands are rejected, not sent verbatim", () => {
    const u = expandSlash("wat", "1.2.3.4");
    expect(u.kind).toBe("error");
    if (u.kind === "error") expect(u.text).toContain("/help");
  });
});
