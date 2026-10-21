import { beforeEach, describe, expect, it } from "vitest";
import {
  appendLiveLogs,
  resetLiveLogs,
  useTaskStore,
} from "../stores/taskStore";
import type { LogRow, TaskDTO } from "../lib/wails";

const LIVE_LOG_MAX = 2000;
const ACTIVITY_MAX = 3;

function row(seq: number): LogRow {
  return { seq, ts: 1700000000 + seq, level: "info", msg: `line ${seq}` };
}

function rows(from: number, count: number): LogRow[] {
  return Array.from({ length: count }, (_, i) => row(from + i));
}

function task(id: string): TaskDTO {
  return {
    id,
    tool: "port_scan",
    toolVersion: "1",
    status: "running",
    workdir: "/tmp",
    createdAt: 1700000000,
    counters: {},
    params: {},
  };
}

function seqs(list: LogRow[]): number[] {
  return list.map((r) => r.seq);
}

beforeEach(() => {
  useTaskStore.setState({
    tasks: {},
    order: [],
    activity: {},
    liveLogs: {},
    recovered: null,
    hydrated: false,
  });
});

describe("taskStore log buffers", () => {
  it("keeps only the newest ACTIVITY_MAX lines for the task card", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore.getState().applyLog({ taskId: "t1", lines: rows(1, 5) });
    expect(seqs(useTaskStore.getState().activity.t1)).toEqual([3, 4, 5]);

    useTaskStore.getState().applyLog({ taskId: "t1", lines: rows(6, 2) });
    expect(seqs(useTaskStore.getState().activity.t1)).toEqual([5, 6, 7]);
  });

  it("caps the live log buffer at LIVE_LOG_MAX, keeping the newest lines", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore
      .getState()
      .applyLog({ taskId: "t1", lines: rows(1, LIVE_LOG_MAX + 250) });

    const logs = useTaskStore.getState().liveLogs.t1;
    expect(logs).toHaveLength(LIVE_LOG_MAX);
    expect(logs[0].seq).toBe(251);
    expect(logs[logs.length - 1].seq).toBe(LIVE_LOG_MAX + 250);
  });

  it("appends without losing order across many small batches", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    for (let i = 0; i < 100; i++) {
      useTaskStore
        .getState()
        .applyLog({ taskId: "t1", lines: rows(i * 3 + 1, 3) });
    }
    const logs = useTaskStore.getState().liveLogs.t1;
    expect(logs).toHaveLength(300);
    expect(seqs(logs)).toEqual(rows(1, 300).map((r) => r.seq));
  });

  it("ignores log events for unknown tasks and empty batches", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore.getState().applyLog({ taskId: "ghost", lines: rows(1, 2) });
    useTaskStore.getState().applyLog({ taskId: "t1", lines: [] });

    const state = useTaskStore.getState();
    expect(state.liveLogs.ghost).toBeUndefined();
    expect(state.liveLogs.t1).toBeUndefined();
  });

  it("resetLiveLogs replaces the buffer and still enforces the cap", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    appendLiveLogs("t1", rows(1, 10));

    resetLiveLogs("t1", rows(100, LIVE_LOG_MAX + 40));
    const logs = useTaskStore.getState().liveLogs.t1;
    expect(logs).toHaveLength(LIVE_LOG_MAX);
    expect(logs[0].seq).toBe(140);
    expect(logs[logs.length - 1].seq).toBe(LIVE_LOG_MAX + 139);
  });

  it("appendLiveLogs (drawer poll) shares the same cap and order", () => {
    resetLiveLogs("t1", rows(1, 10));
    appendLiveLogs("t1", rows(11, 3));
    expect(seqs(useTaskStore.getState().liveLogs.t1)).toEqual(
      rows(1, 13).map((r) => r.seq),
    );

    resetLiveLogs("t2", rows(1, LIVE_LOG_MAX));
    appendLiveLogs("t2", rows(LIVE_LOG_MAX + 1, 5));
    const logs = useTaskStore.getState().liveLogs.t2;
    expect(logs).toHaveLength(LIVE_LOG_MAX);
    expect(logs[logs.length - 1].seq).toBe(LIVE_LOG_MAX + 5);
    expect(logs[0].seq).toBe(6);
  });

  it("keeps activity and live logs independent per task", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore.getState().applyCreated(task("t2"));
    useTaskStore.getState().applyLog({ taskId: "t1", lines: rows(1, 2) });
    useTaskStore.getState().applyLog({ taskId: "t2", lines: rows(100, 2) });

    const state = useTaskStore.getState();
    expect(seqs(state.activity.t1)).toEqual([1, 2]);
    expect(seqs(state.activity.t2)).toEqual([100, 101]);
    expect(seqs(state.liveLogs.t1)).toEqual([1, 2]);
    expect(seqs(state.liveLogs.t2)).toEqual([100, 101]);
  });

  it("does not reorder known tasks on status events", () => {
    useTaskStore.getState().applyCreated(task("old"));
    useTaskStore.setState({
      tasks: {
        old: { ...task("old"), createdAt: 100 },
        new: { ...task("new"), createdAt: 200 },
      },
      order: ["new", "old"],
    });

    useTaskStore.getState().applyStatus({ taskId: "old", status: "completed" });

    const state = useTaskStore.getState();
    expect(state.order).toEqual(["new", "old"]);
    expect(state.tasks.old.status).toBe("completed");
  });

  it("re-sorts when a gate placeholder is replaced by the real task", () => {
    useTaskStore.getState().applyGateDecision({
      taskId: "t1",
      decision: "approved",
      reason: undefined,
    });
    useTaskStore
      .getState()
      .applyCreated({ ...task("t2"), createdAt: 1700000100 });
    // Placeholder memakai waktu event; TaskDTO asli membawa createdAt
    // backend yang lebih awal, jadi urutannya harus dihitung ulang.
    useTaskStore
      .getState()
      .applyCreated({ ...task("t1"), createdAt: 1600000000 });

    const state = useTaskStore.getState();
    expect(state.order).toEqual(["t2", "t1"]);
  });
});
