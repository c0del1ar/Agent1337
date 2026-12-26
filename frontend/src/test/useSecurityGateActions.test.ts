import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, renderHook } from "@testing-library/react";
import { useSecurityGateActions } from "../app/security/useSecurityGateActions";
import { useTaskStore } from "../stores/taskStore";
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

let originalApplyGateDecision: TaskDTO extends never ? never : ReturnType<typeof useTaskStore.getState>["applyGateDecision"];

beforeEach(() => {
  vi.restoreAllMocks();
  originalApplyGateDecision = useTaskStore.getState().applyGateDecision;
});

afterEach(() => {
  useTaskStore.setState({ applyGateDecision: originalApplyGateDecision });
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

  it("updates pending gates and bulk actions when the task collection changes", () => {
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
    rerender({ tasks: next });

    expect(result.current.pendingGates.map((t) => t.id)).toEqual(["c", "d"]);

    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}`);
    });
    const approve = vi.fn(async (id: string) => {
      order.push(`api:approve:${id}`);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskApprove").mockImplementation(approve);

    act(() => result.current.handleApproveAll());

    expect(order).toEqual([
      "apply:c:approved",
      "api:approve:c",
      "apply:d:approved",
      "api:approve:d",
    ]);
  });
});

describe("useSecurityGateActions — individual actions", () => {
  it("applies the local approved decision before invoking taskApprove", () => {
    const tasks = orderedTasks([["a", makeTask("a", { gateDecision: "" })]]);
    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}`);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskApprove").mockImplementation(async (id) => {
      order.push(`api:approve:${id}`);
    });

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    act(() => result.current.handleApprove("a"));

    expect(order).toEqual(["apply:a:approved", "api:approve:a"]);
    expect(apply).toHaveBeenCalledWith({ taskId: "a", decision: "approved" });
    expect(wails.taskApprove).toHaveBeenCalledWith("a");
  });

  it("applies the local denied decision with denied_by_user before invoking taskDeny", () => {
    const tasks = orderedTasks([["a", makeTask("a", { gateDecision: "" })]]);
    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string; reason?: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}:${decision.reason}`);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskDeny").mockImplementation(async (id, reason) => {
      order.push(`api:deny:${id}:${reason}`);
    });

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    act(() => result.current.handleDeny("a"));

    expect(order).toEqual(["apply:a:denied:denied_by_user", "api:deny:a:denied_by_user"]);
    expect(apply).toHaveBeenCalledWith({
      taskId: "a",
      decision: "denied",
      reason: "denied_by_user",
    });
    expect(wails.taskDeny).toHaveBeenCalledWith("a", "denied_by_user");
  });
});

describe("useSecurityGateActions — bulk actions", () => {
  it("approves every pending gate sequentially in original order", () => {
    const tasks = orderedTasks([
      ["z", makeTask("z", { gateDecision: "" })],
      ["a", makeTask("a", { status: "running" })],
      ["m", makeTask("m", { gateDecision: "" })],
      ["k", makeTask("k", { status: "pending_confirmation", gateDecision: "approved" })],
    ]);
    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}`);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskApprove").mockImplementation(async (id) => {
      order.push(`api:approve:${id}`);
    });

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    act(() => result.current.handleApproveAll());

    expect(order).toEqual([
      "apply:z:approved",
      "api:approve:z",
      "apply:m:approved",
      "api:approve:m",
    ]);
    expect(wails.taskApprove).toHaveBeenCalledTimes(2);
  });

  it("denies every pending gate sequentially in original order", () => {
    const tasks = orderedTasks([
      ["z", makeTask("z", { gateDecision: "" })],
      ["a", makeTask("a", { status: "running" })],
      ["m", makeTask("m", { gateDecision: "" })],
    ]);
    const order: string[] = [];
    const apply = vi.fn((decision: { taskId: string; decision: string; reason?: string }) => {
      order.push(`apply:${decision.taskId}:${decision.decision}:${decision.reason}`);
    });
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskDeny").mockImplementation(async (id, reason) => {
      order.push(`api:deny:${id}:${reason}`);
    });

    const { result } = renderHook(() => useSecurityGateActions(tasks));
    act(() => result.current.handleDenyAll());

    expect(order).toEqual([
      "apply:z:denied:denied_by_user",
      "api:deny:z:denied_by_user",
      "apply:m:denied:denied_by_user",
      "api:deny:m:denied_by_user",
    ]);
    expect(wails.taskDeny).toHaveBeenCalledTimes(2);
  });

  it("performs no actions when there are no pending gates", () => {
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

    act(() => {
      result.current.handleApproveAll();
      result.current.handleDenyAll();
    });

    expect(apply).not.toHaveBeenCalled();
    expect(approve).not.toHaveBeenCalled();
    expect(deny).not.toHaveBeenCalled();
  });
});

describe("useSecurityGateActions — errors, rerenders, and StrictMode", () => {
  it("swallows individual and bulk API rejections without throwing", async () => {
    const tasks = orderedTasks([
      ["a", makeTask("a", { gateDecision: "" })],
      ["b", makeTask("b", { gateDecision: "" })],
    ]);
    const apply = vi.fn();
    useTaskStore.setState({ applyGateDecision: apply as never });
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("backend unavailable"));
    vi.spyOn(wails, "taskDeny").mockRejectedValue(new Error("backend unavailable"));

    const { result } = renderHook(() => useSecurityGateActions(tasks));

    expect(() => act(() => result.current.handleApprove("a"))).not.toThrow();
    expect(() => act(() => result.current.handleDeny("b"))).not.toThrow();
    expect(() => act(() => result.current.handleApproveAll())).not.toThrow();
    expect(() => act(() => result.current.handleDenyAll())).not.toThrow();
    await act(async () => {
      await Promise.resolve();
    });

    expect(apply).toHaveBeenCalledTimes(6);
    expect(wails.taskApprove).toHaveBeenCalledTimes(3);
    expect(wails.taskDeny).toHaveBeenCalledTimes(3);
  });

  it("does not perform actions on mount, including StrictMode mount/cleanup/remount", () => {
    const tasks = orderedTasks([
      ["a", makeTask("a", { gateDecision: "" })],
      ["b", makeTask("b", { gateDecision: "" })],
    ]);
    const apply = vi.fn();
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

    act(() => result.current.handleApprove("a"));
    expect(apply).toHaveBeenCalledTimes(1);
    expect(approve).toHaveBeenCalledWith("a");
    unmount();
  });
});
