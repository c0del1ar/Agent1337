import { describe, it, expect } from "vitest";
import { deriveSteps } from "../components/StepIndicator";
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
