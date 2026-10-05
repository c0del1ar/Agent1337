/**
 * chatStore — percakapan aktif, pesan, streaming buffer, dan attachment
 * pending. Event chat:delta/chat:done masuk lewat lib/wails.ts.
 */

import { create } from "zustand";
import {
  conversationGet,
  type AttachmentInfo,
  type ConversationDetail,
  type ChatDeltaEvent,
  type ChatDoneEvent,
  type ChatMessageRow,
  type Conversation,
  type ProviderStatusEvent,
  type QueuedMessage,
} from "../lib/wails";

const PLACEHOLDER: ChatMessageRow = {
  id: "",
  conversationId: "",
  role: "assistant",
  content: "",
  createdAt: 0,
};

interface ChatState {
  conversations: Conversation[];
  activeConvId: string | null;
  loadingConv: boolean;
  messages: ChatMessageRow[];
  streaming: boolean;
  streamingMsgId: string | null;
  sendError: string | null;
  /** Giliran terakhir berhenti karena iteration cap — tawarkan Continue. */
  turnCapped: boolean;
  /** Detak kesehatan provider terakhir (provider:status, PLAN/01 §5). */
  providerStatus: ProviderStatusEvent | null;
  attachments: AttachmentInfo[];
  composerText: string;
  /** Pesan user yang menunggu giliran (PLAN/13 §5 #2). */
  queue: QueuedMessage[];
  onOpenTask: ((taskId: string) => void) | null;

  setConversations: (list: Conversation[]) => void;
  applyLocalUser: (convId: string, text: string) => void;
  setActive: (conv: ConversationDetail) => void;
  openConversation: (id: string) => Promise<void>;
  reset: () => void;
  applyDelta: (e: ChatDeltaEvent) => void;
  applyDone: (e: ChatDoneEvent) => Promise<void>;
  applyProviderStatus: (e: ProviderStatusEvent) => void;
  setSendError: (msg: string | null) => void;
  addAttachment: (a: AttachmentInfo) => void;
  removeAttachment: (id: string) => void;
  setComposerText: (text: string) => void;
  /**
   * Proyek yang percakapan BARU berikutnya ikuti (multi-workspace):
   * di-set tombol "New chat" di bawah sebuah project, dikonsumsi
   * ensureConversation saat percakapan benar-benar dibuat, dan dibuang
   * saat user membuka percakapan lain.
   */
  pendingWorkspaceId: string | null;
  setPendingWorkspace: (wsId: string | null) => void;
  setQueue: (list: QueuedMessage[]) => void;
  applyQueueEvent: (e: QueuedMessage) => void;
  dropQueued: (id: string) => void;
  setOpenTaskHandler: (fn: (taskId: string) => void) => void;
}

let loadToken = 0;

export const useChatStore = create<ChatState>((set, get) => ({
  conversations: [],
  activeConvId: null,
  loadingConv: false,
  messages: [],
  streaming: false,
  streamingMsgId: null,
  sendError: null,
  turnCapped: false,
  providerStatus: null,
  attachments: [],
  composerText: "",
  pendingWorkspaceId: null,
  queue: [],
  onOpenTask: null,

  setConversations: (list) => set({ conversations: list }),

  // Bubble user muncul seketika saat dikirim; DB reload menyusul di done.
  applyLocalUser: (convId, text) =>
    set((state) => ({
      turnCapped: false,
      messages: [
        ...state.messages,
        {
          id: "",
          conversationId: convId,
          role: "user",
          content: text,
          createdAt: Math.floor(Date.now() / 1000),
        },
      ],
    })),

  setActive: (conv) => {
    loadToken++;
    set({
      activeConvId: conv.id,
      messages: Array.isArray(conv.messages) ? conv.messages : [],
      loadingConv: false,
      streaming: false,
      streamingMsgId: null,
      sendError: null,
      turnCapped: false,
      attachments: [],
    });
  },

  openConversation: async (id: string) => {
    if (get().activeConvId === id && !get().loadingConv) {
      return;
    }

    const token = ++loadToken;
    // Set immediate active conversation ID & loading state to prevent UI freeze/race
    set({
      activeConvId: id,
      loadingConv: true,
      streaming: false,
      streamingMsgId: null,
      sendError: null,
      turnCapped: false,
      attachments: [],
      // Percakapan lain dibuka → rencana "chat baru di proyek X" batal.
      pendingWorkspaceId: null,
    });

    try {
      const detail = await conversationGet(id);
      // Discard stale out-of-order fetch if user moved to another chat
      if (token !== loadToken) return;

      if (detail) {
        set({
          activeConvId: detail.id,
          messages: Array.isArray(detail.messages) ? detail.messages : [],
          loadingConv: false,
          sendError: null,
        });
      } else {
        set({
          loadingConv: false,
          sendError: "Conversation not found or failed to load.",
        });
      }
    } catch (err) {
      if (token !== loadToken) return;
      set({
        loadingConv: false,
        sendError: `Failed to load conversation: ${String(err)}`,
      });
    }
  },

  reset: () => {
    loadToken++;
    set({
      activeConvId: null,
      loadingConv: false,
      messages: [],
      streaming: false,
      streamingMsgId: null,
      sendError: null,
      turnCapped: false,
      attachments: [],
    });
  },

  applyDelta: (e) =>
    set((state) => {
      if (e.convId !== state.activeConvId) return state;
      if (!state.streaming || state.streamingMsgId !== e.msgId) {
        // Placeholder assistant muncul pada delta pertama.
        return {
          ...state,
          streaming: true,
          streamingMsgId: e.msgId,
          messages: [
            ...state.messages,
            { ...PLACEHOLDER, id: e.msgId, conversationId: e.convId, content: e.delta },
          ],
        };
      }
      return {
        ...state,
        messages: state.messages.map((m) =>
          m.id === e.msgId ? { ...m, content: m.content + e.delta } : m,
        ),
      };
    }),

  applyDone: async (e) => {
    if (e.convId !== get().activeConvId) {
      set({ streaming: false, streamingMsgId: null });
      return;
    }
    set((state) => ({
      ...state,
      streaming: false,
      streamingMsgId: null,
      sendError: e.reason === "error" ? e.error ?? "unknown error" : null,
      // Cap = tawarkan lanjutan (PLAN/02 §8), bukan error.
      turnCapped: e.reason === "iteration_cap",
    }));
    // Muat ulang pesan dari DB agar tool call/result chips tampil.
    const detail = await conversationGet(e.convId);
    // Verifikasi kembali activeConvId tetap cocok setelah await
    if (detail && get().activeConvId === e.convId) {
      set({ messages: Array.isArray(detail.messages) ? detail.messages : [] });
    }
  },

  setSendError: (msg) => set({ sendError: msg }),

  applyProviderStatus: (e) => set({ providerStatus: { ...e, at: Date.now() } }),

  addAttachment: (a) =>
    set((state) => ({ ...state, attachments: [...state.attachments, a] })),

  removeAttachment: (id) =>
    set((state) => ({
      ...state,
      attachments: state.attachments.filter((a) => a.id !== id),
    })),

  setComposerText: (text) => set({ composerText: text }),

  setPendingWorkspace: (wsId) => set({ pendingWorkspaceId: wsId }),

  setQueue: (list) =>
    set({ queue: [...list].sort((a, b) => a.position - b.position) }),

  // position 0 berarti keluar dari antrean: dikirim, atau dibatalkan
  // user. Selain itu item masuk, selalu di ekor — urutan antrean global
  // dijaga backend, jadi UI tidak perlu menebak.
  applyQueueEvent: (e) =>
    set((state) => {
      const rest = state.queue.filter((q) => q.id !== e.id);
      if (!e.position) return { ...state, queue: rest };
      return { ...state, queue: [...rest, { ...e, position: rest.length + 1 }] };
    }),

  dropQueued: (id) =>
    set((state) => ({ ...state, queue: state.queue.filter((q) => q.id !== id) })),

  setOpenTaskHandler: (fn) => set({ onOpenTask: fn }),
}));

// Debug handle khusus build dev (inspeksi state dari devtools/e2e).
if (import.meta.env.DEV) {
  (window as unknown as { __chatStore?: unknown }).__chatStore = useChatStore;
}
