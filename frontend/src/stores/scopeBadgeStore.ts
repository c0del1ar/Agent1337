import { create } from "zustand";

/**
 * Badge delta scope (#30 gap): watcher backend mengirim event
 * programs:delta; Sidebar menandai proyek sampai panel Scope-nya
 * dibuka.
 */

interface ScopeBadgeState {
  badges: Record<string, true>;
  mark: (projectId: string) => void;
  clear: (projectId: string) => void;
}

export const useScopeBadgeStore = create<ScopeBadgeState>((set) => ({
  badges: {},
  mark: (projectId) => set((s) => ({ badges: { ...s.badges, [projectId]: true } })),
  clear: (projectId) =>
    set((s) => {
      if (!s.badges[projectId]) return s;
      const next = { ...s.badges };
      delete next[projectId];
      return { badges: next };
    }),
}));
