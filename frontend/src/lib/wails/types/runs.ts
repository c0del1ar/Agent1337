// Domain types for runs — re-exported by lib/wails.ts.

import type { AgentInfo } from "./agents";
import type { RiskLevel, TaskStatus } from "./tasks";

/** Agent Run projection (Phase 0 contract; no runtime wiring yet). */
export type RunStatus =
  | "planning"
  | "executing"
  | "waiting_approval"
  | "pausing"
  | "paused"
  | "canceling"
  | "completed"
  | "capped"
  | "failed"
  | "canceled";

export interface AgentRun {
  id: string;
  conversationId?: string;
  projectId?: string;
  trigger: string;
  parentRunId?: string;
  initiatingMessageId?: string;
  playbookId?: string;
  resumedTaskId?: string;
  status: RunStatus;
  pendingGateCount: number;
  errorKind?: string;
  outcomeJson?: string;
  createdAt: number;
  startedAt?: number;
  finishedAt?: number;
}

export interface RunFilter {
  projectId?: string;
  status?: RunStatus | "";
  trigger?: string;
  query?: string;
  limit?: number;
}

export interface RunSummary extends AgentRun {
  projectName?: string;
  conversationTitle?: string;
  taskCount: number;
  activeTaskCount: number;
  agentCount: number;
  activeAgentCount: number;
}

export interface RunEvent {
  id: number;
  runId: string;
  kind: string;
  label: string;
  taskId?: string;
  agentId?: string;
  createdAt: number;
  detailJson?: string;
}

export interface RunEventPayload {
  runId: string;
  event: RunEvent;
}

export interface RunTaskSummary {
  id: string;
  tool: string;
  toolVersion: string;
  status: TaskStatus;
  failReason?: string;
  conversationId?: string;
  runId?: string;
  createdAt: number;
  startedAt?: number;
  finishedAt?: number;
  gateLevel?: RiskLevel;
  gateReason?: string;
  gateSubject?: string;
  gateDecision?: "" | "approved" | "denied";
}

export interface RunGateSummary {
  taskId: string;
  tool: string;
  level?: string;
  reason?: string;
  subject?: string;
  decision?: string;
  status: TaskStatus;
}

export interface RunDetailView {
  run: AgentRun;
  projectName?: string;
  conversationTitle?: string;
  events: RunEvent[];
  tasks: RunTaskSummary[];
  agents: AgentInfo[];
  gates: RunGateSummary[];
  parent?: AgentRun;
  children: AgentRun[];
  taskCount: number;
  activeTaskCount: number;
  agentCount: number;
  activeAgentCount: number;
}
