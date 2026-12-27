import { beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { OperationsTasks } from "../components/OperationsTasks";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { LogRow, ResultRow, TaskDTO } from "../lib/wails";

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

function task(id: string, overrides: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id,
    tool: "port_scan",
    toolVersion: "1.0",
    status: "running",
    workdir: "/tmp",
    createdAt: 100,
    counters: {},
    params: {},
    ...overrides,
  };
}

function logRow(seq: number): LogRow {
  return { seq, ts: 100 + seq, level: "info", msg: `line-${seq}` };
}

function resultRow(seq: number): ResultRow {
  return { seq, target: "10.0.0.1", state: "open" };
}

async function renderTasks() {
  let view!: ReturnType<typeof render>;
  await act(async () => {
    view = render(<OperationsTasks onOpenTask={vi.fn()} />);
    await Promise.resolve();
  });
  return view;
}

async function clickRefresh() {
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Refresh tasks" }));
  });
}

async function resolveRefresh<T>(d: Deferred<T>, value: T) {
  await act(async () => {
    d.resolve(value);
    await Promise.resolve();
  });
}

beforeEach(() => {
  vi.restoreAllMocks();
  useTaskStore.setState({
    tasks: {},
    order: [],
    activity: {},
    liveLogs: {},
    liveResults: {},
    recovered: null,
    unread: {},
    hydrated: false,
  });
  useChatStore.setState({ conversations: [] });
  vi.spyOn(wails, "workspaceList").mockResolvedValue([]);
});

describe("OperationsTasks manual refresh hydration", () => {
  it("preserves a newer status event while a refresh is pending", async () => {
    const snapshot = deferred<TaskDTO[]>();
    const listSpy = vi.spyOn(wails, "taskList").mockReturnValue(snapshot.promise);
    act(() => {
      useTaskStore.getState().applyCreated(
        task("t1", { status: "running", failReason: "old" }),
      );
    });
    await renderTasks();
    await clickRefresh();
    expect(listSpy).toHaveBeenCalledTimes(1);

    act(() => {
      useTaskStore.getState().applyStatus({
        taskId: "t1",
        status: "completed",
        failReason: "done",
      });
    });
    await resolveRefresh(snapshot, [
      task("t1", { status: "running", failReason: "old" }),
      task("t2", { status: "completed", createdAt: 50 }),
    ]);

    const state = useTaskStore.getState();
    expect(state.tasks.t1).toMatchObject({ status: "completed", failReason: "done" });
    expect(state.tasks.t2).toMatchObject({ status: "completed" });
  });

  it("preserves progress and counters updated while a refresh is pending", async () => {
    const snapshot = deferred<TaskDTO[]>();
    vi.spyOn(wails, "taskList").mockReturnValue(snapshot.promise);
    act(() => {
      useTaskStore.getState().applyCreated(
        task("t1", { done: 0, total: 10, counters: {} }),
      );
    });
    await renderTasks();
    await clickRefresh();

    act(() => {
      useTaskStore.getState().applyProgress({
        taskId: "t1",
        done: 5,
        total: 10,
        counters: { found: 5 },
      });
      useTaskStore.getState().applyCounters({
        taskId: "t1",
        counters: { errors: 2 },
      });
    });
    await resolveRefresh(snapshot, [
      task("t1", { done: 1, total: 2, counters: { stale: 1 } }),
    ]);

    expect(useTaskStore.getState().tasks.t1).toMatchObject({
      done: 5,
      total: 10,
      counters: { found: 5, errors: 2 },
    });
  });

  it("keeps a new task created while refresh is pending", async () => {
    const snapshot = deferred<TaskDTO[]>();
    vi.spyOn(wails, "taskList").mockReturnValue(snapshot.promise);
    act(() => {
      useTaskStore.getState().applyCreated(task("t1", { status: "running" }));
    });
    await renderTasks();
    await clickRefresh();

    act(() => {
      useTaskStore.getState().applyCreated(
        task("t_new", { status: "running", createdAt: 300, done: 3 }),
      );
    });
    await resolveRefresh(snapshot, [
      task("t1", { status: "completed" }),
      task("t2", { status: "queued", createdAt: 200 }),
    ]);

    const state = useTaskStore.getState();
    expect(state.tasks.t1.status).toBe("completed");
    expect(state.tasks.t2.status).toBe("queued");
    expect(state.tasks.t_new).toMatchObject({ status: "running", done: 3 });
  });

  it("does not overwrite a task that was absent at request start but received a creation event", async () => {
    const snapshot = deferred<TaskDTO[]>();
    vi.spyOn(wails, "taskList").mockReturnValue(snapshot.promise);
    await renderTasks();
    await clickRefresh();

    act(() => {
      useTaskStore.getState().applyCreated(
        task("t_created", {
          tool: "http_probe",
          toolVersion: "2.0",
          status: "running",
          createdAt: 300,
          done: 4,
        }),
      );
    });
    await resolveRefresh(snapshot, [
      task("t_created", {
        tool: "port_scan",
        toolVersion: "1.0",
        status: "queued",
        createdAt: 300,
        done: 0,
      }),
    ]);

    expect(useTaskStore.getState().tasks.t_created).toMatchObject({
      tool: "http_probe",
      toolVersion: "2.0",
      status: "running",
      done: 4,
    });
  });

  it("lets the newer refresh win when two manual refreshes resolve in reverse order", async () => {
    const older = deferred<TaskDTO[]>();
    const newer = deferred<TaskDTO[]>();
    const listSpy = vi
      .spyOn(wails, "taskList")
      .mockImplementationOnce(() => older.promise)
      .mockImplementationOnce(() => newer.promise);
    act(() => {
      useTaskStore.getState().applyCreated(task("t1", { status: "running" }));
    });
    await renderTasks();
    await clickRefresh();
    expect(listSpy).toHaveBeenCalledTimes(1);
    await clickRefresh();
    expect(listSpy).toHaveBeenCalledTimes(2);

    await resolveRefresh(newer, [
      task("t1", { status: "completed" }),
      task("t_new", { status: "queued", createdAt: 200 }),
    ]);
    await resolveRefresh(older, [
      task("t1", { status: "running" }),
      task("t_old", { status: "failed", createdAt: 300 }),
    ]);

    const state = useTaskStore.getState();
    expect(state.tasks.t1.status).toBe("completed");
    expect(state.tasks.t_new.status).toBe("queued");
    expect(state.tasks.t_old).toBeUndefined();
  });

  it("does not hydrate after the component unmounts while refresh is pending", async () => {
    const snapshot = deferred<TaskDTO[]>();
    vi.spyOn(wails, "taskList").mockReturnValue(snapshot.promise);
    act(() => {
      useTaskStore.getState().applyCreated(task("t1", { status: "running" }));
    });
    const view = await renderTasks();
    await clickRefresh();
    view.unmount();

    await resolveRefresh(snapshot, [
      task("t1", { status: "completed" }),
      task("t2", { status: "queued" }),
    ]);

    const state = useTaskStore.getState();
    expect(state.tasks.t1.status).toBe("running");
    expect(state.tasks.t2).toBeUndefined();
  });

  it("hydrates unmodified snapshot tasks", async () => {
    const snapshot = deferred<TaskDTO[]>();
    vi.spyOn(wails, "taskList").mockReturnValue(snapshot.promise);
    act(() => {
      useTaskStore.getState().applyCreated(
        task("t1", { status: "running", done: 0, counters: {} }),
      );
    });
    await renderTasks();
    await clickRefresh();

    await resolveRefresh(snapshot, [
      task("t1", {
        status: "completed",
        done: 10,
        total: 10,
        counters: { found: 10 },
      }),
      task("t2", { status: "queued", createdAt: 200 }),
    ]);

    const state = useTaskStore.getState();
    expect(state.tasks.t1).toMatchObject({
      status: "completed",
      done: 10,
      total: 10,
      counters: { found: 10 },
    });
    expect(state.tasks.t2.status).toBe("queued");
    expect(state.order).toEqual(["t2", "t1"]);
  });

  it("preserves activity, logs, results, unread state, and unrelated tasks", async () => {
    const snapshot = deferred<TaskDTO[]>();
    vi.spyOn(wails, "taskList").mockReturnValue(snapshot.promise);
    act(() => {
      useTaskStore.getState().applyCreated(task("t1", { status: "running" }));
      useTaskStore.getState().applyStatus({ taskId: "t1", status: "failed", failReason: "tool" });
      useTaskStore.getState().applyLog({ taskId: "t1", lines: [logRow(1), logRow(2)] });
      useTaskStore.getState().applyResults({ taskId: "t1", rows: [resultRow(1), resultRow(2)] });
      useTaskStore.getState().applyCreated(task("t_other", { status: "running", createdAt: 50 }));
    });
    await renderTasks();
    await clickRefresh();

    await resolveRefresh(snapshot, [
      task("t1", { status: "completed", failReason: "tool" }),
    ]);

    const state = useTaskStore.getState();
    expect(state.tasks.t1.status).toBe("completed");
    expect(state.activity.t1.map((l) => l.seq)).toEqual([1, 2]);
    expect(state.liveLogs.t1.map((l) => l.seq)).toEqual([1, 2]);
    expect(state.liveResults.t1.map((r) => r.seq)).toEqual([1, 2]);
    expect(state.unread.t1).toBe(true);
    expect(state.tasks.t_other.status).toBe("running");
  });
});
