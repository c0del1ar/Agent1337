/**
 * taskStore — map task by ID (dari event + query awal), aktivitas
 * terakhir per task, dan buffer log live untuk drawer.
 * Semua event Wails masuk lewat lib/wails.ts → dispatch ke sini
 * (PLAN/05 §5); komponen subscribe selector sempit.
 */

import { create } from "zustand";
import type {
  LogRow,
  TaskCountersEvent,
  TaskCreatedEvent,
  TaskDTO,
  TaskGateDecisionEvent,
  TaskLogEvent,
  TaskProgressEvent,
  TaskStatusEvent,
  WorkspaceRecoveredEvent,
} from "../lib/wails";

const ACTIVITY_MAX = 3;
const LIVE_LOG_MAX = 2000;

interface TaskState {
  tasks: Record<string, TaskDTO>;
  order: string[]; // newest first
  activity: Record<string, LogRow[]>;
  liveLogs: Record<string, LogRow[]>;
  recovered: string[] | null;
  hydrated: boolean;

  hydrate: (tasks: TaskDTO[]) => void;
  applyCreated: (t: TaskCreatedEvent) => void;
  applyStatus: (e: TaskStatusEvent) => void;
  applyProgress: (e: TaskProgressEvent) => void;
  applyCounters: (e: TaskCountersEvent) => void;
  applyLog: (e: TaskLogEvent) => void;
  applyGateDecision: (e: TaskGateDecisionEvent) => void;
  applyRecovered: (e: WorkspaceRecoveredEvent) => void;
  dismissRecovered: () => void;
}

function touchTask(state: TaskState, t: TaskDTO): TaskState {
  const tasks = { ...state.tasks, [t.id]: t };
  let order = state.order;
  if (!state.order.includes(t.id)) {
    order = [t.id, ...state.order];
  }
  order.sort((a, b) => (tasks[b]?.createdAt ?? 0) - (tasks[a]?.createdAt ?? 0));
  return { ...state, tasks, order };
}

export const useTaskStore = create<TaskState>((set) => ({
  tasks: {},
  order: [],
  activity: {},
  liveLogs: {},
  recovered: null,
  hydrated: false,

  hydrate: (tasks) =>
    set((state) => {
      let next: TaskState = { ...state, hydrated: true };
      for (const t of tasks) next = touchTask(next, t);
      return next;
    }),

  applyCreated: (t) => set((state) => touchTask(state, t)),

  applyStatus: (e) =>
    set((state) => {
      const cur = state.tasks[e.taskId];
      if (!cur) return state;
      return touchTask(state, {
        ...cur,
        status: e.status,
        failReason: e.failReason,
      });
    }),

  // Keputusan gate mengubah kartu seketika, tanpa menunggu event status
  // berikutnya. Kalau event ini hilang, tombol approve/deny masih hilang
  // karena status ikut berubah — tapi decision-nya tampil lebih cepat.
  applyGateDecision: (e) =>
    set((state) => {
      const cur = state.tasks[e.taskId];
      if (!cur) {
        const placeholder: TaskDTO = {
          id: e.taskId,
          tool: "",
          toolVersion: "",
          status: e.decision === "approved" ? "queued" : "canceled",
          workdir: "",
          createdAt: Math.floor(Date.now() / 1000),
          counters: {},
          params: {},
          gateDecision: e.decision,
          failReason: e.decision === "denied" ? e.reason ?? "denied_by_user" : undefined,
        };
        return touchTask(state, placeholder);
      }
      return touchTask(state, {
        ...cur,
        gateDecision: e.decision,
        status:
          e.decision === "approved" && cur.status === "pending_confirmation"
            ? "queued"
            : e.decision === "denied" && cur.status === "pending_confirmation"
            ? "canceled"
            : cur.status,
        failReason: e.decision === "denied" ? e.reason ?? "denied_by_user" : cur.failReason,
      });
    }),

  applyProgress: (e) =>
    set((state) => {
      const cur = state.tasks[e.taskId];
      if (!cur) return state;
      return touchTask(state, {
        ...cur,
        done: e.done,
        total: e.total,
        counters: e.counters,
      });
    }),

  applyCounters: (e) =>
    set((state) => {
      const cur = state.tasks[e.taskId];
      if (!cur) return state;
      return touchTask(state, {
        ...cur,
        counters: { ...cur.counters, ...e.counters },
      });
    }),

  applyLog: (e) =>
    set((state) => {
      const cur = state.tasks[e.taskId];
      if (!cur) return state;
      const activity = { ...state.activity };
      activity[e.taskId] = [...(activity[e.taskId] ?? []), ...e.lines].slice(
        -ACTIVITY_MAX,
      );
      const liveLogs = { ...state.liveLogs };
      liveLogs[e.taskId] = [...(liveLogs[e.taskId] ?? []), ...e.lines].slice(
        -LIVE_LOG_MAX,
      );
      return { ...state, activity, liveLogs };
    }),

  applyRecovered: (e) => set({ recovered: e.taskIds }),

  dismissRecovered: () => set({ recovered: null }),
}));

/** Reset buffer log live suatu task (dipakai drawer saat memuat DB). */
export function resetLiveLogs(taskId: string, initial: LogRow[]): void {
  useTaskStore.setState((state) => {
    const liveLogs = { ...state.liveLogs, [taskId]: initial };
    return { ...state, liveLogs };
  });
}

/** Append log live (dipakai drawer yang mem-poll DB). */
export function appendLiveLogs(taskId: string, lines: LogRow[]): void {
  if (lines.length === 0) return;
  useTaskStore.setState((state) => {
    const liveLogs = { ...state.liveLogs };
    liveLogs[taskId] = [...(liveLogs[taskId] ?? []), ...lines].slice(
      -LIVE_LOG_MAX,
    );
    return { ...state, liveLogs };
  });
}

// Debug handle khusus build dev (inspeksi state dari devtools/e2e),
// sama seperti window.__chatStore.
if (import.meta.env.DEV) {
  (window as unknown as { __taskStore?: unknown }).__taskStore = useTaskStore;
}
