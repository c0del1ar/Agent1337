// Agent autonomy-mode and worker lifecycle bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { AgentInfo, AgentMode } from "./types/agents";

export async function agentModeGet(convId: string): Promise<AgentMode> {
  if (!hasBackend()) return "standard";
  try {
    return (await callBinding<AgentMode>("AgentModeGet", convId)) || "standard";
  } catch {
    return "standard";
  }
}

export async function agentModeSet(convId: string, mode: AgentMode): Promise<AgentMode> {
  if (!hasBackend()) return mode;
  return callBinding<AgentMode>("AgentModeSet", convId, mode);
}

// ---- multi-agent bindings (M-3) ----

export async function agentList(convId: string): Promise<AgentInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<AgentInfo[] | null>("AgentList", convId));
}

export async function agentCancel(agentId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("AgentCancel", agentId);
}
