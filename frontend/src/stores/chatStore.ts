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
  messages: ChatMessageRow[];
  streaming: boolean;
  streamingMsgId: string | null;
  sendError: string | null;
  attachments: AttachmentInfo[];
  composerText: string;
  onOpenTask: ((taskId: string) => void) | null;

  setConversations: (list: Conversation[]) => void;
  setActive: (conv: ConversationDetail) => void;
  reset: () => void;
  applyDelta: (e: ChatDeltaEvent) => void;
  applyDone: (e: ChatDoneEvent) => Promise<void>;
  setSendError: (msg: string | null) => void;
  addAttachment: (a: AttachmentInfo) => void;
  removeAttachment: (id: string) => void;
  setComposerText: (text: string) => void;
  setOpenTaskHandler: (fn: (taskId: string) => void) => void;
}

export const useChatStore = create<ChatState>((set, get) => ({
  conversations: [],
  activeConvId: null,
  messages: [],
  streaming: false,
  streamingMsgId: null,
  sendError: null,
  attachments: [],
  composerText: "",
  onOpenTask: null,

  setConversations: (list) => set({ conversations: list }),

  setActive: (conv) =>
    set({
      activeConvId: conv.id,
      messages: Array.isArray(conv.messages) ? conv.messages : [],
      streaming: false,
      streamingMsgId: null,
      sendError: null,
      attachments: [],
    }),

  reset: () =>
    set({
      activeConvId: null,
      messages: [],
      streaming: false,
      streamingMsgId: null,
      sendError: null,
      attachments: [],
    }),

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
    }));
    // Muat ulang pesan dari DB agar tool call/result chips tampil.
    const detail = await conversationGet(e.convId);
    if (detail) {
      set({ messages: detail.messages });
    }
  },

  setSendError: (msg) => set({ sendError: msg }),

  addAttachment: (a) =>
    set((state) => ({ ...state, attachments: [...state.attachments, a] })),

  removeAttachment: (id) =>
    set((state) => ({
      ...state,
      attachments: state.attachments.filter((a) => a.id !== id),
    })),

  setComposerText: (text) => set({ composerText: text }),

  setOpenTaskHandler: (fn) => set({ onOpenTask: fn }),
}));
