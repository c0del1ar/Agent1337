// Task lifecycle, results, logs, artifacts, approvals, and retry bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { GatewayResult } from "./types/common";
import type {
  ArtifactInfo,
  EngagementSummary,
  LogRow,
  ResultQuery,
  ResultRow,
  TaskDTO,
} from "./types/tasks";

// ---- tasks bindings ----

export async function taskList(): Promise<TaskDTO[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<TaskDTO[] | null>("TaskList"));
}

export async function taskGet(id: string): Promise<TaskDTO | null> {
  if (!hasBackend()) return null;
  try {
    return await callBinding<TaskDTO>("TaskGet", id);
  } catch {
    return null;
  }
}

export async function taskResults(
  taskId: string,
  offset: number,
  limit: number,
  query: ResultQuery = {},
): Promise<{ rows: ResultRow[]; total: number }> {
  if (!hasBackend()) return { rows: [], total: 0 };
  const page = await callBinding<{ rows: ResultRow[] | null; total: number }>(
    "TaskResultsPage",
    taskId,
    query.state ?? "",
    query.search ?? "",
    query.sortBy ?? "seq",
    query.sortDir ?? "asc",
    offset,
    limit,
  );
  return { rows: asArray(page?.rows), total: page?.total ?? 0 };
}

/**
 * engagementSummary membaca agregat seluruh task percakapan. Backend
 * menghitungnya dari baris hasil, jadi biayanya sebanding jumlah baris —
 * dipanggil saat sidebar dibuka dan saat task selesai, bukan tiap event.
 */
export async function engagementSummary(
  conversationId: string,
): Promise<EngagementSummary | null> {
  if (!hasBackend() || !conversationId) return null;
  try {
    return await callBinding<EngagementSummary>("EngagementSummary", conversationId);
  } catch {
    // Tile ini pelengkap; kegagalannya tidak boleh mengosongkan sidebar.
    return null;
  }
}

export async function taskLogTail(
  taskId: string,
  limit: number,
): Promise<LogRow[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<LogRow[] | null>("TaskLogTail", taskId, limit));
}

export async function taskLogAfter(
  taskId: string,
  afterSeq: number,
  limit: number,
): Promise<LogRow[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<LogRow[] | null>("TaskLogs", taskId, afterSeq, limit));
}

export async function taskArtifacts(taskId: string): Promise<ArtifactInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<ArtifactInfo[] | null>("TaskArtifacts", taskId));
}

export async function taskSetDetection(
  taskId: string,
  detection: string,
  note: string,
  rule: string,
): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskSetDetection", taskId, detection, note, rule);
}

export async function taskCancel(taskId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskCancel", taskId);
}

/** taskPause menjeda task berjalan pada checkpoint emitter (PLAN/04 §7). */
export async function taskPause(taskId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskPause", taskId);
}

/** taskResume melanjutkan task paused persis dari titik jeda. */
export async function taskResume(taskId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskResume", taskId);
}

/**
 * taskApprove melepas task berisiko tinggi ke antrean. Salah satu dari dua
 * jalur yang boleh membuat perintah shell berjalan — UI adalah satu-satunya
 * tempat keputusan itu dibuat.
 */
export async function taskApprove(taskId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskApprove", taskId);
}

export async function taskDeny(
  taskId: string,
  reason?: string,
): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskDeny", taskId, reason ?? "");
}

/** Re-run a persisted task as a new retry Run linked to its source Run. */
export async function taskRetry(taskId: string): Promise<GatewayResult> {
  if (!hasBackend()) {
    return { status: "error", error: "backend not running (wails dev)" };
  }
  return callBinding<GatewayResult>("TaskRetry", taskId);
}
