import { beforeEach, describe, expect, it } from "vitest";
import { useTaskStore } from "../stores/taskStore";
import type { TaskDTO } from "../lib/wails";

function makeTask(id: string, overrides: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id,
    tool: "shell_run",
    toolVersion: "1.0",
    status: "pending_confirmation",
    workdir: "/w",
    createdAt: 100,
    counters: {},
    params: {},
    ...overrides,
  };
}

beforeEach(() => {
  useTaskStore.setState({ tasks: {}, order: [] });
});

describe("security gate task event ordering", () => {
  it("keeps status, gateDecision, and failReason consistent across optimistic approve, matching gate event, and status event", () => {
    const task = makeTask("t1");
    useTaskStore.setState({ tasks: { t1: task }, order: ["t1"] });

    useTaskStore.getState().applyGateDecision({ taskId: "t1", decision: "approved" });
    expect(useTaskStore.getState().tasks.t1).toMatchObject({
      status: "queued",
      gateDecision: "approved",
    });

    useTaskStore.getState().applyGateDecision({ taskId: "t1", decision: "approved" });
    useTaskStore.getState().applyStatus({ taskId: "t1", status: "queued", failReason: "" });

    const after = useTaskStore.getState().tasks.t1;
    expect(after.status).toBe("queued");
    expect(after.gateDecision).toBe("approved");
    expect(after.failReason).toBeFalsy();
  });

  it("lets an authoritative deny event override an optimistic approve", () => {
    const task = makeTask("t1");
    useTaskStore.setState({ tasks: { t1: task }, order: ["t1"] });

    useTaskStore.getState().applyGateDecision({ taskId: "t1", decision: "approved" });
    useTaskStore.getState().applyGateDecision({ taskId: "t1", decision: "denied" });

    expect(useTaskStore.getState().tasks.t1).toMatchObject({
      status: "canceled",
      gateDecision: "denied",
      failReason: "denied_by_user",
    });

    useTaskStore.getState().applyStatus({
      taskId: "t1",
      status: "canceled",
      failReason: "denied_by_user",
    });
    expect(useTaskStore.getState().tasks.t1).toMatchObject({
      status: "canceled",
      gateDecision: "denied",
      failReason: "denied_by_user",
    });
  });

  it("keeps an optimistic deny consistent through a status event", () => {
    const task = makeTask("t1");
    useTaskStore.setState({ tasks: { t1: task }, order: ["t1"] });

    useTaskStore.getState().applyGateDecision({
      taskId: "t1",
      decision: "denied",
      reason: "denied_by_user",
    });
    useTaskStore.getState().applyStatus({ taskId: "t1", status: "canceled" });

    expect(useTaskStore.getState().tasks.t1).toMatchObject({
      status: "canceled",
      gateDecision: "denied",
      failReason: "denied_by_user",
    });

    useTaskStore.getState().applyStatus({
      taskId: "t1",
      status: "canceled",
      failReason: "approval_timeout",
    });
    expect(useTaskStore.getState().tasks.t1).toMatchObject({
      status: "canceled",
      gateDecision: "denied",
      failReason: "approval_timeout",
    });
  });

  it("ignores contradictory running/pending status events after a decision", () => {
    const task = makeTask("t1");
    useTaskStore.setState({ tasks: { t1: task }, order: ["t1"] });

    useTaskStore.getState().applyGateDecision({
      taskId: "t1",
      decision: "denied",
      reason: "denied_by_user",
    });
    useTaskStore.getState().applyStatus({ taskId: "t1", status: "running" });
    expect(useTaskStore.getState().tasks.t1).toMatchObject({
      status: "canceled",
      gateDecision: "denied",
      failReason: "denied_by_user",
    });

    useTaskStore.setState({ tasks: { t1: task }, order: ["t1"] });
    useTaskStore.getState().applyGateDecision({ taskId: "t1", decision: "approved" });
    useTaskStore.getState().applyStatus({ taskId: "t1", status: "pending_confirmation" });
    expect(useTaskStore.getState().tasks.t1).toMatchObject({
      status: "queued",
      gateDecision: "approved",
    });
  });

  it("lets an authoritative approve event override an optimistic deny", () => {
    const task = makeTask("t1");
    useTaskStore.setState({ tasks: { t1: task }, order: ["t1"] });

    useTaskStore.getState().applyGateDecision({
      taskId: "t1",
      decision: "denied",
      reason: "denied_by_user",
    });
    useTaskStore.getState().applyGateDecision({ taskId: "t1", decision: "approved" });

    const after = useTaskStore.getState().tasks.t1;
    expect(after.gateDecision).toBe("approved");
    expect(after.status).toBe("queued");
    expect(after.failReason).toBeUndefined();
  });
});
