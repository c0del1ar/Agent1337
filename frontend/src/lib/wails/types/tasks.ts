// Domain types for tasks — re-exported by lib/wails.ts.

// ---- tasks (sinkron dengan taskmgr.DTO dan store rows) ----

export type TaskStatus =
  | "pending_confirmation"
  | "queued"
  | "running"
  | "canceling"
  | "paused"
  | "completed"
  | "completed_with_errors"
  | "failed"
  | "canceled";

/** Level risiko hasil klasifikasi pra-eksekusi (PLAN/11 §2.2). */
export type RiskLevel = "low" | "medium" | "high";

/**
 * Gate satu-keputusan: task `pending_confirmation` tidak masuk antrean
 * sampai user approve. `decision` kosong selama masih menunggu.
 */
export interface TaskGate {
  level: RiskLevel;
  reason: string;
  subject: string;
  decision: "" | "approved" | "denied";
}

export interface TaskDTO {
  id: string;
  tool: string;
  toolVersion: string;
  status: TaskStatus;
  failReason?: string;
  conversationId?: string;
  runId?: string;
  /** Effective project association derived by the backend (conversation workspace or Run project). */
  projectId?: string;
  params: Record<string, unknown>;
  workdir: string;
  createdAt: number;
  startedAt?: number;
  finishedAt?: number;
  counters: Record<string, number>;
  done?: number;
  total?: number;
  detection?: string;
  detectionNote?: string;
  detectionRule?: string;
  gateLevel?: RiskLevel;
  gateReason?: string;
  gateSubject?: string;
  gateDecision?: "" | "approved" | "denied";
}

export interface LogRow {
  seq: number;
  ts: number;
  level: string;
  msg: string;
}

export interface ResultRow {
  seq: number;
  target: string;
  port?: number;
  state: string;
  detail?: string;
  extra?: string;
  durMs?: number;
}

export interface EngagementTarget {
  target: string;
  open: number;
  findings: number;
}

/**
 * EngagementSummary adalah agregat seluruh task dalam satu percakapan.
 * Dihitung di backend dari baris hasil (bukan counter per task), jadi
 * target yang dipindai dua kali tidak menggandakan angka.
 */
export interface EngagementSummary {
  tasks: number;
  failed: number;
  running: number;
  targets: number;
  openPorts: number;
  rows: number;
  findings: number;
  severity: Record<string, number>;
  topTargets: EngagementTarget[];
  firstAt: number;
  lastAt: number;
}

export interface ArtifactInfo {
  id: string;
  taskId: string;
  name: string;
  path: string;
  kind: string;
  sizeBytes: number;
  entries?: number;
  createdAt: number;
}

// ---- events (kontrak PLAN/01 §5) ----

export interface TaskCreatedEvent extends TaskDTO {}

export interface TaskStatusEvent {
  taskId: string;
  status: TaskStatus;
  failReason?: string;
}

/** Keputusan confirmation gate (PLAN/11 §2.2). */
export interface TaskGateDecisionEvent {
  taskId: string;
  decision: "approved" | "denied";
  reason?: string;
}

export interface TaskProgressEvent {
  taskId: string;
  done: number;
  total: number;
  counters: Record<string, number>;
}

export interface TaskCountersEvent {
  taskId: string;
  counters: Record<string, number>;
}

export interface TaskLogEvent {
  taskId: string;
  lines: LogRow[];
}

/**
 * TaskResultsEvent membawa baris hasil yang baru di-flush saat task masih
 * berjalan. Ini feed live, bukan sumber kebenaran: isinya ekor batch
 * terbaru, dan pembaca yang butuh seluruh hasil tetap query TaskResultsPage.
 */
export interface TaskResultsEvent {
  taskId: string;
  rows: ResultRow[];
}

export interface WorkspaceRecoveredEvent {
  taskIds: string[];
}

export interface ResultQuery {
  state?: string;
  search?: string;
  sortBy?: "target" | "port" | "state" | "dur_ms" | "seq";
  sortDir?: "asc" | "desc";
}
