/**
 * agentStore — pohon agen multi-agent (M-3): map agen by ID untuk
 * conversation aktif, di-update dari event `agent:update` dan di-hydrate
 * dari AgentList saat pindah conversation. Komponen subscribe selector
 * sempit (pola sama dengan taskStore).
 */

import { create } from "zustand";
import { agentList, type AgentInfo, type AgentUpdateEvent } from "../lib/wails";

interface AgentState {
  /** Agen conversation aktif, by id. */
  agents: Record<string, AgentInfo>;
  /** Urutan createdAt asc — pohon dibangun di komponen dari ini. */
  order: string[];
  convId: string | null;

  /** Ganti conversation: kosongkan lalu hydrate dari DB. */
  hydrate: (convId: string) => Promise<void>;
  clear: () => void;
  applyUpdate: (e: AgentUpdateEvent) => void;
  /** Setelah ChatStop/Cancel, event status bisa tertinggal — sinkron paksa. */
  refresh: (convId: string) => Promise<void>;
}

function touchAgent(state: AgentState, a: AgentInfo): AgentState {
  const agents = { ...state.agents, [a.id]: a };
  let order = state.order;
  if (!order.includes(a.id)) {
    order = [...order, a.id];
  }
  order.sort((x, y) => (agents[x]?.createdAt ?? 0) - (agents[y]?.createdAt ?? 0));
  return { ...state, agents, order };
}

export const useAgentStore = create<AgentState>((set, get) => ({
  agents: {},
  order: [],
  convId: null,

  hydrate: async (convId) => {
    if (get().convId === convId) return;
    set({ agents: {}, order: [], convId });
    const list = await agentList(convId);
    // Pindah conversation lagi saat fetch berjalan: buang hasilnya.
    if (get().convId !== convId) return;
    set((state) => {
      let next = state;
      for (const a of list) next = touchAgent(next, a);
      return next;
    });
  },

  clear: () => set({ agents: {}, order: [], convId: null }),

  applyUpdate: (e) =>
    set((state) => {
      // Event worker conversation lain (window chat lain) tidak relevan
      // untuk pohon yang tampil — tapi tetap terima kalau conv-nya sedang
      // aktif saja, supaya pohon tidak bocor antar conversation.
      if (state.convId !== e.convId) return state;
      return touchAgent(state, e.agent);
    }),

  refresh: async (convId) => {
    if (get().convId !== convId) return;
    const list = await agentList(convId);
    if (get().convId !== convId) return;
    set((state) => {
      let next = state;
      for (const a of list) next = touchAgent(next, a);
      return next;
    });
  },
}));

// Debug handle khusus build dev (inspeksi state dari devtools/e2e),
// sama seperti window.__chatStore dan window.__taskStore.
if (import.meta.env.DEV) {
  (window as unknown as { __agentStore?: unknown }).__agentStore = useAgentStore;
}
