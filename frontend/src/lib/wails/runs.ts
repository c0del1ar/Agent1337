// Agent Run projections and recent-agent bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { AgentInfo } from "./types/agents";
import type { AgentRun, RunDetailView, RunFilter, RunSummary } from "./types/runs";

/** Persisted Runs. Empty projectId lists across projects. */
export async function runList(projectId = "", limit = 50): Promise<AgentRun[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<AgentRun[] | null>("RunList", projectId, limit));
}

export async function runGet(id: string): Promise<AgentRun | null> {
  if (!hasBackend()) return null;
  return callBinding<AgentRun>("RunGet", id);
}

/** Project-scoped or global Run inventory with bounded filters. */
export async function runSearch(filter: RunFilter = {}): Promise<RunSummary[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<RunSummary[] | null>("RunSearch", filter));
}

/** Run detail. Pass projectId for project-scoped access; empty = Operations global. */
export async function runDetail(projectId: string, id: string): Promise<RunDetailView | null> {
  if (!hasBackend()) return null;
  try {
    const detail = await callBinding<RunDetailView>("RunDetail", projectId, id);
    if (!detail) return null;
    return {
      ...detail,
      events: asArray(detail.events),
      tasks: asArray(detail.tasks),
      agents: asArray(detail.agents),
      gates: asArray(detail.gates),
      children: asArray(detail.children),
    };
  } catch {
    return null;
  }
}

/** Recent persisted agents for Operations. */
export async function agentListRecent(limit = 100): Promise<AgentInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<AgentInfo[] | null>("AgentListRecent", limit));
}
