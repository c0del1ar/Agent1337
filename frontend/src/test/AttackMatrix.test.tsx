import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, waitFor } from "@testing-library/react";
import { AttackMatrix } from "../components/AttackMatrix";
import * as wails from "../lib/wails";
import { STATE_LABEL, buildAttackMatrix, coverageText } from "../lib/attack";
import type { TaskDTO, ToolInfo } from "../lib/wails";

function tool(name: string, mitreId?: string, mitreName?: string, tactic?: string, tacticRank = -1): ToolInfo {
  return {
    name,
    version: "1",
    category: "recon",
    kind: "scanner",
    description: "",
    params: [],
    maxTargets: 1,
    mitreId,
    mitreName,
    tactic,
    tacticRank,
  };
}

function task(id: string, toolName: string, detection?: string, conv = "c1"): TaskDTO {
  return {
    id,
    tool: toolName,
    toolVersion: "1",
    status: "completed",
    workdir: "/tmp",
    createdAt: 1,
    counters: {},
    params: {},
    conversationId: conv,
    detection,
  };
}

const TOOLS: ToolInfo[] = [
  tool("port_scan", "T1046", "Network Service Discovery", "Discovery", 8),
  tool("dns_enum", "T1590.002", "Gather Victim Network Information: DNS", "Reconnaissance", 0),
  tool("shell_run", "T1059.004", "Command and Scripting Interpreter: Unix Shell", "Execution", 3),
  tool("credential_exposed", "T1552.001", "Unsecured Credentials", "Credential Access", 7),
  tool("workspace_info"), // tanpa teknik: tidak boleh muncul di matriks
];

describe("buildAttackMatrix", () => {
  it("lists every mapped technique even when it never ran", () => {
    const m = buildAttackMatrix([], TOOLS);
    expect(m.techniques).toBe(4);
    expect(m.exercised).toBe(0);
    const states = m.columns.flatMap((c) => c.cells.map((x) => x.state));
    expect(states.every((s) => s === "not_run")).toBe(true);
  });

  it("orders columns by ATT&CK tactic rank, not alphabetically", () => {
    const m = buildAttackMatrix([], TOOLS);
    expect(m.columns.map((c) => c.tactic)).toEqual([
      "Reconnaissance",
      "Execution",
      "Credential Access",
      "Discovery",
    ]);
  });

  it("marks a technique detected when any run was detected", () => {
    const m = buildAttackMatrix(
      [task("t1", "port_scan", "detected"), task("t2", "port_scan", "not_detected")],
      TOOLS,
    );
    const cell = m.columns.flatMap((c) => c.cells).find((c) => c.id === "T1046")!;
    expect(cell.state).toBe("detected");
    expect(cell.runs).toBe(2);
    expect(cell.rated).toBe(2);
    expect(cell.detected).toBe(1);
  });

  it("keeps unknown above not_detected so ignorance is not read as safety", () => {
    const m = buildAttackMatrix(
      [task("t1", "dns_enum", "not_detected"), task("t2", "dns_enum", "unknown")],
      TOOLS,
    );
    const cell = m.columns.flatMap((c) => c.cells).find((c) => c.id === "T1590.002")!;
    expect(cell.state).toBe("unknown");
  });

  it("treats a missing verdict as unrated and counts it as exercised", () => {
    const m = buildAttackMatrix([task("t1", "shell_run")], TOOLS);
    const cell = m.columns.flatMap((c) => c.cells).find((c) => c.id === "T1059.004")!;
    expect(cell.state).toBe("unrated");
    expect(cell.runs).toBe(1);
    expect(cell.rated).toBe(0);
    expect(m.exercised).toBe(1);
  });

  it("ignores tasks whose tool has no technique mapping", () => {
    const m = buildAttackMatrix([task("t1", "workspace_info", "detected")], TOOLS);
    expect(m.exercised).toBe(0);
    expect(m.techniques).toBe(4);
  });

  it("ignores tasks for tools that are not in the manifest", () => {
    const m = buildAttackMatrix([task("t1", "ghost_tool", "detected")], TOOLS);
    expect(m.exercised).toBe(0);
  });

  it("collects the distinct tools and task ids per technique", () => {
    const m = buildAttackMatrix(
      [task("t1", "port_scan"), task("t2", "port_scan")],
      TOOLS,
    );
    const cell = m.columns.flatMap((c) => c.cells).find((c) => c.id === "T1046")!;
    expect(cell.tools).toEqual(["port_scan"]);
    expect(cell.taskIds).toEqual(["t1", "t2"]);
  });

  it("sorts technique ids inside a column", () => {
    const tools = [
      tool("a", "T1595.003", "Wordlist Scanning", "Reconnaissance", 0),
      tool("b", "T1590.002", "DNS", "Reconnaissance", 0),
      tool("c", "T1596.005", "Scan Databases", "Reconnaissance", 0),
    ];
    const m = buildAttackMatrix([], tools);
    expect(m.columns[0].cells.map((c) => c.id)).toEqual(["T1590.002", "T1595.003", "T1596.005"]);
  });

  it("separates techniques with no known tactic instead of guessing a column", () => {
    const tools = [tool("mystery", "T9999", "Unknown", "", -1)];
    const m = buildAttackMatrix([task("t1", "mystery", "detected")], tools);
    expect(m.columns).toHaveLength(0);
    expect(m.unmapped.map((c) => c.id)).toEqual(["T9999"]);
    expect(m.unmapped[0].state).toBe("detected");
  });

  it("counts coverage against all techniques, not just exercised ones", () => {
    const m = buildAttackMatrix([task("t1", "port_scan", "detected")], TOOLS);
    expect(m.rated).toBe(1);
    expect(m.detected).toBe(1);
    expect(m.techniques).toBe(4);
    expect(coverageText(m)).toBe("1/4 rated · 1 detected");
  });

  it("labels every state for the legend", () => {
    for (const state of ["detected", "not_detected", "unknown", "unrated", "not_run"] as const) {
      expect(STATE_LABEL[state]).toBeTruthy();
    }
  });
});

describe("AttackMatrix component", () => {
  const cellTools: ToolInfo[] = [
    tool("port_scan", "T1046", "Network Service Discovery", "Discovery", 8),
    tool("dns_enum", "T1590.002", "DNS", "Reconnaissance", 0),
    tool("shell_run", "T1059.004", "Unix Shell", "Execution", 3),
  ];

  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("renders nothing while closed", () => {
    vi.spyOn(wails, "toolList").mockResolvedValue(cellTools);
    const { container } = render(
      <AttackMatrix open={false} onClose={() => {}} tasks={[]} onOpenTask={() => {}} />,
    );
    expect(container.firstChild).toBeNull();
  });

  it("renders one column per tactic and one cell per technique", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue(cellTools);
    const { container } = render(
      <AttackMatrix open onClose={() => {}} tasks={[]} onOpenTask={() => {}} />,
    );

    await waitFor(() => expect(container.querySelectorAll(".attack-col")).toHaveLength(3));
    expect(container.querySelectorAll(".attack-cell")).toHaveLength(3);
    const names = [...container.querySelectorAll(".attack-col-name")].map((e) => e.textContent);
    expect(names).toEqual(["Reconnaissance", "Execution", "Discovery"]);
  });

  it("colors a cell by the verdict of its runs", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue(cellTools);
    const { container } = render(
      <AttackMatrix
        open
        onClose={() => {}}
        tasks={[task("t1", "port_scan", "detected"), task("t2", "dns_enum")]}
        onOpenTask={() => {}}
      />,
    );

    await waitFor(() => expect(container.querySelectorAll(".attack-cell")).toHaveLength(3));
    expect(container.querySelector(".attack-cell--detected")?.textContent).toContain("T1046");
    expect(container.querySelector(".attack-cell--unrated")?.textContent).toContain("T1590.002");
    expect(container.querySelector(".attack-cell--not_run")?.textContent).toContain("T1059.004");
  });

  it("shows the coverage headline with raw counts", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue(cellTools);
    const { container } = render(
      <AttackMatrix
        open
        onClose={() => {}}
        tasks={[task("t1", "port_scan", "detected")]}
        onOpenTask={() => {}}
      />,
    );
    await waitFor(() =>
      expect(container.querySelector(".attack-head-meta")?.textContent).toBe(
        "1/3 rated · 1 detected",
      ),
    );
  });

  it("opens the technique detail and links to its task", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue(cellTools);
    const onOpenTask = vi.fn();
    const onClose = vi.fn();
    const { container } = render(
      <AttackMatrix
        open
        onClose={onClose}
        tasks={[task("abcdef123456", "port_scan", "detected")]}
        onOpenTask={onOpenTask}
      />,
    );

    await waitFor(() => expect(container.querySelector(".attack-cell--detected")).not.toBeNull());
    fireEvent.click(container.querySelector(".attack-cell--detected")!);

    expect(container.querySelector(".attack-detail-name")?.textContent).toBe(
      "Network Service Discovery",
    );
    fireEvent.click(container.querySelector(".attack-task-link")!);
    expect(onClose).toHaveBeenCalled();
    expect(onOpenTask).toHaveBeenCalledWith("abcdef123456");
  });

  it("shows the empty state when no tool declares a technique", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue([tool("workspace_info")]);
    const { container } = render(
      <AttackMatrix open onClose={() => {}} tasks={[]} onOpenTask={() => {}} />,
    );
    await waitFor(() => expect(container.querySelector(".attack-empty")).not.toBeNull());
    expect(container.querySelectorAll(".attack-cell")).toHaveLength(0);
  });
});

// Kegagalan memuat manifest tidak boleh tampil sebagai "loading" selamanya:
// user harus bisa membedakan lambat dari mati, dan bisa mencoba lagi.
describe("AttackMatrix load failure", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("shows the error and a retry button instead of spinning forever", async () => {
    vi.spyOn(wails, "toolList").mockRejectedValue(new Error("binding tidak tersedia"));
    const { container } = render(
      <AttackMatrix open onClose={() => {}} tasks={[]} onOpenTask={() => {}} />,
    );

    await waitFor(() => expect(container.querySelector(".attack-error")).not.toBeNull());
    expect(container.querySelector(".attack-loading")).toBeNull();
    expect(container.querySelector(".attack-error-msg")?.textContent).toContain(
      "binding tidak tersedia",
    );
    expect(container.querySelector(".attack-head-meta")?.textContent).toBe("unavailable");
  });

  it("recovers when the retry succeeds", async () => {
    const retryTools: ToolInfo[] = [
      tool("port_scan", "T1046", "Network Service Discovery", "Discovery", 8),
      tool("dns_enum", "T1590.002", "DNS", "Reconnaissance", 0),
      tool("shell_run", "T1059.004", "Unix Shell", "Execution", 3),
    ];
    const spy = vi
      .spyOn(wails, "toolList")
      .mockRejectedValueOnce(new Error("gagal sekali"))
      .mockResolvedValue(retryTools);
    const { container } = render(
      <AttackMatrix open onClose={() => {}} tasks={[]} onOpenTask={() => {}} />,
    );

    await waitFor(() => expect(container.querySelector(".attack-retry")).not.toBeNull());
    fireEvent.click(container.querySelector(".attack-retry")!);

    await waitFor(() => expect(container.querySelectorAll(".attack-cell")).toHaveLength(3));
    expect(container.querySelector(".attack-error")).toBeNull();
    expect(spy).toHaveBeenCalledTimes(2);
  });
});
