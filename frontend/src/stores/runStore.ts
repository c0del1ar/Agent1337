/**
 * runStore — live Run updates and metadata-only timeline events.
 * Backend persistence is authoritative; this store only merges Wails
 * events for responsive Operations / Project Runs views.
 */

import { create } from "zustand";
import type { AgentRun, RunEvent, RunEventPayload } from "../lib/wails";

interface RunState {
  byId: Record<string, AgentRun>;
  eventsByRun: Record<string, RunEvent[]>;
  /** Bumped on run:update so lists/details refetch authoritative rows. */
  updateRevision: number;
  /** Bumped on agent:update so global Agents can refresh. */
  agentRevision: number;

  applyUpdate: (run: AgentRun) => void;
  applyEvent: (payload: RunEventPayload) => void;
  bumpAgents: () => void;
}

export const useRunStore = create<RunState>((set) => ({
  byId: {},
  eventsByRun: {},
  updateRevision: 0,
  agentRevision: 0,

  applyUpdate: (run) =>
    set((state) => ({
      byId: { ...state.byId, [run.id]: run },
      updateRevision: state.updateRevision + 1,
    })),

  applyEvent: (payload) =>
    set((state) => {
      if (!payload?.runId || !payload.event) return state;
      const prev = state.eventsByRun[payload.runId] ?? [];
      if (prev.some((e) => e.id === payload.event.id)) return state;
      const next = [...prev, payload.event].sort((a, b) => a.id - b.id).slice(-1500);
      return {
        eventsByRun: { ...state.eventsByRun, [payload.runId]: next },
      };
    }),

  bumpAgents: () => set((state) => ({ agentRevision: state.agentRevision + 1 })),
}));
