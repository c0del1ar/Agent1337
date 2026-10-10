import { describe, it, expect } from "vitest";
import { deriveSteps, getDialogTasks } from "../components/StepIndicator";
import type { TaskDTO } from "../lib/wails";

function mockTask(partial: Partial<TaskDTO>): TaskDTO {
  return {
    id: "task-1",
    tool: "port_scan",
    toolVersion: "1.0",
    status: "completed",
    params: {},
    workdir: "/tmp",
    createdAt: 100,
    counters: {},
    ...partial,
  };
}

describe("deriveSteps", () => {
  it("sorts tasks by createdAt ascending (oldest first)", () => {
    const t1 = mockTask({ id: "1", createdAt: 200, tool: "discover_hosts" });
    const t2 = mockTask({ id: "2", createdAt: 100, tool: "read_input" });
    const t3 = mockTask({ id: "3", createdAt: 300, tool: "port_scan" });

    const steps = deriveSteps([t1, t2, t3]);
    expect(steps.map((s) => s.id)).toEqual(["2", "1", "3"]);
  });

  it("caps visible steps at 12 and prepends a static older-tasks row", () => {
    const tasks: TaskDTO[] = [];
    for (let i = 1; i <= 15; i++) {
      tasks.push(mockTask({ id: `t-${i}`, createdAt: i * 10, tool: "probe_http" }));
    }

    const steps = deriveSteps(tasks);
    expect(steps.length).toBe(13); // 1 older-summary + 12 visible
    expect(steps[0].id).toBe("__older__");
    expect(steps[0].label).toBe("+3 task sebelumnya");
    expect(steps[0].tool).toBe("");
    expect(steps[1].id).toBe("t-4");
    expect(steps[12].id).toBe("t-15");
  });

  it("surfaces error counts for completed_with_errors", () => {
    const task = mockTask({
      id: "err-1",
      status: "completed_with_errors",
      counters: { errors: 4, open: 12 },
    });
    const [step] = deriveSteps([task]);
    expect(step.status).toBe("completed_with_errors");
    expect(step.tone).toBe("warn");
    expect(step.icon).toBe("✓");
    expect(step.done).toBe(true);
    expect(step.detail).toBe("Done (4 errors)");
  });

  it("formats running progress using done and total", () => {
    const task = mockTask({
      id: "prog-1",
      status: "running",
      done: 42,
      total: 100,
    });
    const [step] = deriveSteps([task]);
    expect(step.tone).toBe("info");
    expect(step.icon).toBe("⟳");
    expect(step.done).toBe(false);
    expect(step.detail).toBe("42/100");
  });

  it("formats running progress using live counters when total is absent", () => {
    const task = mockTask({
      id: "cnt-1",
      status: "running",
      counters: { open: 15 },
    });
    const [step] = deriveSteps([task]);
    expect(step.detail).toBe("open 15");
  });

  it("displays failReason verbatim for failed tasks", () => {
    const task = mockTask({
      id: "fail-1",
      status: "failed",
      failReason: "connection reset by peer on target port 443",
    });
    const [step] = deriveSteps([task]);
    expect(step.tone).toBe("error");
    expect(step.icon).toBe("✗");
    expect(step.done).toBe(true);
    expect(step.detail).toBe("connection reset by peer on target port 443");
  });

  it("displays gateReason for pending_confirmation tasks", () => {
    const task = mockTask({
      id: "gate-1",
      status: "pending_confirmation",
      gateReason: "arbitrary shell command execution requires approval",
    });
    const [step] = deriveSteps([task]);
    expect(step.tone).toBe("warn");
    expect(step.icon).toBe("⚠");
    expect(step.done).toBe(false);
    expect(step.detail).toBe("arbitrary shell command execution requires approval");
  });

  it("correctly identifies all 8 TaskStatus types", () => {
    const statuses: TaskDTO["status"][] = [
      "pending_confirmation",
      "queued",
      "running",
      "canceling",
      "completed",
      "completed_with_errors",
      "failed",
      "canceled",
    ];

    for (const status of statuses) {
      const [step] = deriveSteps([mockTask({ id: status, status })]);
      expect(step.status).toBe(status);
      expect(step.icon).toBeTruthy();
      expect(step.tone).toBeTruthy();
    }
  });
});

describe("getDialogTasks (Per-Dialog Pipeline Isolation)", () => {
  it("returns empty array when convId is null or tasks list is empty", () => {
    expect(getDialogTasks([], "conv-1", [])).toEqual([]);
    expect(getDialogTasks([mockTask({ conversationId: "conv-1" })], null, [])).toEqual([]);
  });

  it("filters tasks by active convId", () => {
    const tasks = [
      mockTask({ id: "t-1", conversationId: "conv-1", createdAt: 100 }),
      mockTask({ id: "t-2", conversationId: "conv-2", createdAt: 105 }),
    ];
    const res = getDialogTasks(tasks, "conv-1", []);
    expect(res.map((t) => t.id)).toEqual(["t-1"]);
  });

  it("isolates tasks to the latest user dialog and excludes previous dialogs' tasks", () => {
    const allTasks: TaskDTO[] = [
      // Dialog 1 tasks: run after user asks at t=100
      mockTask({ id: "d1-t1", conversationId: "conv-1", createdAt: 101, tool: "whois_lookup" }),
      mockTask({ id: "d1-t2", conversationId: "conv-1", createdAt: 102, tool: "dns_resolve" }),
      mockTask({ id: "d1-t3", conversationId: "conv-1", createdAt: 103, tool: "port_scan" }),
      // Dialog 2 tasks: run after user asks at t=200
      mockTask({ id: "d2-t1", conversationId: "conv-1", createdAt: 201, tool: "web_crawl" }),
      mockTask({ id: "d2-t2", conversationId: "conv-1", createdAt: 202, tool: "vuln_check" }),
    ];

    const messages = [
      { role: "user", createdAt: 100 },
      { role: "assistant", createdAt: 105 },
      { role: "user", createdAt: 200 },
      { role: "assistant", createdAt: 205 },
    ];

    // For the active session where last question is at t=200, only Dialog 2 tasks should be returned
    const dialog2Tasks = getDialogTasks(allTasks, "conv-1", messages);
    expect(dialog2Tasks.map((t) => t.id)).toEqual(["d2-t1", "d2-t2"]);

    // deriveSteps on dialog2Tasks produces only 2 steps, with NO older/previous task truncation marker!
    const steps = deriveSteps(dialog2Tasks);
    expect(steps.length).toBe(2);
    expect(steps.some((s) => s.id === "__older__")).toBe(false);
  });

  it("handles millisecond timestamps gracefully with 1-second boundary tolerance", () => {
    const allTasks = [
      mockTask({ id: "old-t", conversationId: "conv-ms", createdAt: 1700000000 }),
      mockTask({ id: "new-t", conversationId: "conv-ms", createdAt: 1700001000 }),
    ];
    // User message timestamp in milliseconds (13 digits)
    const messages = [
      { role: "user", createdAt: 1700000000 * 1000 },
      { role: "user", createdAt: 1700001000 * 1000 },
    ];

    const res = getDialogTasks(allTasks, "conv-ms", messages);
    expect(res.map((t) => t.id)).toEqual(["new-t"]);
  });
});
