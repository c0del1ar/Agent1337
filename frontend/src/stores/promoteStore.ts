import { create } from "zustand";
import type { Finding } from "../lib/wails";

/**
 * Handoff promote-to-finding (#22 gap): TaskDetailDrawer menaruh draft
 * di sini; Sidebar yang memilikikan FindingsPanel mengambilnya, membuka
 * panel proyek terkait, lalu mengosongkan antrean.
 */

export interface PromoteRequest {
  projectId: string;
  draft: Finding;
}

interface PromoteState {
  pending: PromoteRequest | null;
  request: (r: PromoteRequest) => void;
  consume: () => PromoteRequest | null;
}

export const usePromoteStore = create<PromoteState>((set, get) => ({
  pending: null,
  request: (r) => set({ pending: r }),
  consume: () => {
    const p = get().pending;
    if (p) set({ pending: null });
    return p;
  },
}));
