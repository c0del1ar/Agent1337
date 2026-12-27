import { beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { ResultRow, TaskDTO } from "../lib/wails";

function task(id: string, overrides: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id,
    tool: id === "t_a" ? "shell_run" : "cookie_audit",
    toolVersion: "1.0",
    status: "completed",
    workdir: "/tmp",
    createdAt: 100,
    counters: {},
    params: {},
    ...overrides,
  };
}

function resultRow(partial: Partial<ResultRow>): ResultRow {
  return { seq: 1, target: "10.0.0.1", state: "open", ...partial };
}

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason?: unknown) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

async function openTab(container: HTMLElement, label: string) {
  await waitFor(() => expect(container.querySelectorAll('[role="tab"]').length).toBeGreaterThan(0));
  const tab = Array.from(container.querySelectorAll('[role="tab"]')).find((el) =>
    el.textContent?.includes(label),
  ) as HTMLElement;
  await act(async () => {
    fireEvent.click(tab);
  });
}

beforeEach(() => {
  vi.restoreAllMocks();
  useTaskStore.setState({ tasks: {}, order: [], liveResults: {}, liveLogs: {} });
});

describe("TaskDetailDrawer task-switch lifecycle", () => {
  it("clears the previous task while loading a newly selected historical task", async () => {
    const taskA = task("t_a");
    const taskB = task("t_b");
    const bFetch = deferred<TaskDTO | null>();
    vi.spyOn(wails, "taskGet").mockImplementation((id) =>
      id === "t_b" ? bFetch.promise : Promise.resolve(taskA),
    );

    const { rerender } = render(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();

    rerender(<TaskDetailDrawer taskId="t_b" onClose={vi.fn()} />);
    expect(screen.queryByRole("dialog", { name: "Task detail shell_run" })).toBeNull();
    expect(screen.getByRole("dialog", { name: "Task detail" })).toBeTruthy();

    await act(async () => {
      bFetch.resolve(taskB);
      await Promise.resolve();
    });
    expect(await screen.findByRole("dialog", { name: "Task detail cookie_audit" })).toBeTruthy();
  });

  it("scopes gate busy and error state to the currently selected task", async () => {
    const taskA = task("t_a", { status: "pending_confirmation", gateLevel: "high" });
    const taskB = task("t_b", { status: "pending_confirmation", gateLevel: "high" });
    useTaskStore.setState({
      tasks: { t_a: taskA, t_b: taskB },
      order: ["t_a", "t_b"],
    });
    const approveA = deferred<void>();
    const denyB = deferred<void>();
    vi.spyOn(wails, "taskGet").mockImplementation(async (id) =>
      id === "t_a" ? taskA : taskB,
    );
    vi.spyOn(wails, "taskApprove").mockReturnValue(approveA.promise);
    vi.spyOn(wails, "taskDeny").mockReturnValue(denyB.promise);

    const { rerender } = render(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Run anyway unconfined" }));
    await waitFor(() => expect(wails.taskApprove).toHaveBeenCalledWith("t_a"));

    rerender(<TaskDetailDrawer taskId="t_b" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail cookie_audit" })).toBeTruthy();
    const denyButton = screen.getByRole("button", { name: "Deny and cancel task" });
    expect(denyButton).not.toBeDisabled();

    fireEvent.click(denyButton);
    await waitFor(() => expect(wails.taskDeny).toHaveBeenCalledWith("t_b", "denied_by_user"));

    await act(async () => {
      approveA.reject(new Error("A gate failed"));
      await Promise.resolve();
    });

    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText(/A gate failed/)).toBeNull();
    expect(useTaskStore.getState().tasks.t_b.status).toBe("canceled");

    await act(async () => {
      denyB.resolve(undefined);
      await Promise.resolve();
    });
    await waitFor(() => expect(wails.taskDeny).toHaveBeenCalledTimes(1));
  });

  it("ignores a stale gate reload after switching to another task", async () => {
    const taskA = task("t_a", { status: "pending_confirmation", gateLevel: "high" });
    const taskB = task("t_b");
    useTaskStore.setState({ tasks: { t_a: taskA }, order: ["t_a"] });
    const reloadA = deferred<TaskDTO | null>();
    let aCalls = 0;
    vi.spyOn(wails, "taskGet").mockImplementation((id) => {
      if (id === "t_b") return Promise.resolve(taskB);
      aCalls += 1;
      return aCalls === 1 ? Promise.resolve(taskA) : reloadA.promise;
    });
    vi.spyOn(wails, "taskApprove").mockResolvedValue(undefined);

    const { rerender } = render(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Run anyway unconfined" }));
    await waitFor(() => expect(wails.taskApprove).toHaveBeenCalledWith("t_a"));
    await waitFor(() => expect(aCalls).toBe(2));

    rerender(<TaskDetailDrawer taskId="t_b" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail cookie_audit" })).toBeTruthy();

    await act(async () => {
      reloadA.resolve({ ...taskA, status: "queued", gateDecision: "approved" });
      await Promise.resolve();
    });

    expect(screen.getByRole("dialog", { name: "Task detail cookie_audit" })).toBeTruthy();
    expect(screen.queryByRole("dialog", { name: "Task detail shell_run" })).toBeNull();
  });

  it("does not show a stale retry note in a different task drawer", async () => {
    const taskA = task("t_a");
    const taskB = task("t_b");
    useTaskStore.setState({
      tasks: { t_a: taskA, t_b: taskB },
      order: ["t_a", "t_b"],
    });
    const retry = deferred<Awaited<ReturnType<typeof wails.taskRetry>>>();
    vi.spyOn(wails, "taskGet").mockImplementation(async (id) =>
      id === "t_a" ? taskA : taskB,
    );
    vi.spyOn(wails, "taskRetry").mockReturnValue(retry.promise);

    const { rerender } = render(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Run again" }));
    await waitFor(() => expect(wails.taskRetry).toHaveBeenCalledWith("t_a"));

    rerender(<TaskDetailDrawer taskId="t_b" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail cookie_audit" })).toBeTruthy();
    await act(async () => {
      retry.resolve({ status: "ok", taskId: "t_new" } as never);
      await Promise.resolve();
    });

    expect(screen.queryByText(/Re-run submitted/)).toBeNull();
    expect(screen.getByRole("dialog", { name: "Task detail cookie_audit" })).toBeTruthy();
  });

  it("keeps only the current result scope when filters change", async () => {
    const t = task("t_a");
    useTaskStore.setState({ tasks: { t_a: t }, order: ["t_a"] });
    const stale = deferred<{ rows: ResultRow[]; total: number }>();
    const current = deferred<{ rows: ResultRow[]; total: number }>();
    const results = vi
      .spyOn(wails, "taskResults")
      .mockImplementationOnce(() => stale.promise)
      .mockImplementationOnce(() => current.promise);
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);

    const { container } = render(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    await openTab(container, "Results");
    await waitFor(() => expect(results).toHaveBeenCalledTimes(1));

    fireEvent.change(screen.getByLabelText("Search results"), {
      target: { value: "current" },
    });
    await act(async () => {
      stale.resolve({ rows: [resultRow({ seq: 1, target: "stale-host" })], total: 1 });
      await Promise.resolve();
    });
    expect(screen.queryByText("stale-host")).toBeNull();

    await waitFor(() => expect(results).toHaveBeenCalledTimes(2));
    await act(async () => {
      current.resolve({ rows: [resultRow({ seq: 2, target: "current-host" })], total: 1 });
      await Promise.resolve();
    });
    expect(await screen.findByText("current-host")).toBeTruthy();
    expect(screen.queryByText("stale-host")).toBeNull();
  });

  it("isolates results and logs requests when switching tasks", async () => {
    const taskA = task("t_a");
    const taskB = task("t_b");
    useTaskStore.setState({
      tasks: { t_a: taskA, t_b: taskB },
      order: ["t_a", "t_b"],
    });
    const staleResults = deferred<{ rows: ResultRow[]; total: number }>();
    const freshResults = deferred<{ rows: ResultRow[]; total: number }>();
    const results = vi.spyOn(wails, "taskResults").mockImplementation((id) =>
      id === "t_a" ? staleResults.promise : freshResults.promise,
    );
    const logs = vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);
    vi.spyOn(wails, "taskGet").mockImplementation(async (id) =>
      id === "t_a" ? taskA : taskB,
    );
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);

    const { container, rerender } = render(
      <TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />,
    );
    await openTab(container, "Results");
    await waitFor(() => expect(results).toHaveBeenCalledWith("t_a", 0, 50, expect.anything()));

    rerender(<TaskDetailDrawer taskId="t_b" onClose={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("dialog", { name: "Task detail cookie_audit" })).toBeTruthy(),
    );
    await waitFor(() => expect(results).toHaveBeenCalledWith("t_b", 0, 50, expect.anything()));

    await act(async () => {
      staleResults.resolve({ rows: [resultRow({ seq: 1, target: "task-a-host" })], total: 1 });
      await Promise.resolve();
    });
    expect(screen.queryByText("task-a-host")).toBeNull();

    await act(async () => {
      freshResults.resolve({ rows: [resultRow({ seq: 2, target: "task-b-host" })], total: 1 });
      await Promise.resolve();
    });
    expect(await screen.findByText("task-b-host")).toBeTruthy();
    expect(screen.queryByText("task-a-host")).toBeNull();

    await openTab(container, "Logs");
    await waitFor(() => expect(logs).toHaveBeenCalledWith("t_b", expect.any(Number)));
  });

  it("keeps only the newest PNG preview response", async () => {
    const t = task("t_a");
    useTaskStore.setState({ tasks: { t_a: t }, order: ["t_a"] });
    const first = deferred<string>();
    const second = deferred<string>();
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([
      { id: "f1", taskId: t.id, name: "a.png", path: "a.png", kind: "image", sizeBytes: 10, createdAt: 1 },
      { id: "f2", taskId: t.id, name: "b.png", path: "b.png", kind: "image", sizeBytes: 10, createdAt: 2 },
    ]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);
    const previews = vi
      .spyOn(wails, "artifactPreview")
      .mockImplementation((path) => (path === "a.png" ? first.promise : second.promise));

    const { container } = render(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    await openTab(container, "Files");
    await waitFor(() => expect(screen.getByText("a.png")).toBeTruthy());
    const buttons = screen.getAllByRole("button", { name: "Preview" });
    fireEvent.click(buttons[0]);
    fireEvent.click(buttons[1]);
    await waitFor(() => expect(previews).toHaveBeenCalledWith("b.png"));

    await act(async () => {
      second.resolve("data:image/png;base64,second");
      await Promise.resolve();
    });
    expect(await screen.findByAltText("Preview b.png")).toBeTruthy();

    await act(async () => {
      first.resolve("data:image/png;base64,first");
      await Promise.resolve();
    });
    expect(screen.getByAltText("Preview b.png")).toBeTruthy();
    expect(screen.queryByAltText("Preview a.png")).toBeNull();
  });


  it("ignores an older A reload completing after A → B → A and a newer A load", async () => {
    const taskA = task("t_a");
    const taskB = task("t_b");
    const oldReload = deferred<TaskDTO | null>();
    let aCalls = 0;
    vi.spyOn(wails, "taskGet").mockImplementation((id) => {
      if (id === "t_b") return Promise.resolve(taskB);
      aCalls += 1;
      if (aCalls === 1) return Promise.resolve(taskA);
      if (aCalls === 2) return oldReload.promise;
      return Promise.resolve(taskA);
    });
    const detectionSave = deferred<void>();
    vi.spyOn(wails, "taskSetDetection").mockReturnValue(detectionSave.promise);

    const { container, rerender } = render(
      <TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />,
    );
    expect(await screen.findByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();
    await openTab(container, "Detection");
    fireEvent.click(screen.getByRole("button", { name: "Save assessment" }));
    await waitFor(() => expect(wails.taskSetDetection).toHaveBeenCalledWith("t_a", "", "", ""));
    await act(async () => {
      detectionSave.resolve(undefined);
      await Promise.resolve();
    });
    await waitFor(() => expect(aCalls).toBe(2));

    rerender(<TaskDetailDrawer taskId="t_b" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail cookie_audit" })).toBeTruthy();
    rerender(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();
    expect(aCalls).toBe(3);

    await act(async () => {
      oldReload.resolve({ ...taskA, tool: "old_tool" });
      await Promise.resolve();
    });

    expect(screen.getByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();
    expect(screen.queryByRole("dialog", { name: "Task detail old_tool" })).toBeNull();
  });

  it("ignores an older A retry note after reopening A and starting a newer retry", async () => {
    const taskA = task("t_a");
    const taskB = task("t_b");
    const firstRetry = deferred<Awaited<ReturnType<typeof wails.taskRetry>>>();
    const secondRetry = deferred<Awaited<ReturnType<typeof wails.taskRetry>>>();
    vi.spyOn(wails, "taskGet").mockImplementation(async (id) =>
      id === "t_a" ? taskA : taskB,
    );
    vi.spyOn(wails, "taskRetry")
      .mockReturnValueOnce(firstRetry.promise)
      .mockReturnValueOnce(secondRetry.promise);

    const { rerender } = render(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Run again" }));
    await waitFor(() => expect(wails.taskRetry).toHaveBeenCalledTimes(1));

    rerender(<TaskDetailDrawer taskId="t_b" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail cookie_audit" })).toBeTruthy();
    rerender(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Run again" }));
    await waitFor(() => expect(wails.taskRetry).toHaveBeenCalledTimes(2));

    await act(async () => {
      secondRetry.resolve({ status: "ok", taskId: "t_sha_new" } as never);
      await Promise.resolve();
    });
    expect(await screen.findByText("Re-run submitted: t_sha_new")).toBeTruthy();

    await act(async () => {
      firstRetry.resolve({ status: "ok", taskId: "t_sha_old" } as never);
      await Promise.resolve();
    });
    expect(screen.getByText("Re-run submitted: t_sha_new")).toBeTruthy();
    expect(screen.queryByText(/t_sha_old/)).toBeNull();
  });

  it("shows a normal retry note and refreshes detail after a normal reload", async () => {
    const initial = task("t_a");
    const refreshed = { ...initial, status: "failed" as const, failReason: "reloaded" };
    let gets = 0;
    vi.spyOn(wails, "taskGet").mockImplementation(async () => {
      gets += 1;
      return gets === 1 ? initial : refreshed;
    });
    const detectionSave = deferred<void>();
    vi.spyOn(wails, "taskSetDetection").mockReturnValue(detectionSave.promise);
    const retry = deferred<Awaited<ReturnType<typeof wails.taskRetry>>>();
    vi.spyOn(wails, "taskRetry").mockReturnValue(retry.promise);

    const { container } = render(<TaskDetailDrawer taskId="t_a" onClose={vi.fn()} />);
    expect(await screen.findByRole("dialog", { name: "Task detail shell_run" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Run again" }));
    await act(async () => {
      retry.resolve({ status: "ok", taskId: "t_retry_ok" } as never);
      await Promise.resolve();
    });
    expect(await screen.findByText("Re-run submitted: t_retry_ok")).toBeTruthy();

    await openTab(container, "Detection");
    fireEvent.click(screen.getByRole("button", { name: "Save assessment" }));
    await waitFor(() => expect(wails.taskSetDetection).toHaveBeenCalled());
    await act(async () => {
      detectionSave.resolve(undefined);
      await Promise.resolve();
    });
    await waitFor(() => expect(gets).toBe(2));
    await waitFor(() => expect(container.textContent).toContain("reloaded"));
  });

});
