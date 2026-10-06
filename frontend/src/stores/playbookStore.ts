/**
 * playbookStore — state management for Playbook execution (PLAN/08).
 * Tracks real-time playbook:step events per conversation, allowing
 * visual execution steppers, step history, and linked task inspections.
 */

import { create } from "zustand";
import type { PlaybookStepEvent } from "../lib/wails";

interface PlaybookState {
  /** Active playbook run per conversation ID. */
  activeRuns: Record<string, PlaybookStepEvent>;
  /** Step history per conversation ID. */
  stepHistory: Record<string, PlaybookStepEvent[]>;

  applyStepEvent: (e: PlaybookStepEvent) => void;
  clearRun: (convId: string) => void;
}

export const usePlaybookStore = create<PlaybookState>((set) => ({
  activeRuns: {},
  stepHistory: {},

  applyStepEvent: (e) =>
    set((state) => {
      const convId = e.convId;
      const history = state.stepHistory[convId] ?? [];
      const updatedHistory = [...history, e];

      return {
        activeRuns: {
          ...state.activeRuns,
          [convId]: e,
        },
        stepHistory: {
          ...state.stepHistory,
          [convId]: updatedHistory,
        },
      };
    }),

  clearRun: (convId) =>
    set((state) => {
      const { [convId]: _, ...remainingRuns } = state.activeRuns;
      return {
        activeRuns: remainingRuns,
      };
    }),
}));
