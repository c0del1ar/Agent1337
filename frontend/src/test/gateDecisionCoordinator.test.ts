import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  decideGateBatch,
  decideTaskGate,
  getPendingGateDecision,
  isGateDecisionPending,
} from "../app/security/gateDecisionCoordinator";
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
    gateLevel: "high",
    gateReason: "needs approval",
    ...overrides,
  };
}

function seed(...tasks: TaskDTO[]): void {
  useTaskStore.setState({
    tasks: Object.fromEntries(tasks.map((t) => [t.id, t])),
    order: tasks.map((t) => t.id),
  });
}

function deferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

beforeEach(() => {
  vi.restoreAllMocks();
  useTaskStore.setState({ tasks: {}, order: [] });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("gate decision coordinator", () => {
  it("1. succeeds an approve with an optimistic state and releases the guard", async () => {
    seed(makeTask("t1"));
    const api = deferred<void>();
    const approve = vi.spyOn(wails, "taskApprove").mockReturnValue(api.promise);

    const pending = decideTaskGate("t1", "approved");
    expect(isGateDecisionPending("t1")).toBe(true);
    expect(getPendingGateDecision("t1")).toBe("approved");
    expect(useTaskStore.getState().tasks.t1.gateDecision).toBe("approved");
    expect(useTaskStore.getState().tasks.t1.status).toBe("queued");

    api.resolve(undefined);
    await expect(pending).resolves.toEqual({
      status: "accepted",
      taskId: "t1",
      decision: "approved",
    });
    expect(approve).toHaveBeenCalledTimes(1);
    expect(approve).toHaveBeenCalledWith("t1");
    expect(isGateDecisionPending("t1")).toBe(false);
    expect(useTaskStore.getState().tasks.t1.gateDecision).toBe("approved");
  });

  it("2. succeeds a deny with denied_by_user and releases the guard", async () => {
    seed(makeTask("t1"));
    const api = deferred<void>();
    const deny = vi.spyOn(wails, "taskDeny").mockReturnValue(api.promise);

    const pending = decideTaskGate("t1", "denied");
    expect(isGateDecisionPending("t1")).toBe(true);
    expect(getPendingGateDecision("t1")).toBe("denied");
    expect(useTaskStore.getState().tasks.t1.gateDecision).toBe("denied");
    expect(useTaskStore.getState().tasks.t1.status).toBe("canceled");
    expect(useTaskStore.getState().tasks.t1.failReason).toBe("denied_by_user");

    api.resolve(undefined);
    await expect(pending).resolves.toEqual({
      status: "accepted",
      taskId: "t1",
      decision: "denied",
    });
    expect(deny).toHaveBeenCalledTimes(1);
    expect(deny).toHaveBeenCalledWith("t1", "denied_by_user");
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("3. rejects an approve and applies the authoritative taskGet state", async () => {
    seed(makeTask("t1"));
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("already decided"));
    const fresh = makeTask("t1", { status: "queued", gateDecision: "approved" });
    const get = vi.spyOn(wails, "taskGet").mockResolvedValue(fresh);

    const outcome = await decideTaskGate("t1", "approved");

    expect(get).toHaveBeenCalledWith("t1");
    expect(outcome).toEqual({
      status: "rejected",
      taskId: "t1",
      decision: "approved",
      error: "already decided",
      reconciled: true,
    });
    const task = useTaskStore.getState().tasks.t1;
    expect(task.gateDecision).toBe("approved");
    expect(task.status).toBe("queued");
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("4. rejects a deny and applies the authoritative taskGet state", async () => {
    seed(makeTask("t1"));
    vi.spyOn(wails, "taskDeny").mockRejectedValue(new Error("already denied"));
    const fresh = makeTask("t1", {
      status: "canceled",
      gateDecision: "denied",
      failReason: "approval_timeout",
    });
    const get = vi.spyOn(wails, "taskGet").mockResolvedValue(fresh);

    const outcome = await decideTaskGate("t1", "denied");

    expect(get).toHaveBeenCalledWith("t1");
    expect(outcome).toEqual({
      status: "rejected",
      taskId: "t1",
      decision: "denied",
      error: "already denied",
      reconciled: true,
    });
    const task = useTaskStore.getState().tasks.t1;
    expect(task.gateDecision).toBe("denied");
    expect(task.status).toBe("canceled");
    expect(task.failReason).toBe("approval_timeout");
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("5. restores the previous task when the decision and refetch both fail", async () => {
    const previous = makeTask("t1", { done: 1, total: 4, counters: { found: 1 } });
    seed(previous);
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("backend unavailable"));
    vi.spyOn(wails, "taskGet").mockRejectedValue(new Error("refetch unavailable"));

    const outcome = await decideTaskGate("t1", "approved");

    expect(outcome).toEqual({
      status: "reconciliation_failed",
      taskId: "t1",
      decision: "approved",
      error: "backend unavailable",
      rollback: "restored",
    });
    expect(useTaskStore.getState().tasks.t1).toEqual(previous);
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("5b. removes an optimistic placeholder when rolling back a task absent from the store", async () => {
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("backend unavailable"));
    vi.spyOn(wails, "taskGet").mockResolvedValue(null);

    const outcome = await decideTaskGate("missing", "approved");

    expect(outcome).toMatchObject({
      status: "reconciliation_failed",
      taskId: "missing",
      rollback: "restored",
    });
    expect(useTaskStore.getState().tasks.missing).toBeUndefined();
    expect(useTaskStore.getState().order).not.toContain("missing");
  });

  it("6. sends only one backend call for duplicate approve requests", async () => {
    seed(makeTask("t1"));
    const api = deferred<void>();
    const approve = vi.spyOn(wails, "taskApprove").mockReturnValue(api.promise);

    const first = decideTaskGate("t1", "approved");
    const duplicate = await decideTaskGate("t1", "approved");

    expect(duplicate).toEqual({ status: "pending", taskId: "t1", decision: "approved" });
    expect(approve).toHaveBeenCalledTimes(1);

    api.resolve(undefined);
    await expect(first).resolves.toEqual({
      status: "accepted",
      taskId: "t1",
      decision: "approved",
    });
  });

  it("7. sends only one backend call for conflicting approve/deny requests", async () => {
    seed(makeTask("t1"));
    const api = deferred<void>();
    const approve = vi.spyOn(wails, "taskApprove").mockReturnValue(api.promise);
    const deny = vi.spyOn(wails, "taskDeny").mockResolvedValue(undefined);

    const first = decideTaskGate("t1", "approved");
    const conflict = await decideTaskGate("t1", "denied");

    expect(conflict).toEqual({ status: "pending", taskId: "t1", decision: "approved" });
    expect(approve).toHaveBeenCalledTimes(1);
    expect(deny).not.toHaveBeenCalled();

    api.resolve(undefined);
    await expect(first).resolves.toMatchObject({ status: "accepted", decision: "approved" });
  });

  it("8. processes different tasks independently while one is pending", async () => {
    seed(makeTask("a"), makeTask("b"));
    const apiA = deferred<void>();
    vi.spyOn(wails, "taskApprove").mockReturnValue(apiA.promise);
    vi.spyOn(wails, "taskDeny").mockResolvedValue(undefined);

    const pendingA = decideTaskGate("a", "approved");
    const outcomeB = await decideTaskGate("b", "denied");

    expect(outcomeB).toEqual({ status: "accepted", taskId: "b", decision: "denied" });
    expect(isGateDecisionPending("a")).toBe(true);
    expect(isGateDecisionPending("b")).toBe(false);
    expect(useTaskStore.getState().tasks.b.gateDecision).toBe("denied");

    apiA.resolve(undefined);
    await expect(pendingA).resolves.toMatchObject({ status: "accepted", taskId: "a" });
  });

  it("9. preserves a matching authoritative event that arrives before the API resolves", async () => {
    seed(makeTask("t1"));
    const api = deferred<void>();
    vi.spyOn(wails, "taskApprove").mockReturnValue(api.promise);

    const pending = decideTaskGate("t1", "approved");
    useTaskStore.getState().applyGateDecision({
      taskId: "t1",
      decision: "approved",
    });
    useTaskStore.getState().applyStatus({ taskId: "t1", status: "queued", failReason: "" });

    api.resolve(undefined);
    const outcome = await pending;

    expect(outcome).toEqual({ status: "accepted", taskId: "t1", decision: "approved" });
    const task = useTaskStore.getState().tasks.t1;
    expect(task.gateDecision).toBe("approved");
    expect(task.status).toBe("queued");
    expect(task.failReason).toBeFalsy();
  });

  it("10. preserves a conflicting authoritative event when the optimistic request is rejected", async () => {
    seed(makeTask("t1"));
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("already denied"));
    vi.spyOn(wails, "taskGet").mockRejectedValue(new Error("refetch unavailable"));

    const pending = decideTaskGate("t1", "approved");
    useTaskStore.getState().applyGateDecision({
      taskId: "t1",
      decision: "denied",
      reason: "approval_timeout",
    });

    const outcome = await pending;

    expect(outcome).toMatchObject({
      status: "reconciliation_failed",
      taskId: "t1",
      decision: "approved",
      rollback: "preserved",
    });
    const task = useTaskStore.getState().tasks.t1;
    expect(task.gateDecision).toBe("denied");
    expect(task.status).toBe("canceled");
    expect(task.failReason).toBe("approval_timeout");
  });

  it("11. rollback cannot overwrite a newer task update", async () => {
    const previous = makeTask("t1", { status: "pending_confirmation" });
    seed(previous);
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("backend unavailable"));
    vi.spyOn(wails, "taskGet").mockRejectedValue(new Error("refetch unavailable"));

    const pending = decideTaskGate("t1", "approved");
    useTaskStore.getState().applyProgress({
      taskId: "t1",
      done: 7,
      total: 10,
      counters: { found: 3 },
    });

    const outcome = await pending;

    expect(outcome).toMatchObject({
      status: "reconciliation_failed",
      rollback: "restored",
    });
    const task = useTaskStore.getState().tasks.t1;
    expect(task.done).toBe(7);
    expect(task.total).toBe(10);
    expect(task.counters).toEqual({ found: 3 });
    expect(task.gateDecision).toBeUndefined();
    expect(task.status).toBe("pending_confirmation");
  });

  it("12. releases in-flight state after both success and failure", async () => {
    seed(makeTask("ok"), makeTask("fail"));
    const okApi = deferred<void>();
    vi.spyOn(wails, "taskApprove").mockReturnValueOnce(okApi.promise);
    vi.spyOn(wails, "taskDeny").mockRejectedValueOnce(new Error("backend unavailable"));
    vi.spyOn(wails, "taskGet").mockRejectedValueOnce(new Error("refetch unavailable"));

    const okPending = decideTaskGate("ok", "approved");
    const failPending = decideTaskGate("fail", "denied");
    expect(isGateDecisionPending("ok")).toBe(true);
    expect(isGateDecisionPending("fail")).toBe(true);

    okApi.resolve(undefined);
    await okPending;
    expect(isGateDecisionPending("ok")).toBe(false);
    expect(getPendingGateDecision("ok")).toBeNull();

    await failPending;
    expect(isGateDecisionPending("fail")).toBe(false);
    expect(getPendingGateDecision("fail")).toBeNull();
  });

  it("A. rolls back optimistic fields when taskGet resolves stale after a live progress update", async () => {
    const previous = makeTask("t1", { counters: { found: 1 } });
    seed(previous);
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("backend unavailable"));

    let signalGet!: () => void;
    const getCalled = new Promise<void>((resolve) => {
      signalGet = resolve;
    });
    const get = deferred<TaskDTO | null>();
    const getSpy = vi.spyOn(wails, "taskGet").mockImplementation(() => {
      signalGet();
      return get.promise;
    });

    const pending = decideTaskGate("t1", "approved");
    await getCalled;
    expect(getSpy).toHaveBeenCalledWith("t1");

    useTaskStore.getState().applyProgress({
      taskId: "t1",
      done: 7,
      total: 10,
      counters: { found: 2 },
    });
    useTaskStore.getState().applyCounters({
      taskId: "t1",
      counters: { found: 3 },
    });

    const stale = makeTask("t1", {
      gateLevel: "low",
      counters: { stale: 1 },
      done: 1,
      total: 2,
    });
    get.resolve(stale);

    const outcome = await pending;

    expect(outcome).toEqual({
      status: "rejected",
      taskId: "t1",
      decision: "approved",
      error: "backend unavailable",
      reconciled: false,
    });
    expect(getSpy).toHaveBeenCalledTimes(1);
    const task = useTaskStore.getState().tasks.t1;
    expect(task.done).toBe(7);
    expect(task.total).toBe(10);
    expect(task.counters).toEqual({ found: 3 });
    expect(task.gateDecision).toBeUndefined();
    expect(task.status).toBe("pending_confirmation");
    expect(task.failReason).toBeUndefined();
    expect(task.gateLevel).toBe("high");
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("A2. restores denial fields when a stale taskGet resolves after a live update", async () => {
    const previous = makeTask("t1", { counters: { found: 1 } });
    seed(previous);
    vi.spyOn(wails, "taskDeny").mockRejectedValue(new Error("backend unavailable"));

    let signalGet!: () => void;
    const getCalled = new Promise<void>((resolve) => {
      signalGet = resolve;
    });
    const get = deferred<TaskDTO | null>();
    vi.spyOn(wails, "taskGet").mockImplementation(() => {
      signalGet();
      return get.promise;
    });

    const pending = decideTaskGate("t1", "denied");
    await getCalled;
    useTaskStore.getState().applyProgress({
      taskId: "t1",
      done: 4,
      total: 9,
      counters: { found: 2 },
    });
    get.resolve(makeTask("t1", { counters: { stale: 1 } }));

    const outcome = await pending;

    expect(outcome).toMatchObject({
      status: "rejected",
      taskId: "t1",
      decision: "denied",
      error: "backend unavailable",
      reconciled: false,
    });
    const task = useTaskStore.getState().tasks.t1;
    expect(task.done).toBe(4);
    expect(task.total).toBe(9);
    expect(task.counters).toEqual({ found: 2 });
    expect(task.gateDecision).toBeUndefined();
    expect(task.status).toBe("pending_confirmation");
    expect(task.failReason).toBeUndefined();
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("B. preserves a conflicting authoritative decision event while stale taskGet resolves", async () => {
    seed(makeTask("t1"));
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("already denied"));

    let signalGet!: () => void;
    const getCalled = new Promise<void>((resolve) => {
      signalGet = resolve;
    });
    const get = deferred<TaskDTO | null>();
    vi.spyOn(wails, "taskGet").mockImplementation(() => {
      signalGet();
      return get.promise;
    });

    const pending = decideTaskGate("t1", "approved");
    await getCalled;
    useTaskStore.getState().applyGateDecision({
      taskId: "t1",
      decision: "denied",
      reason: "approval_timeout",
    });
    get.resolve(makeTask("t1"));

    const outcome = await pending;

    expect(outcome).toEqual({
      status: "rejected",
      taskId: "t1",
      decision: "approved",
      error: "already denied",
      reconciled: false,
    });
    const task = useTaskStore.getState().tasks.t1;
    expect(task.gateDecision).toBe("denied");
    expect(task.status).toBe("canceled");
    expect(task.failReason).toBe("approval_timeout");
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("B2. preserves a matching authoritative decision event while stale taskGet resolves", async () => {
    seed(makeTask("t1"));
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("already approved"));

    let signalGet!: () => void;
    const getCalled = new Promise<void>((resolve) => {
      signalGet = resolve;
    });
    const get = deferred<TaskDTO | null>();
    vi.spyOn(wails, "taskGet").mockImplementation(() => {
      signalGet();
      return get.promise;
    });

    const pending = decideTaskGate("t1", "approved");
    await getCalled;
    useTaskStore.getState().applyGateDecision({
      taskId: "t1",
      decision: "approved",
    });
    get.resolve(makeTask("t1", { gateLevel: "low", counters: { stale: 1 } }));

    const outcome = await pending;

    expect(outcome).toEqual({
      status: "rejected",
      taskId: "t1",
      decision: "approved",
      error: "already approved",
      reconciled: false,
    });
    const task = useTaskStore.getState().tasks.t1;
    expect(task.gateDecision).toBe("approved");
    expect(task.status).toBe("queued");
    expect(task.failReason).toBeFalsy();
    expect(task.gateLevel).toBe("high");
    expect(task.counters).toEqual({});
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("C. applies the authoritative taskGet snapshot when no update arrives during reconciliation", async () => {
    seed(makeTask("t1"));
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("already approved"));

    let signalGet!: () => void;
    const getCalled = new Promise<void>((resolve) => {
      signalGet = resolve;
    });
    const get = deferred<TaskDTO | null>();
    vi.spyOn(wails, "taskGet").mockImplementation(() => {
      signalGet();
      return get.promise;
    });

    const pending = decideTaskGate("t1", "approved");
    await getCalled;
    get.resolve(
      makeTask("t1", {
        status: "queued",
        gateDecision: "approved",
        counters: { fresh: 1 },
      }),
    );

    const outcome = await pending;

    expect(outcome).toEqual({
      status: "rejected",
      taskId: "t1",
      decision: "approved",
      error: "already approved",
      reconciled: true,
    });
    const task = useTaskStore.getState().tasks.t1;
    expect(task.status).toBe("queued");
    expect(task.gateDecision).toBe("approved");
    expect(task.counters).toEqual({ fresh: 1 });
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("D. reports the actual rollback result on an unexpected synchronous taskGet failure", async () => {
    const previous = makeTask("t1", { counters: { found: 1 } });
    seed(previous);
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("backend unavailable"));
    vi.spyOn(wails, "taskGet").mockImplementation(() => {
      throw new Error("taskGet exploded");
    });

    const outcome = await decideTaskGate("t1", "approved");

    expect(outcome).toEqual({
      status: "reconciliation_failed",
      taskId: "t1",
      decision: "approved",
      error: "taskGet exploded",
      rollback: "restored",
    });
    expect(useTaskStore.getState().tasks.t1).toEqual(previous);
    expect(isGateDecisionPending("t1")).toBe(false);
  });

  it("summarizes deterministic batch outcomes and skips tasks already in flight", async () => {
    seed(makeTask("a"), makeTask("b"), makeTask("c"));
    const apiA = deferred<void>();
    vi.spyOn(wails, "taskApprove").mockImplementation((id) => {
      if (id === "a") return apiA.promise;
      if (id === "b") return Promise.resolve();
      return Promise.reject(new Error("backend unavailable"));
    });
    vi.spyOn(wails, "taskGet").mockRejectedValue(new Error("refetch unavailable"));

    const pendingA = decideTaskGate("a", "approved");
    const batch = await decideGateBatch(["a", "b", "c"], "approved");

    expect(batch.outcomes.map((o) => o.taskId)).toEqual(["a", "b", "c"]);
    expect(batch.acceptedTaskIds).toEqual(["b"]);
    expect(batch.pendingTaskIds).toEqual(["a"]);
    expect(batch.failures).toEqual([
      { taskId: "c", error: "backend unavailable", status: "reconciliation_failed" },
    ]);
    expect(wails.taskApprove).toHaveBeenCalledTimes(3);

    apiA.resolve(undefined);
    await pendingA;
  });
});
