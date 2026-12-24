// Domain types for agents — re-exported by lib/wails.ts.

// ---- multi-agent (M-3, sinkron dengan store.Agent) ----

export type AgentRole = "orchestrator" | "worker";

export type AgentStatus = "idle" | "running" | "waiting" | "done" | "failed" | "canceled";

export interface AgentInfo {
  id: string;
  conversationId: string;
  runId?: string;
  parentId?: string;
  role: AgentRole;
  objective: string;
  status: AgentStatus;
  createdAt: number;
  finishedAt?: number;
  result?: string;
  failReason?: string;
}

export interface AgentUpdateEvent {
  convId: string;
  agent: AgentInfo;
}

// ---- agent modes (PLAN/13) ----

export type AgentMode = "plan" | "cautious" | "standard" | "full";
