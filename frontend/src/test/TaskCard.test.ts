import { describe, it, expect } from "vitest";
import { statusLabel, statusPillClass, toolDisplayName, trafficDotClass } from "../components/TaskCard";
import type { TaskDTO } from "../lib/wails";

describe("TaskCard vocabulary & status mappings", () => {
  const allStatuses: TaskDTO["status"][] = [
    "pending_confirmation",
    "queued",
    "running",
    "canceling",
    "paused",
    "completed",
    "completed_with_errors",
    "failed",
    "canceled",
  ];

  it("provides distinct human-readable labels for all 9 task statuses", () => {
    const labels = allStatuses.map((s) => statusLabel(s));
    expect(new Set(labels).size).toBe(9);
    expect(statusLabel("pending_confirmation")).toBe("Needs approval");
    expect(statusLabel("queued")).toBe("Queued");
    expect(statusLabel("running")).toBe("Running");
    expect(statusLabel("canceling")).toBe("Canceling");
    expect(statusLabel("paused")).toBe("Paused");
    expect(statusLabel("completed")).toBe("Completed");
    expect(statusLabel("completed_with_errors")).toBe("Done (errors)");
    expect(statusLabel("failed")).toBe("Failed");
    expect(statusLabel("canceled")).toBe("Canceled");
  });

  it("maps each status to the correct design token pill class", () => {
    expect(statusPillClass("pending_confirmation")).toBe("pill pill--warn");
    expect(statusPillClass("running")).toBe("pill pill--info");
    expect(statusPillClass("queued")).toBe("pill pill--info");
    expect(statusPillClass("canceling")).toBe("pill pill--warn");
    expect(statusPillClass("paused")).toBe("pill pill--warn");
    expect(statusPillClass("completed")).toBe("pill pill--ok");
    expect(statusPillClass("completed_with_errors")).toBe("pill pill--warn");
    expect(statusPillClass("failed")).toBe("pill pill--error");
    expect(statusPillClass("canceled")).toBe("pill pill--muted");
  });

  it("maps status to legacy trafficDotClass correctly", () => {
    expect(trafficDotClass("completed")).toBe("traffic-dot--ok");
    expect(trafficDotClass("running")).toBe("traffic-dot--info");
    expect(trafficDotClass("queued")).toBe("traffic-dot--info");
    expect(trafficDotClass("pending_confirmation")).toBe("traffic-dot--warn");
    expect(trafficDotClass("paused")).toBe("traffic-dot--warn");
    expect(trafficDotClass("canceling")).toBe("traffic-dot--warn");
    expect(trafficDotClass("completed_with_errors")).toBe("traffic-dot--warn");
    expect(trafficDotClass("failed")).toBe("traffic-dot--err");
    expect(trafficDotClass("canceled")).toBe("");
  });

  it("formats snake_case tool names into Title Case display names", () => {
    expect(toolDisplayName("discover_hosts")).toBe("Discover Hosts");
    expect(toolDisplayName("port_scan")).toBe("Port Scan");
    expect(toolDisplayName("shell_run")).toBe("Shell Run");
    expect(toolDisplayName("single")).toBe("Single");
  });

  it("formats MCP tool names without the naive split (mcp_burp__burp_scan)", () => {
    // Regresi: split("_") mentah dulu menghasilkan "Mcp Burp Burp Scan".
    expect(toolDisplayName("mcp_burp__burp_scan")).toBe("Burp Scan");
    // Server disebut hanya bila nama tool tidak sudah mengandungnya.
    expect(toolDisplayName("mcp_github__create_issue")).toBe("Github · Create Issue");
    expect(toolDisplayName("mcp__orphan")).toBe("Orphan");
  });
});
