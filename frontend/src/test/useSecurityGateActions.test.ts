import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, renderHook } from "@testing-library/react";
import { useSecurityGateActions } from "../app/security/useSecurityGateActions";
import { useTaskStore } from "../stores/taskStore";
import { useToastStore } from "../stores/toastStore";
import * as wails from "../lib/wails";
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

type TaskMap = Record<string, TaskDTO>;

function orderedTasks(entries: Array<[string, TaskDTO]>): TaskMap {
  return Object.fromEntries(entries);
}

const originalApplyGateDecision = useTaskStore.getState().applyGateDecision;

beforeEach(() => {
  vi.restoreAllMocks();
  useTaskStore.setState({
    tasks: {},
    order: [],
    applyGateDecision: originalApplyGateDecision,
  });
  useToastStore.getState().clear();
});

afterEach(() => {
  useTaskStore.setState({ applyGateDecision: originalApplyGateDecision });
  useToastStore.getState().clear();
  vi.restoreAllMocks();
});

describe("useSecurityGateActions — pending gate projection", () => {
  it("includes only pending_confirmation tasks without a gate decision, preserving iteration order", () => {
    const tasks = orderedTasks([
      ["a", makeTask("a", { gateDecision: "" })],
      ["b", makeTask("b", { status: "running" })],
      ["c", makeTask("c", { gateDecision: undefined })],
      ["d", makeTask("d", { status: "pending_confirmation", gateDecision: "approved" })],
      ["e", makeTask("e", { status: "pending_confirmation", gateDecision: "denied" })],
      ["f", makeTask("f", { status: "pending_confirmation", gateDecision: "" })],
      ["g", makeTask("g", { status: "completed" })],
      ["h", makeTask("h", { status: "canceled" })],
    ]);

    const { result } = renderHook(() => useSecurityGateActions(tasks));

    expect(result.current.pendingGates.map((t) => t.id)).toEqual(["a", "c", "f"]);
  });

  it("updates pending gates and bulk actions when the task collection changes", async () => {
    const first = orderedTasks([
      ["a", makeTask("a", { gateDecision: "" })],
      ["b", makeTask("b", { status: "pending_confirmation", gateDecision: "approved" })],
    ]);
    const { result, rerender } = renderHook(({ tasks }) => useSecurityGateActions(tasks), {
      initialProps: { tasks: first },
    });
    expect(result.current.pendingGates.map((t) => t.id)).toEqual(["a"]);

    const next = orderedTasks([
      ["a", makeTask("a", { gateDecision: "approved" })],
      ["c", makeTask("c", { gateDecision: "" })],
      ["d", makeTask("d", { status: "pending_confirmation", gateDecision: "" })],
    ]);
    useTaskStore.setState({
      tasks: { c: next.c, d: next.d },
      order: ["c", "d"],
    });
    rerender({ tasks: next });

    expect(result.current.pendingGates.map((t) => t.id)).toEqual(["c", "d"]);

    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}`);
      originalApplyGateDecision(decision as never);
    });
    const approve = vi.fn(async (id: string) => {
      order.push(`api:approve:${id}`);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskApprove").mockImplementation(approve);

    let outcome!: Awaited<ReturnType<typeof result.current.handleApproveAll>>;
    await act(async () => {
      outcome = await result.current.handleApproveAll();
    });

    expect(order).toEqual([
      "apply:c:approved",
      "api:approve:c",
      "apply:d:approved",
      "api:approve:d",
    ]);
    expect(outcome.acceptedTaskIds).toEqual(["c", "d"]);
  });
});

describe("useSecurityGateActions — individual actions", () => {
  it("applies the local approved decision before invoking taskApprove", async () => {
    const tasks = orderedTasks([["a", makeTask("a", { gateDecision: "" })]]);
    useTaskStore.setState({ tasks: { a: tasks.a }, order: ["a"] });
    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}`);
      originalApplyGateDecision(decision as never);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskApprove").mockImplementation(async (id) => {
      order.push(`api:approve:${id}`);
    });

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    let outcome!: Awaited<ReturnType<typeof result.current.handleApprove>>;
    await act(async () => {
      outcome = await result.current.handleApprove("a");
    });

    expect(order).toEqual(["apply:a:approved", "api:approve:a"]);
    expect(apply).toHaveBeenCalledWith({ taskId: "a", decision: "approved" });
    expect(wails.taskApprove).toHaveBeenCalledWith("a");
    expect(outcome).toEqual({ status: "accepted", taskId: "a", decision: "approved" });
    expect(useTaskStore.getState().tasks.a.gateDecision).toBe("approved");
  });

  it("applies the local denied decision with denied_by_user before invoking taskDeny", async () => {
    const tasks = orderedTasks([["a", makeTask("a", { gateDecision: "" })]]);
    useTaskStore.setState({ tasks: { a: tasks.a }, order: ["a"] });
    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string; reason?: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}:${decision.reason}`);
      originalApplyGateDecision(decision as never);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskDeny").mockImplementation(async (id, reason) => {
      order.push(`api:deny:${id}:${reason}`);
    });

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    let outcome!: Awaited<ReturnType<typeof result.current.handleDeny>>;
    await act(async () => {
      outcome = await result.current.handleDeny("a");
    });

    expect(order).toEqual(["apply:a:denied:denied_by_user", "api:deny:a:denied_by_user"]);
    expect(apply).toHaveBeenCalledWith({
      taskId: "a",
      decision: "denied",
      reason: "denied_by_user",
    });
    expect(wails.taskDeny).toHaveBeenCalledWith("a", "denied_by_user");
    expect(outcome).toEqual({ status: "accepted", taskId: "a", decision: "denied" });
    expect(useTaskStore.getState().tasks.a.status).toBe("canceled");
  });
});

describe("useSecurityGateActions — bulk actions", () => {
  it("approves every pending gate concurrently in original order", async () => {
    const tasks = orderedTasks([
      ["z", makeTask("z", { gateDecision: "" })],
      ["a", makeTask("a", { status: "running" })],
      ["m", makeTask("m", { gateDecision: "" })],
      ["k", makeTask("k", { status: "pending_confirmation", gateDecision: "approved" })],
    ]);
    useTaskStore.setState({
      tasks: { z: tasks.z, m: tasks.m },
      order: ["z", "m"],
    });
    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}`);
      originalApplyGateDecision(decision as never);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskApprove").mockImplementation(async (id) => {
      order.push(`api:approve:${id}`);
    });

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    let outcome!: Awaited<ReturnType<typeof result.current.handleApproveAll>>;
    await act(async () => {
      outcome = await result.current.handleApproveAll();
    });

    expect(order).toEqual([
      "apply:z:approved",
      "api:approve:z",
      "apply:m:approved",
      "api:approve:m",
    ]);
    expect(wails.taskApprove).toHaveBeenCalledTimes(2);
    expect(outcome.acceptedTaskIds).toEqual(["z", "m"]);
  });

  it("denies every pending gate concurrently in original order", async () => {
    const tasks = orderedTasks([
      ["z", makeTask("z", { gateDecision: "" })],
      ["a", makeTask("a", { status: "running" })],
      ["m", makeTask("m", { gateDecision: "" })],
    ]);
    useTaskStore.setState({
      tasks: { z: tasks.z, m: tasks.m },
      order: ["z", "m"],
    });
    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string; reason?: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}:${decision.reason}`);
      originalApplyGateDecision(decision as never);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskDeny").mockImplementation(async (id, reason) => {
      order.push(`api:deny:${id}:${reason}`);
    });

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    let outcome!: Awaited<ReturnType<typeof result.current.handleDenyAll>>;
    await act(async () => {
      outcome = await result.current.handleDenyAll();
    });

    expect(order).toEqual([
      "apply:z:denied:denied_by_user",
      "api:deny:z:denied_by_user",
      "apply:m:denied:denied_by_user",
      "api:deny:m:denied_by_user",
    ]);
    expect(wails.taskDeny).toHaveBeenCalledTimes(2);
    expect(outcome.acceptedTaskIds).toEqual(["z", "m"]);
  });

  it("performs no actions when there are no pending gates", async () => {
    const tasks = orderedTasks([
      ["done", makeTask("done", { status: "completed" })],
      ["decided", makeTask("decided", { status: "pending_confirmation", gateDecision: "approved" })],
    ]);
    const apply = vi.fn();
    useTaskStore.setState({ applyGateDecision: apply as never });
    const approve = vi.spyOn(wails, "taskApprove").mockResolvedValue(undefined);
    const deny = vi.spyOn(wails, "taskDeny").mockResolvedValue(undefined);

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    expect(result.current.pendingGates).toEqual([]);

    let approveOutcome!: Awaited<ReturnType<typeof result.current.handleApproveAll>>;
    let denyOutcome!: Awaited<ReturnType<typeof result.current.handleDenyAll>>;
    await act(async () => {
      approveOutcome = await result.current.handleApproveAll();
      denyOutcome = await result.current.handleDenyAll();
    });

    expect(apply).not.toHaveBeenCalled();
    expect(approve).not.toHaveBeenCalled();
    expect(deny).not.toHaveBeenCalled();
    expect(approveOutcome.outcomes).toEqual([]);
    expect(denyOutcome.outcomes).toEqual([]);
  });
});

describe("useSecurityGateActions — errors, rerenders, and StrictMode", () => {
  it("reports individual and bulk rejections without swallowing them and rolls state back", async () => {
    const tasks = orderedTasks([
      ["a", makeTask("a", { gateDecision: "" })],
      ["b", makeTask("b", { gateDecision: "" })],
    ]);
    useTaskStore.setState({
      tasks: { a: tasks.a, b: tasks.b },
      order: ["a", "b"],
    });
    const apply = vi.fn(originalApplyGateDecision);
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("backend unavailable"));
    vi.spyOn(wails, "taskDeny").mockRejectedValue(new Error("backend unavailable"));
    vi.spyOn(wails, "taskGet").mockRejectedValue(new Error("refetch unavailable"));
    const push = vi.spyOn(useToastStore.getState(), "push");

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    let approveOutcome!: Awaited<ReturnType<typeof result.current.handleApprove>>;
    let denyOutcome!: Awaited<ReturnType<typeof result.current.handleDeny>>;
    let approveAllOutcome!: Awaited<ReturnType<typeof result.current.handleApproveAll>>;
    let denyAllOutcome!: Awaited<ReturnType<typeof result.current.handleDenyAll>>;
    await act(async () => {
      approveOutcome = await result.current.handleApprove("a");
      denyOutcome = await result.current.handleDeny("b");
      approveAllOutcome = await result.current.handleApproveAll();
      denyAllOutcome = await result.current.handleDenyAll();
    });

    expect(approveOutcome).toMatchObject({
      status: "reconciliation_failed",
      taskId: "a",
      decision: "approved",
      error: "backend unavailable",
      rollback: "restored",
    });
    expect(denyOutcome).toMatchObject({
      status: "reconciliation_failed",
      taskId: "b",
      decision: "denied",
      error: "backend unavailable",
      rollback: "restored",
    });
    expect(approveAllOutcome.failures).toHaveLength(2);
    expect(denyAllOutcome.failures).toHaveLength(2);
    expect(apply).toHaveBeenCalledTimes(6);
    expect(wails.taskApprove).toHaveBeenCalledTimes(3);
    expect(wails.taskDeny).toHaveBeenCalledTimes(3);
    expect(push).toHaveBeenCalledTimes(4);
    expect(push.mock.calls.map(([kind]) => kind)).toEqual(["error", "error", "error", "error"]);
    expect(useTaskStore.getState().tasks.a.status).toBe("pending_confirmation");
    expect(useTaskStore.getState().tasks.a.gateDecision).toBeFalsy();
    expect(useTaskStore.getState().tasks.b.status).toBe("pending_confirmation");
    expect(useTaskStore.getState().tasks.b.gateDecision).toBeFalsy();
  });

  it("does not perform actions on mount, including StrictMode mount/cleanup/remount", async () => {
    const tasks = orderedTasks([
      ["a", makeTask("a", { gateDecision: "" })],
      ["b", makeTask("b", { gateDecision: "" })],
    ]);
    useTaskStore.setState({ tasks: { a: tasks.a, b: tasks.b }, order: ["a", "b"] });
    const apply = vi.fn(originalApplyGateDecision);
    useTaskStore.setState({ applyGateDecision: apply as never });
    const approve = vi.spyOn(wails, "taskApprove").mockResolvedValue(undefined);
    const deny = vi.spyOn(wails, "taskDeny").mockResolvedValue(undefined);
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(React.StrictMode, null, children);

    const { result, unmount } = renderHook(() => useSecurityGateActions(tasks), { wrapper });

    expect(result.current.pendingGates.map((t) => t.id)).toEqual(["a", "b"]);
    expect(apply).not.toHaveBeenCalled();
    expect(approve).not.toHaveBeenCalled();
    expect(deny).not.toHaveBeenCalled();

    await act(async () => {
      await result.current.handleApprove("a");
    });
    expect(apply).toHaveBeenCalledTimes(1);
    expect(approve).toHaveBeenCalledWith("a");
    unmount();
  });
});
