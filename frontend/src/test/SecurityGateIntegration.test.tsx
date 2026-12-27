import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ApprovalInboxModal } from "../components/ApprovalInboxModal";
import { OperationsApprovals } from "../components/OperationsApprovals";
import { TaskCard } from "../components/TaskCard";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { TaskSidebar } from "../components/TaskSidebar";
import { ZCodeToolRow } from "../components/chat/ZCodeToolRow";
import { useSecurityGateActions } from "../app/security/useSecurityGateActions";
import { isGateDecisionPending } from "../app/security/gateDecisionCoordinator";
import { useTaskStore } from "../stores/taskStore";
import { useChatStore } from "../stores/chatStore";
import { useToastStore } from "../stores/toastStore";
import * as wails from "../lib/wails";
import type { TaskDTO } from "../lib/wails";

function gateTask(id: string, overrides: Partial<TaskDTO> = {}): TaskDTO {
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
    gateReason: "Shell command needs approval.",
    gateSubject: "echo hi",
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

function InboxHarness({ tasks }: { tasks: TaskDTO[] }) {
  const actions = useSecurityGateActions(Object.fromEntries(tasks.map((t) => [t.id, t])));
  return (
    <ApprovalInboxModal
      open
      onClose={vi.fn()}
      pendingTasks={actions.pendingGates}
      onApprove={(id) => void actions.handleApprove(id)}
      onDeny={(id) => void actions.handleDeny(id)}
      onApproveAll={() => void actions.handleApproveAll()}
      onDenyAll={() => void actions.handleDenyAll()}
      onApproveMany={(ids) => void actions.handleApproveMany(ids)}
      onDenyMany={(ids) => void actions.handleDenyMany(ids)}
      onOpenDetails={vi.fn()}
    />
  );
}

function CardHarness({ taskId }: { taskId: string }) {
  const task = useTaskStore((s) => s.tasks[taskId]);
  const activity = useTaskStore((s) => s.activity[taskId]);
  if (!task) return null;
  return <TaskCard task={task} activity={activity ?? []} onDetails={vi.fn()} />;
}

beforeEach(() => {
  vi.restoreAllMocks();
  useTaskStore.setState({ tasks: {}, order: [], activity: {} });
  useToastStore.getState().clear();
  useChatStore.getState().reset();
  useChatStore.setState({ activeConvId: "c1", conversations: [] });
});

afterEach(() => {
  useTaskStore.setState({ tasks: {}, order: [], activity: {} });
  useToastStore.getState().clear();
  useChatStore.getState().reset();
  vi.restoreAllMocks();
});

describe("security gate integration", () => {
  it("ApprovalInbox individual approval and bulk approval overlap without a second backend call", async () => {
    const t1 = gateTask("t1");
    const t2 = gateTask("t2", { tool: "port_scan", gateLevel: "low" });
    seed(t1, t2);
    const api1 = deferred<void>();
    const approve = vi.spyOn(wails, "taskApprove").mockImplementation((id) =>
      id === "t1" ? api1.promise : Promise.resolve(),
    );

    render(<InboxHarness tasks={[t1, t2]} />);

    fireEvent.click(screen.getAllByRole("button", { name: "[a] Approve" })[0]);
    await waitFor(() => expect(approve).toHaveBeenCalledWith("t1"));
    expect(isGateDecisionPending("t1")).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: /✓ Approve All/ }));
    await waitFor(() => expect(approve).toHaveBeenCalledWith("t2"));
    expect(approve.mock.calls.map(([id]) => id)).toEqual(["t1", "t2"]);
    expect(wails.taskApprove).toHaveBeenCalledTimes(2);

    api1.resolve(undefined);
    await waitFor(() => expect(isGateDecisionPending("t1")).toBe(false));
    expect(useTaskStore.getState().tasks.t1.gateDecision).toBe("approved");
    expect(useTaskStore.getState().tasks.t2.gateDecision).toBe("approved");
  });

  it("ApprovalInbox bulk approval reports partial failures and keeps failed tasks pending", async () => {
    const t1 = gateTask("t1");
    const t2 = gateTask("t2", { tool: "port_scan", gateLevel: "low" });
    seed(t1, t2);
    const approve = vi.spyOn(wails, "taskApprove").mockImplementation((id) =>
      id === "t1" ? Promise.resolve() : Promise.reject(new Error("backend unavailable")),
    );
    vi.spyOn(wails, "taskGet").mockRejectedValue(new Error("refetch unavailable"));

    render(<InboxHarness tasks={[t1, t2]} />);
    fireEvent.click(screen.getByRole("button", { name: /✓ Approve All/ }));

    await waitFor(() => expect(approve).toHaveBeenCalledTimes(2));
    await waitFor(() =>
      expect(useToastStore.getState().toasts.some((t) => t.message === "Could not approve 1 of 2 gates")).toBe(
        true,
      ),
    );

    expect(useTaskStore.getState().tasks.t1.gateDecision).toBe("approved");
    expect(useTaskStore.getState().tasks.t2.status).toBe("pending_confirmation");
    expect(useTaskStore.getState().tasks.t2.gateDecision).toBeUndefined();
    expect(isGateDecisionPending("t1")).toBe(false);
    expect(isGateDecisionPending("t2")).toBe(false);
  });

  it("ApprovalInbox high-risk confirmation still requires a second Shift+A", async () => {
    const danger = gateTask("danger");
    seed(danger);
    const api = deferred<void>();
    const approve = vi.spyOn(wails, "taskApprove").mockReturnValue(api.promise);

    render(<InboxHarness tasks={[danger]} />);

    fireEvent.keyDown(window, { key: "A", shiftKey: true });
    expect(approve).not.toHaveBeenCalled();
    expect(screen.getByRole("alert").textContent).toContain("require confirmation");

    fireEvent.keyDown(window, { key: "A", shiftKey: true });
    expect(approve).toHaveBeenCalledWith("danger");
    expect(useTaskStore.getState().tasks.danger.gateDecision).toBe("approved");

    api.resolve(undefined);
    await waitFor(() => expect(isGateDecisionPending("danger")).toBe(false));
  });

  it("TaskDetailDrawer reports rejection and applies authoritative reconciliation", async () => {
    const gate = gateTask("t_gate");
    seed(gate);
    const get = vi
      .spyOn(wails, "taskGet")
      .mockResolvedValueOnce(gate)
      .mockResolvedValueOnce(gateTask("t_gate", { status: "queued", gateDecision: "approved" }));
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("already approved"));

    render(<TaskDetailDrawer taskId="t_gate" onClose={vi.fn()} />);
    await waitFor(() => expect(get).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("button", { name: "Run anyway unconfined" }));

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not approve Shell Run"),
    );
    expect(get).toHaveBeenCalledTimes(2);
    expect(useTaskStore.getState().tasks.t_gate.gateDecision).toBe("approved");
    expect(useTaskStore.getState().tasks.t_gate.status).toBe("queued");
    expect(isGateDecisionPending("t_gate")).toBe(false);
  });

  it("TaskCard reports rejection and applies authoritative reconciliation", async () => {
    const gate = gateTask("t_card");
    seed(gate);
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("already approved"));
    vi.spyOn(wails, "taskGet").mockResolvedValue(
      gateTask("t_card", { status: "queued", gateDecision: "approved" }),
    );

    render(<CardHarness taskId="t_card" />);
    fireEvent.click(screen.getByRole("button", { name: "Run anyway unconfined" }));

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not approve Shell Run"),
    );
    expect(useTaskStore.getState().tasks.t_card.gateDecision).toBe("approved");
    expect(useTaskStore.getState().tasks.t_card.status).toBe("queued");
    expect(isGateDecisionPending("t_card")).toBe(false);
  });

  it("TaskSidebar exposes optimistic busy state and rolls back with an error on failure", async () => {
    const gate = gateTask("t_side", {
      conversationId: "c1",
      tool: "shell_run",
      gateSubject: "echo hi",
    });
    seed(gate);
    const api = deferred<void>();
    const approve = vi.spyOn(wails, "taskApprove").mockReturnValue(api.promise);
    vi.spyOn(wails, "taskGet").mockRejectedValue(new Error("refetch unavailable"));

    render(<TaskSidebar embedded onOpenTask={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Allow" }));

    expect(approve).toHaveBeenCalledWith("t_side");
    expect(isGateDecisionPending("t_side")).toBe(true);
    expect(useTaskStore.getState().tasks.t_side.gateDecision).toBe("approved");
    expect(useTaskStore.getState().tasks.t_side.status).toBe("queued");

    api.reject(new Error("backend unavailable"));

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not approve Shell Run"),
    );
    expect(isGateDecisionPending("t_side")).toBe(false);
    expect(useTaskStore.getState().tasks.t_side.status).toBe("pending_confirmation");
    expect(useTaskStore.getState().tasks.t_side.gateDecision).toBeUndefined();
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
  });

  it("ZCodeToolRow exposes optimistic busy state and rolls back with an error on failure", async () => {
    const gate = gateTask("t_tool", { tool: "cookie_audit" });
    seed(gate);
    const api = deferred<void>();
    const deny = vi.spyOn(wails, "taskDeny").mockReturnValue(api.promise);
    vi.spyOn(wails, "taskGet").mockRejectedValue(new Error("refetch unavailable"));

    render(
      <ZCodeToolRow
        call={{ id: "c1", name: "cookie_audit" }}
        result={{ id: "c1", status: "pending_confirmation", taskId: "t_tool" }}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Deny" }));

    expect(deny).toHaveBeenCalledWith("t_tool", "denied_by_user");
    expect(isGateDecisionPending("t_tool")).toBe(true);
    expect(useTaskStore.getState().tasks.t_tool.gateDecision).toBe("denied");
    expect(useTaskStore.getState().tasks.t_tool.status).toBe("canceled");

    api.reject(new Error("backend unavailable"));

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not deny Cookie Audit"),
    );
    expect(isGateDecisionPending("t_tool")).toBe(false);
    expect(useTaskStore.getState().tasks.t_tool.status).toBe("pending_confirmation");
    expect(useTaskStore.getState().tasks.t_tool.gateDecision).toBeUndefined();
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
  });

  it("OperationsApprovals shows an error and rolls back when both API and taskGet fail", async () => {
    const gate = gateTask("t_ops");
    seed(gate);
    const api = deferred<void>();
    const approve = vi.spyOn(wails, "taskApprove").mockReturnValue(api.promise);
    vi.spyOn(wails, "taskGet").mockRejectedValue(new Error("refetch unavailable"));

    render(<OperationsApprovals onOpenTask={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));

    expect(approve).toHaveBeenCalledWith("t_ops");
    expect(isGateDecisionPending("t_ops")).toBe(true);

    api.reject(new Error("backend unavailable"));

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("backend unavailable"),
    );
    expect(isGateDecisionPending("t_ops")).toBe(false);
    expect(useTaskStore.getState().tasks.t_ops.status).toBe("pending_confirmation");
    expect(useTaskStore.getState().tasks.t_ops.gateDecision).toBeUndefined();
    expect(screen.getByRole("button", { name: "Approve" })).toBeTruthy();
  });

  it("OperationsApprovals keeps live progress, rolls back, and shows error when taskGet is stale", async () => {
    const gate = gateTask("t_ops_stale", { counters: { found: 1 } });
    seed(gate);
    vi.spyOn(wails, "taskApprove").mockRejectedValue(new Error("backend unavailable"));

    let signalGet!: () => void;
    const getCalled = new Promise<void>((resolve) => {
      signalGet = resolve;
    });
    const get = deferred<TaskDTO | null>();
    vi.spyOn(wails, "taskGet").mockImplementation(() => {
      signalGet();
      return get.promise;
    });

    render(<OperationsApprovals onOpenTask={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    await getCalled;

    useTaskStore.getState().applyProgress({
      taskId: "t_ops_stale",
      done: 4,
      total: 9,
      counters: { found: 2 },
    });

    await act(async () => {
      get.resolve(gateTask("t_ops_stale", { counters: { stale: 1 } }));
      await Promise.resolve();
    });

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("backend unavailable"),
    );
    const task = useTaskStore.getState().tasks.t_ops_stale;
    expect(task.done).toBe(4);
    expect(task.total).toBe(9);
    expect(task.counters).toEqual({ found: 2 });
    expect(task.status).toBe("pending_confirmation");
    expect(task.gateDecision).toBeUndefined();
    expect(isGateDecisionPending("t_ops_stale")).toBe(false);
    expect(screen.getByRole("button", { name: "Approve" })).toBeTruthy();
  });

  it("different surfaces deciding the same task concurrently issue only one backend request", async () => {
    const gate = gateTask("t_shared");
    seed(gate);
    const api = deferred<void>();
    const approve = vi.spyOn(wails, "taskApprove").mockReturnValue(api.promise);
    const deny = vi.spyOn(wails, "taskDeny").mockResolvedValue(undefined);

    render(
      <>
        <InboxHarness tasks={[gate]} />
        <TaskCard task={gate} activity={[]} onDetails={vi.fn()} />
      </>,
    );

    fireEvent.click(screen.getByRole("button", { name: "[a] Approve" }));
    await waitFor(() => expect(approve).toHaveBeenCalledWith("t_shared"));

    act(() => {
      fireEvent.click(screen.getByTestId("deny-t_shared"));
    });

    expect(approve).toHaveBeenCalledTimes(1);
    expect(deny).not.toHaveBeenCalled();
    expect(isGateDecisionPending("t_shared")).toBe(true);

    api.resolve(undefined);
    await waitFor(() => expect(isGateDecisionPending("t_shared")).toBe(false));
    expect(useTaskStore.getState().tasks.t_shared.gateDecision).toBe("approved");
  });
});
