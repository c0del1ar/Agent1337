import { describe, it, expect } from "vitest";
import {
  buildInvocation,
  invocationPreview,
  invocationTokens,
} from "../lib/toolInvocation";

describe("buildInvocation — CLI form of tool arguments", () => {
  it("renders a tool with no arguments as just the program name", () => {
    expect(buildInvocation("tool_list").plain).toBe("tool_list");
    expect(buildInvocation("tool_list", {}).plain).toBe("tool_list");
    expect(buildInvocation("tool_list", {}).entries).toEqual([]);
  });

  it("maps snake_case and camelCase keys to kebab-case flags", () => {
    expect(buildInvocation("x", { timeout_ms: 10000 }).plain).toBe("x --timeout-ms 10000");
    expect(buildInvocation("x", { httpsOnly: true }).plain).toBe("x --https-only");
    expect(buildInvocation("x", { osINT: "linux" }).plain).toBe("x --os-int linux");
  });

  it("lifts shell commands out of the flag list", () => {
    const inv = buildInvocation("shell_run", { command: "whoami", shell: "bash" });
    expect(inv.command).toBe("whoami");
    expect(inv.plain).toBe("$ whoami --shell bash");
  });

  it("repeats the flag for array values instead of comma-joining them", () => {
    const inv = buildInvocation("discover_hosts", {
      targets: ["10.0.0.1", "10.0.0.2", "10.0.0.3"],
    });
    expect(inv.plain).toBe(
      "discover_hosts --targets 10.0.0.1 --targets 10.0.0.2 --targets 10.0.0.3",
    );
  });

  it("summarises arrays longer than the display cap", () => {
    const targets = Array.from({ length: 11 }, (_, i) => `10.0.0.${i + 1}`);
    const inv = buildInvocation("discover_hosts", { targets });
    expect(inv.entries.at(-1)?.omitted).toBe(3);
    expect(inv.plain).toContain("… +3 more");
    expect(inv.plain.match(/--targets/g)).toHaveLength(8);
  });

  it("drops flags for false booleans but keeps them visible", () => {
    expect(buildInvocation("x", { https_only: true }).plain).toBe("x --https-only");
    expect(buildInvocation("x", { https_only: false }).plain).toBe("x --https-only=false");
  });

  it("quotes values the shell would otherwise split or expand", () => {
    expect(buildInvocation("x", { path: "/tmp/my file.txt" }).plain).toBe(
      "x --path '/tmp/my file.txt'",
    );
    expect(buildInvocation("x", { url: "https://e.com/?a=1&b=2" }).plain).toBe(
      "x --url 'https://e.com/?a=1&b=2'",
    );
    // A single quote inside the value survives via the '\'' pattern.
    expect(buildInvocation("x", { q: "it's" }).plain).toBe("x --q 'it'\\''s'");
  });

  it("marks nested objects as structured and keeps them as JSON", () => {
    const inv = buildInvocation("mcp_call", { headers: { "X-A": "1" } });
    expect(inv.structured).toBe(true);
    expect(inv.plain).toBe(`mcp_call --headers '{"X-A":"1"}'`);
  });

  it("skips null and undefined values", () => {
    expect(buildInvocation("x", { a: null, b: undefined, c: "v" }).plain).toBe("x --c v");
  });

  it("keeps an empty string visible instead of dropping it", () => {
    expect(buildInvocation("x", { cwd: "" }).plain).toBe("x --cwd ''");
  });
});

describe("invocationPreview — the collapsed one-line summary", () => {
  it("shows the first entries and counts the rest", () => {
    const inv = buildInvocation("port_scan", {
      target: "10.0.0.1",
      ports: "80,443",
      timeout_ms: 5000,
      concurrency: 4,
    });
    const preview = invocationPreview(inv);
    expect(preview.entries).toHaveLength(2);
    expect(preview.hidden).toBe(2);
  });

  it("shows no inline args for a shell command", () => {
    const preview = invocationPreview(buildInvocation("shell_run", { command: "id" }));
    expect(preview.entries).toEqual([]);
    expect(preview.hidden).toBe(0);
  });

  it("flattens entries into flag and value tokens", () => {
    const inv = buildInvocation("x", { a: "1", b: true });
    expect(invocationTokens(inv.entries)).toEqual([
      { kind: "flag", text: "--a" },
      { kind: "value", text: "1" },
      { kind: "flag", text: "--b" },
    ]);
  });
});
