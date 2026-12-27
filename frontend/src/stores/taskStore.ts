/**
 * taskStore — map task by ID (dari event + query awal), aktivitas
 * terakhir per task, dan buffer log live untuk drawer.
 * Semua event Wails masuk lewat lib/wails.ts → dispatch ke sini
 * (PLAN/05 §5); komponen subscribe selector sempit.
 */

import { create } from "zustand";
import type {
  LogRow,
  ResultRow,
  TaskCountersEvent,
  TaskCreatedEvent,
  TaskDTO,
  TaskGateDecisionEvent,
  TaskLogEvent,
  TaskProgressEvent,
  TaskResultsEvent,
  TaskStatusEvent,
  WorkspaceRecoveredEvent,
} from "../lib/wails";

const ACTIVITY_MAX = 3;
const LIVE_LOG_MAX = 2000;

// Revisi per task dipakai untuk compare-and-set saat rollback keputusan gate.
// Setiap perubahan pada map `tasks` (termasuk event otoritatif) menaikkan
// taskRevisions; applyGateDecision juga menaikkan gateRevisions supaya
// rollback tahu kalau event keputusan baru sudah menggantikan optimistic state.
const taskRevisions = new Map<string, number>();
const gateRevisions = new Map<string, number>();

export function getTaskRevision(taskId: string): number {
  return taskRevisions.get(taskId) ?? 0;
}

export function getTaskGateRevision(taskId: string): number {
  return gateRevisions.get(taskId) ?? 0;
}

function bumpTaskRevision(taskId: string): void {
  taskRevisions.set(taskId, getTaskRevision(taskId) + 1);
}

function bumpGateRevision(taskId: string): void {
  gateRevisions.set(taskId, getTaskGateRevision(taskId) + 1);
}

/**
 * LIVE_RESULT_MAX membatasi baris hasil live yang disimpan per task.
 * Drawer menampilkan ekor terbaru saja selama run berjalan; angka total
 * dan riwayat lengkap tetap dari DB. Tanpa batas ini, scan 50k baris akan
 * menahan seluruh hasil di memori renderer hanya untuk feed sementara.
 */
const LIVE_RESULT_MAX = 500;

/**
 * appendBounded menghasilkan array baru berisi paling banyak `max` baris
 * terakhir dari `prev + lines`. Satu alokasi, satu salinan: pola lama
 * `[...prev, ...lines].slice(-max)` menyalin seluruh buffer dua kali, dan
 * pada buffer 2000 baris dengan event log yang datang deras itu menjadi
 * churn alokasi dominan di jalur streaming.
 */
function appendBounded(
  prev: LogRow[] | undefined,
  lines: LogRow[],
  max: number,
): LogRow[] {
  const base = prev ?? [];
  const total = base.length + lines.length;
  const start = Math.max(0, total - max);
  const out = new Array<LogRow>(total - start);
  for (let i = start; i < total; i++) {
    out[i - start] = i < base.length ? base[i] : lines[i - base.length];
  }
  return out;
}

/**
 * appendRowsBounded adalah versi appendBounded untuk ResultRow. Dipisah
 * karena ResultRow dan LogRow bertipe berbeda, bukan karena logikanya
 * berbeda — keduanya memotong dari depan dan memakai satu alokasi.
 */
function appendRowsBounded(
  prev: ResultRow[] | undefined,
  rows: ResultRow[],
  max: number,
): ResultRow[] {
  const base = prev ?? [];
  const total = base.length + rows.length;
  const start = Math.max(0, total - max);
  const out = new Array<ResultRow>(total - start);
  for (let i = start; i < total; i++) {
    out[i - start] = i < base.length ? base[i] : rows[i - base.length];
  }
  return out;
}

interface TaskState {
  tasks: Record<string, TaskDTO>;
  order: string[]; // newest first
  activity: Record<string, LogRow[]>;
  liveLogs: Record<string, LogRow[]>;
  liveResults: Record<string, ResultRow[]>;
  recovered: string[] | null;
  unread: Record<string, boolean>;
  hydrated: boolean;

  hydrate: (tasks: TaskDTO[]) => void;
  applyCreated: (t: TaskCreatedEvent) => void;
  applyStatus: (e: TaskStatusEvent) => void;
  applyProgress: (e: TaskProgressEvent) => void;
  applyCounters: (e: TaskCountersEvent) => void;
  applyLog: (e: TaskLogEvent) => void;
  applyResults: (e: TaskResultsEvent) => void;
  applyGateDecision: (e: TaskGateDecisionEvent) => void;
  applyRecovered: (e: WorkspaceRecoveredEvent) => void;
  dismissRecovered: () => void;
  markRead: (taskId: string) => void;
  markAllRead: () => void;
}

function touchTask(state: TaskState, t: TaskDTO): TaskState {
  bumpTaskRevision(t.id);
  const prev = state.tasks[t.id];
  const tasks = { ...state.tasks, [t.id]: t };
  // Urutan hanya bergantung pada createdAt. Task yang sudah dikenal dengan
  // createdAt yang sama tidak bisa menggeser urutan, jadi event
  // status/progress/counters tidak perlu menyalin dan mengurutkan ulang
  // daftar pada setiap event. createdAt bisa berubah pada satu kasus:
  // placeholder dari applyGateDecision digantikan TaskDTO asli.
  if (prev && prev.createdAt === t.createdAt) {
    return { ...state, tasks };
  }
  const order = state.order.includes(t.id)
    ? state.order.slice()
    : [t.id, ...state.order];
  order.sort((a, b) => (tasks[b]?.createdAt ?? 0) - (tasks[a]?.createdAt ?? 0));
  return { ...state, tasks, order };
}

export const useTaskStore = create<TaskState>((set) => ({
  tasks: {},
  order: [],
  activity: {},
  liveLogs: {},
  liveResults: {},
  recovered: null,
  unread: {},
  hydrated: false,

  hydrate: (tasks) =>
    set((state) => {
      let next: TaskState = { ...state, hydrated: true };
      for (const t of tasks) next = touchTask(next, t);
      return next;
    }),

  applyCreated: (t) => set((state) => ({
    ...touchTask(state, t),
    unread: t.status === "pending_confirmation" ? { ...state.unread, [t.id]: true } : state.unread,
  })),

  applyStatus: (e) =>
    set((state) => {
      const cur = state.tasks[e.taskId];
      if (!cur) return state;
      // Backend mengirim task:gate_decision sebelum task:status. Kalau
      // keputusan sudah ada, status pending_confirmation yang terlambat
      // adalah event lama dan tidak boleh mengembalikan gate ke UI.
      if (cur.gateDecision === "approved" && e.status === "pending_confirmation") return state;
      // Task yang sudah ditolak tidak mungkin kembali queued/running. Event
      // status yang bertentangan datang dari urutan lama; tunggu event
      // keputusan otoritatif berikutnya.
      if (cur.gateDecision === "denied" && e.status !== "canceled") return state;
      const failReason =
        e.failReason && e.failReason.length > 0
          ? e.failReason
          : cur.gateDecision === "denied" && e.status === "canceled"
            ? cur.failReason || "denied_by_user"
            : e.failReason;
      const attention = e.status === "failed" || e.status === "completed_with_errors";
      return {
        ...touchTask(state, { ...cur, status: e.status, failReason }),
        unread: attention ? { ...state.unread, [e.taskId]: true } : state.unread,
      };
    }),

  // Keputusan gate mengubah kartu seketika, tanpa menunggu event status
  // berikutnya. Kalau event ini hilang, tombol approve/deny masih hilang
  // karena status ikut berubah — tapi decision-nya tampil lebih cepat.
  applyGateDecision: (e) =>
    set((state) => {
      bumpGateRevision(e.taskId);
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
          failReason: e.decision === "denied" ? e.reason || "denied_by_user" : undefined,
        };
        return touchTask(state, placeholder);
      }
      if (e.decision === "approved") {
        const status =
          cur.status === "pending_confirmation" ||
          (cur.status === "canceled" && cur.gateDecision === "denied")
            ? "queued"
            : cur.status;
        return touchTask(state, {
          ...cur,
          gateDecision: "approved",
          status,
          failReason: status === "queued" && cur.gateDecision === "denied" ? undefined : cur.failReason,
        });
      }
      const status =
        cur.status === "pending_confirmation" || cur.status === "queued" ? "canceled" : cur.status;
      return touchTask(state, {
        ...cur,
        gateDecision: "denied",
        status,
        failReason: e.reason || "denied_by_user",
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
      if (!cur || e.lines.length === 0) return state;
      return {
        activity: {
          ...state.activity,
          [e.taskId]: appendBounded(
            state.activity[e.taskId],
            e.lines,
            ACTIVITY_MAX,
          ),
        },
        liveLogs: {
          ...state.liveLogs,
          [e.taskId]: appendBounded(
            state.liveLogs[e.taskId],
            e.lines,
            LIVE_LOG_MAX,
          ),
        },
      };
    }),

  applyResults: (e) =>
    set((state) => {
      if (!state.tasks[e.taskId] || e.rows.length === 0) return state;
      return {
        liveResults: {
          ...state.liveResults,
          [e.taskId]: appendRowsBounded(
            state.liveResults[e.taskId],
            e.rows,
            LIVE_RESULT_MAX,
          ),
        },
      };
    }),

  applyRecovered: (e) => set({ recovered: e.taskIds }),

  dismissRecovered: () => set({ recovered: null }),

  markRead: (taskId) => set((state) => {
    if (!state.unread[taskId]) return state;
    const unread = { ...state.unread };
    delete unread[taskId];
    return { unread };
  }),

  markAllRead: () => set({ unread: {} }),
}));

let taskHydrationRequestId = 0;

export interface TaskHydrationCheckpoint {
  requestId: number;
  revisions: Map<string, number>;
}

/**
 * Mulai snapshot hydration manual (mis. refresh OperationsTasks). Checkpoint
 * menangkap revisi semua task yang sudah ada saat request dimulai; ID yang
 * belum ada tercatat implicit sebagai absent.
 */
export function beginTaskHydration(): TaskHydrationCheckpoint {
  taskHydrationRequestId += 1;
  const tasks = useTaskStore.getState().tasks;
  const revisions = new Map<string, number>();
  for (const id of Object.keys(tasks)) {
    revisions.set(id, getTaskRevision(id));
  }
  return { requestId: taskHydrationRequestId, revisions };
}

/**
 * Terapkan snapshot task hanya untuk task yang masih berada pada revisi
 * checkpoint (atau masih absent sejak request mulai). Task yang berubah
 * karena event live, atau muncul setelah request mulai, dipertahankan.
 * Request yang sudah disusul request baru diabaikan seluruhnya.
 */
export function applyTaskHydration(
  tasks: TaskDTO[],
  checkpoint: TaskHydrationCheckpoint,
): boolean {
  if (checkpoint.requestId !== taskHydrationRequestId) return false;
  useTaskStore.setState((state) => {
    let next: TaskState = { ...state, hydrated: true };
    for (const t of tasks) {
      const revisionAtStart = checkpoint.revisions.get(t.id);
      if (revisionAtStart !== undefined) {
        if (getTaskRevision(t.id) !== revisionAtStart) continue;
      } else if (Object.prototype.hasOwnProperty.call(state.tasks, t.id)) {
        // Task absent saat request mulai tetapi sudah muncul lewat event.
        continue;
      }
      next = touchTask(next, t);
    }
    return next;
  });
  return true;
}

/**
 * rollbackOptimisticGateDecision memulihkan optimistic gate hanya kalau belum
 * ada update otoritatif yang lebih baru. Kalau event keputusan sudah masuk,
 * state itu dipertahankan. Kalau hanya progress/status non-keputusan yang
 * lebih baru, field gate dikembalikan sambil mempertahankan field baru itu.
 */
export function rollbackOptimisticGateDecision(input: {
  taskId: string;
  previousTask: TaskDTO | null;
  optimisticTask: TaskDTO | null;
  optimisticTaskRevision: number;
  optimisticGateRevision: number;
}): "restored" | "preserved" {
  const { taskId, previousTask, optimisticTask, optimisticTaskRevision, optimisticGateRevision } =
    input;
  if (getTaskGateRevision(taskId) !== optimisticGateRevision) return "preserved";
  const current = useTaskStore.getState().tasks[taskId];
  if (!current) return "restored";

  if (getTaskRevision(taskId) === optimisticTaskRevision) {
    if (previousTask) {
      useTaskStore.setState((state) => touchTask(state, previousTask));
    } else {
      useTaskStore.setState((state) => {
        if (!(taskId in state.tasks)) return state;
        const tasks = { ...state.tasks };
        delete tasks[taskId];
        bumpTaskRevision(taskId);
        return {
          ...state,
          tasks,
          order: state.order.filter((id) => id !== taskId),
        };
      });
    }
    return "restored";
  }

  if (!optimisticTask) return "preserved";
  const next: TaskDTO = { ...current };
  let changed = false;
  if (current.gateDecision === optimisticTask.gateDecision) {
    next.gateDecision = previousTask?.gateDecision;
    changed = true;
  }
  if (current.status === optimisticTask.status && previousTask) {
    next.status = previousTask.status;
    changed = true;
  }
  if (current.failReason === optimisticTask.failReason) {
    next.failReason = previousTask?.failReason;
    changed = true;
  }
  if (!changed) return "preserved";
  useTaskStore.setState((state) => {
    if (!state.tasks[taskId]) return state;
    return touchTask(state, next);
  });
  return "restored";
}

/**
 * applyTaskIfRevision mengganti snapshot task hanya kalau belum ada update
 * lain sejak revision yang dicek. Dipakai untuk menerapkan hasil taskGet
 * otoritatif tanpa menimpa event live yang datang selama fetch.
 */
export function applyTaskIfRevision(
  taskId: string,
  expectedRevision: number,
  nextTask: TaskDTO | null,
): boolean {
  if (getTaskRevision(taskId) !== expectedRevision) return false;
  useTaskStore.setState((state) => {
    if (nextTask) {
      if (nextTask.id !== taskId) return state;
      return touchTask(state, nextTask);
    }
    if (!(taskId in state.tasks)) return state;
    const tasks = { ...state.tasks };
    delete tasks[taskId];
    bumpTaskRevision(taskId);
    return { ...state, tasks, order: state.order.filter((id) => id !== taskId) };
  });
  return true;
}

/** Reset buffer log live suatu task (dipakai drawer saat memuat DB). */
export function resetLiveLogs(taskId: string, initial: LogRow[]): void {
  useTaskStore.setState((state) => ({
    liveLogs: {
      ...state.liveLogs,
      [taskId]: appendBounded([], initial, LIVE_LOG_MAX),
    },
  }));
}

/** Append log live (dipakai drawer yang mem-poll DB). */
export function appendLiveLogs(taskId: string, lines: LogRow[]): void {
  if (lines.length === 0) return;
  useTaskStore.setState((state) => ({
    liveLogs: {
      ...state.liveLogs,
      [taskId]: appendBounded(state.liveLogs[taskId], lines, LIVE_LOG_MAX),
    },
  }));
}

/**
 * seedLiveResults mengisi buffer hasil live dari query DB. Dipakai saat
 * drawer dibuka untuk task yang sudah berjalan: baris yang dipancarkan
 * sebelum drawer dibuka tidak pernah terkirim lewat event.
 *
 * Urutan dibalik karena pemanggil meminta halaman terbaru (seq desc) —
 * buffer selalu disimpan urut naik seperti append biasa.
 */
export function seedLiveResults(taskId: string, rows: ResultRow[]): void {
  if (rows.length === 0) return;
  useTaskStore.setState((state) => ({
    liveResults: {
      ...state.liveResults,
      [taskId]: appendRowsBounded(
        state.liveResults[taskId],
        [...rows].reverse(),
        LIVE_RESULT_MAX,
      ),
    },
  }));
}

/**
 * resetLiveResults membuang buffer hasil live suatu task. Dipakai drawer
 * saat run berakhir: sesudah itu tabel dibaca dari DB, dan menyisakan
 * buffer live hanya membuat dua sumber baris yang bisa tidak sinkron.
 */
export function resetLiveResults(taskId: string): void {
  useTaskStore.setState((state) => {
    if (!state.liveResults[taskId]) return state;
    const next = { ...state.liveResults };
    delete next[taskId];
    return { liveResults: next };
  });
}

// Debug handle khusus build dev (inspeksi state dari devtools/e2e),
// sama seperti window.__chatStore.
if (import.meta.env.DEV) {
  (window as unknown as { __taskStore?: unknown }).__taskStore = useTaskStore;
}
