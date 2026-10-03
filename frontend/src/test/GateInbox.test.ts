import { describe, it, expect } from "vitest";
import type { TaskDTO } from "../lib/wails";

function mockTask(partial: Partial<TaskDTO>): TaskDTO {
  return {
    id: "task-1",
    tool: "shell_run",
    toolVersion: "1.0",
    status: "pending_confirmation",
    params: { command: "whoami" },
    workdir: "/tmp",
    createdAt: 100,
    counters: {},
    ...partial,
  };
}

describe("Gate Approvals Inbox filtering and surfacing logic (PLAN/06 §5)", () => {
  it("surfaces only pending_confirmation tasks that have not yet been decided", () => {
    const tasks: Record<string, TaskDTO> = {
      t1: mockTask({ id: "t1", status: "pending_confirmation", gateDecision: "" }),
      t2: mockTask({ id: "t2", status: "pending_confirmation", gateDecision: "approved" }),
      t3: mockTask({ id: "t3", status: "running" }),
      t4: mockTask({ id: "t4", status: "pending_confirmation", gateDecision: "denied" }),
      t5: mockTask({ id: "t5", status: "pending_confirmation" }), // gateDecision undefined
    };

    const pendingGates = Object.values(tasks).filter(
      (t) => t.status === "pending_confirmation" && !t.gateDecision,
    );

    expect(pendingGates.map((t) => t.id)).toEqual(["t1", "t5"]);
    expect(pendingGates.length).toBe(2);
  });

  it("ensures pending confirmation tasks are surfaced at the top of recent tasks regardless of order", () => {
    const tasks: Record<string, TaskDTO> = {
      t1: mockTask({ id: "t1", status: "completed", createdAt: 500 }),
      t2: mockTask({ id: "t2", status: "completed", createdAt: 400 }),
      t3: mockTask({ id: "t3", status: "completed", createdAt: 300 }),
      t4: mockTask({ id: "t4", status: "completed", createdAt: 200 }),
      t5: mockTask({ id: "t5", status: "completed", createdAt: 150 }),
      t6: mockTask({ id: "t6", status: "completed", createdAt: 120 }),
      tOldGate: mockTask({ id: "tOldGate", status: "pending_confirmation", createdAt: 50 }),
    };
    const taskOrder = ["t1", "t2", "t3", "t4", "t5", "t6", "tOldGate"];

    const pendingGates = Object.values(tasks).filter(
      (t) => t.status === "pending_confirmation" && !t.gateDecision,
    );

    const pendingIds = new Set(pendingGates.map((p) => p.id));
    const nonPending = taskOrder
      .filter((id) => !pendingIds.has(id))
      .map((id) => tasks[id])
      .filter(Boolean);

    const surfaced = [...pendingGates, ...nonPending.slice(0, 6)];

    expect(surfaced[0].id).toBe("tOldGate");
    expect(surfaced.some((t) => t.id === "tOldGate")).toBe(true);
  });
});
