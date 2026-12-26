import { taskApprove, taskDeny, taskGet, type TaskDTO } from "../../lib/wails";
import { errorText } from "../../stores/toastStore";
import {
  applyTaskIfRevision,
  getTaskGateRevision,
  getTaskRevision,
  rollbackOptimisticGateDecision,
  useTaskStore,
} from "../../stores/taskStore";

export type GateDecision = "approved" | "denied";

export type GateDecisionOutcome =
  | {
      status: "accepted";
      taskId: string;
      decision: GateDecision;
    }
  | {
      status: "pending";
      taskId: string;
      decision: GateDecision;
    }
  | {
      status: "rejected";
      taskId: string;
      decision: GateDecision;
      error: string;
      reconciled: boolean;
    }
  | {
      status: "reconciliation_failed";
      taskId: string;
      decision: GateDecision;
      error: string;
      rollback: "restored" | "preserved";
    };

export interface GateDecisionBatchOutcome {
  decision: GateDecision;
  outcomes: GateDecisionOutcome[];
  acceptedTaskIds: string[];
  pendingTaskIds: string[];
  failures: Array<{
    taskId: string;
    error: string;
    status: "rejected" | "reconciliation_failed";
  }>;
}

export type GateDecisionFailure = Extract<
  GateDecisionOutcome,
  { status: "rejected" | "reconciliation_failed" }
>;

// In-flight guard tingkat modul: semua komponen berbagi map ini, jadi dua
// permintaan untuk task yang sama tidak pernah mengirim dua panggilan backend
// meskipun masing-masing komponen punya state busy lokal sendiri.
const pendingDecisions = new Map<string, GateDecision>();

export function isGateDecisionPending(taskId: string): boolean {
  return pendingDecisions.has(taskId);
}

export function getPendingGateDecision(taskId: string): GateDecision | null {
  return pendingDecisions.get(taskId) ?? null;
}

export function isGateDecisionFailure(
  outcome: GateDecisionOutcome,
): outcome is GateDecisionFailure {
  return outcome.status === "rejected" || outcome.status === "reconciliation_failed";
}

/**
 * decideTaskGate adalah satu-satunya jalur untuk approve/deny gate.
 *
 * Urutan:
 * 1. pasang guard sinkron per-task (sebelum await apa pun)
 * 2. simpan snapshot sebelumnya, terapkan optimistic decision
 * 3. panggil API backend
 * 4. sukses: biarkan optimistic state/event otoritatif yang berlaku
 * 5. gagal: coba taskGet; kalau gagal, rollback dengan revision guard
 */
export async function decideTaskGate(
  taskId: string,
  decision: GateDecision,
): Promise<GateDecisionOutcome> {
  const existing = pendingDecisions.get(taskId);
  if (existing) {
    return { status: "pending", taskId, decision: existing };
  }
  pendingDecisions.set(taskId, decision);

  let previousTask: TaskDTO | null = null;
  let optimisticTask: TaskDTO | null = null;
  let optimisticTaskRevision = 0;
  let optimisticGateRevision = 0;
  let optimisticApplied = false;

  try {
    const store = useTaskStore.getState();
    previousTask = store.tasks[taskId] ?? null;
    store.applyGateDecision({
      taskId,
      decision,
      ...(decision === "denied" ? { reason: "denied_by_user" } : {}),
    });
    optimisticApplied = true;
    optimisticTask = useTaskStore.getState().tasks[taskId] ?? null;
    optimisticTaskRevision = getTaskRevision(taskId);
    optimisticGateRevision = getTaskGateRevision(taskId);

    try {
      if (decision === "approved") {
        await taskApprove(taskId);
      } else {
        await taskDeny(taskId, "denied_by_user");
      }
      return { status: "accepted", taskId, decision };
    } catch (err) {
      const error = errorText(err);
      const revisionBeforeReconcile = getTaskRevision(taskId);
      const gateRevisionBeforeReconcile = getTaskGateRevision(taskId);
      const fresh = await taskGet(taskId).catch(() => null);

      if (fresh) {
        // Jangan menimpa event live yang tiba selama taskGet berjalan. Kalau
        // snapshot sudah basi, tetap rollback optimistic gate dengan guard:
        // event keputusan otoritatif dipertahankan, update progress/status
        // non-keputusan tetap utuh, dan field gate yang masih milik optimistic
        // dikembalikan.
        const revisionsUnchanged =
          getTaskRevision(taskId) === revisionBeforeReconcile &&
          getTaskGateRevision(taskId) === gateRevisionBeforeReconcile;
        if (revisionsUnchanged && applyTaskIfRevision(taskId, revisionBeforeReconcile, fresh)) {
          return { status: "rejected", taskId, decision, error, reconciled: true };
        }
        rollbackOptimisticGateDecision({
          taskId,
          previousTask,
          optimisticTask,
          optimisticTaskRevision,
          optimisticGateRevision,
        });
        return { status: "rejected", taskId, decision, error, reconciled: false };
      }

      const rollback = rollbackOptimisticGateDecision({
        taskId,
        previousTask,
        optimisticTask,
        optimisticTaskRevision,
        optimisticGateRevision,
      });
      return {
        status: "reconciliation_failed",
        taskId,
        decision,
        error,
        rollback,
      };
    }
  } catch (err) {
    // Defensive: kegagalan tak terduga tetap mengembalikan outcome terstruktur
    // dan tidak meninggalkan optimistic decision yatim. Laporkan hasil rollback
    // yang sebenarnya, bukan hardcode "preserved".
    const error = errorText(err);
    const rollback: "restored" | "preserved" = optimisticApplied
      ? rollbackOptimisticGateDecision({
          taskId,
          previousTask,
          optimisticTask,
          optimisticTaskRevision,
          optimisticGateRevision,
        })
      : "preserved";
    return {
      status: "reconciliation_failed",
      taskId,
      decision,
      error,
      rollback,
    };
  } finally {
    pendingDecisions.delete(taskId);
  }
}

/**
 * Bulk dijalankan konkuren karena backend melakukan CAS per task dan task
 * berbeda tidak berbagi lock keputusan; urutan inisiasi tetap mengikuti
 * taskIds, dan hasil disusun kembali dalam urutan yang sama.
 */
export async function decideGateBatch(
  taskIds: readonly string[],
  decision: GateDecision,
): Promise<GateDecisionBatchOutcome> {
  const outcomes = await Promise.all(taskIds.map((taskId) => decideTaskGate(taskId, decision)));
  return {
    decision,
    outcomes,
    acceptedTaskIds: outcomes
      .filter((o) => o.status === "accepted")
      .map((o) => o.taskId),
    pendingTaskIds: outcomes
      .filter((o) => o.status === "pending")
      .map((o) => o.taskId),
    failures: outcomes.flatMap((o) =>
      isGateDecisionFailure(o)
        ? [{ taskId: o.taskId, error: o.error, status: o.status }]
        : [],
    ),
  };
}
