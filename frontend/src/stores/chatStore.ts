/**
 * chatStore — percakapan aktif, pesan, streaming buffer, dan attachment
 * pending. Event chat:delta/chat:done masuk lewat lib/wails.ts.
 */

import { create } from "zustand";
import {
  conversationGet,
  partialTurnReason,
  type AgentMode,
  type AttachmentInfo,
  type ConversationDetail,
  type ChatDeltaEvent,
  type ChatContextEvent,
  type ChatPlaybackEvent,
  type ChatDoneEvent,
  type ChatMessageRow,
  type PartialTurnReason,
  type ChatResetEvent,
  type MCPElicitEvent,
  type ChatRetryEvent,
  type ChatThoughtEvent,
  type ChatToolEvent,
  type ChatTurnStartEvent,
  type AskUserEvent,
  type Conversation,
  type ProviderStatusEvent,
  type QueuedMessage,
} from "../lib/wails";
import { contextAnnouncementFor, contextOutcomeKey } from "../lib/contextNoticeText";

/**
 * Satu kegagalan giliran, sudah diklasifikasikan backend (`kind`) supaya
 * judul kartu dan aksi lanjutan konsisten di seluruh UI.
 */
export interface ChatError {
  message: string;
  kind?: string;
  canContinue: boolean;
  userMessageId?: string;
}

/** Draft composer (teks + attachment) per percakapan (F20). */
export interface ChatDraft {
  text: string;
  attachments: AttachmentInfo[];
}

/**
 * Satu potongan timeline giliran berjalan (chatflow terjalin ala agent
 * modern): teks yang dialirkan model dan baris tool BERDAMPING dalam
 * urutan kejadian — bukan blok langkah terpisah di atas jawaban.
 * Saat chat:done, tampilan digantikan versi DB yang membawa leadText
 * per tool call (dipersist backend), jadi timeline tidak hilang.
 */
export type TurnSegment =
  | { kind: "text"; text: string }
  | {
      kind: "tool";
      tool: string;
      taskId?: string;
      status?: string;
      args?: Record<string, unknown>;
    };

/**
 * Batas buffer thought live. Cukup untuk beberapa layar ekor reasoning;
 * teks penuh tetap tersimpan di DB dan tampil dari riwayat.
 */
const LIVE_THOUGHT_BUFFER_MAX = 20000;

interface ChatState {
  conversations: Conversation[];
  backgroundTurns: Record<string, LiveTurn>;
  finishedStreams: Record<string, string>;
  turnOrders: Record<string, number>;
  playbackTruncated: boolean;
  livePlayback: ChatPlaybackEvent[];
  activeConvId: string | null;
  loadingConv: boolean;
  historyError: "load" | "refresh" | null;
  refreshHistory: () => Promise<void>;
  finalMessageId: string | null;
  messages: ChatMessageRow[];
  streaming: boolean;
  streamingMsgId: string | null;
  activeRunId: string | null;
  /**
   * Tool call yang diumumkan backend (chat:tool) selama giliran berjalan,
   * terbaru di ekor — UI menampilkan aktivitas nyata di fase tool, bukan
   * spinner kosong. Dibersihkan saat delta teks mengalir lagi / giliran tamat.
   */
  turnTools: { tool: string; taskId?: string }[];
  /**
   * Timeline live giliran berjalan: teks + tool row terjalin sesuai
   * urutan kejadian (lihat TurnSegment). Digantikan tampilan DB saat
   * chat:done — backend mempersist leadText per tool call.
   */
  turnSegments: TurnSegment[];
  /**
   * Giliran sudah selesai (chat:done) tapi riwayat DB-nya belum tiba.
   * Selama ini timeline live tetap dirender TANPA indikator kerja, jadi
   * jawaban tidak hilang sekejap lalu muncul lagi ("pesan hantu").
   */
  finalizing: boolean;
  /**
   * Timestamp mulai giliran (ms) — dipakai strip aktivitas live
   * (elapsed timer, vibe ZCode goal-header). 0 bila tidak streaming.
   */
  turnStartedAt: number;
  /**
   * Koneksi provider terputus dan loop sedang menunggu backoff
   * (chat:retry). Ditampilkan sebagai status "reconnecting", bukan
   * error — delta berikutnya otomatis membersihkannya.
   */
  turnRetrying: Omit<ChatRetryEvent, "convId" | "msgId"> | null;
  /**
   * Error giliran terakhir, ditampilkan SEKALI di panel sticky di atas
   * composer. Baris `system_error` yang sama tidak dirender lagi di
   * timeline; error lama (dari giliran sebelumnya) tetap jadi riwayat.
   */
  chatError: ChatError | null;
  /**
   * Form elicitation MCP yang menunggu jawaban user (mcp:elicit).
   * Kartu form tampil di timeline chat; call server MEMBLOKIR sampai
   * dijawab (atau timeout — event mcp:elicit_closed membersihkannya).
   */
  elicitations: MCPElicitEvent[];
  /**
   * Pertanyaan `ask_user` yang menunggu jawaban (chat:ask). Giliran
   * MEMBLOKIR selama ini — kartu pilihan tampil di timeline, dan
   * jawabannya menjadi tool result giliran yang sama.
   */
  asks: AskUserEvent[];
  /**
   * Thinking model: akumulasi fragmen thought (chat:thought) giliran
   * berjalan — tampil live di blok thinking. Setelah done, teks thought
   * dibaca dari kolom reasoning baris pesan (DB), bukan dari buffer ini.
   */
  turnThoughts: string;
  /** Giliran terakhir berhenti di tengah jawaban — tawarkan Continue. */
  turnPartial: false | PartialTurnReason;
  partialRunId: string | null;
  contextNotice: ChatContextEvent | null;
  applyContextNotice: (event: ChatContextEvent) => void;
  /**
   * Teks pengumuman sopan terakhir untuk penyesuaian in-turn (pembaca
   * layar). Disimpan di store supaya live region yang selalu terpasang
   * selama giliran aktif bisa membacanya; region harus SUDAH ada di DOM
   * sebelum isi pertama tiba, kalau tidak pembaca layar tidak mengumumkan.
   */
  contextAnnouncement: string;
  /**
   * Giliran terakhir berakhir dengan task masih diparkir di confirmation
   * gate — tampilkan "menunggu persetujuan", bukan kondisi selesai.
   * Giliran lanjutan datang otomatis dari backend setelah user memutuskan
   * (ResumeAfterGate), tanpa aksi user di composer.
   */
  turnAwaitingGate: boolean;
  /** Detak kesehatan provider terakhir (provider:status, PLAN/01 §5). */
  providerStatus: ProviderStatusEvent | null;
  providerConfigured: boolean | null;
  setProviderConfigured: (configured: boolean | null) => void;
  attachments: AttachmentInfo[];
  composerText: string;
  /** Draft tersimpan per conversation id (kunci "__new__" untuk chat baru). */
  drafts: Record<string, ChatDraft>;
  autonomyMode: AgentMode;
  setAutonomyMode: (m: AgentMode) => void;
  /** Pesan user yang menunggu giliran (PLAN/13 §5 #2). */
  queue: QueuedMessage[];
  onOpenTask: ((taskId: string) => void) | null;
  workVisibility: Record<string, boolean>;
  setWorkVisibility: (messageId: string, open: boolean) => void;

  setConversations: (list: Conversation[]) => void;
  applyLocalUser: (convId: string, text: string, receipt?: Partial<ChatMessageRow>) => void;
  setActive: (conv: ConversationDetail) => void;
  openConversation: (id: string) => Promise<void>;
  reset: () => void;
  applyDelta: (e: ChatDeltaEvent) => void;
  applyThought: (e: ChatThoughtEvent) => void;
  applyDone: (e: ChatDoneEvent) => Promise<void>;
  applyToolEvent: (e: ChatToolEvent) => void;
  /** Stream putus mid-generation: buang teks in-flight, attempt baru mulai bersih. */
  applyReset: (e: ChatResetEvent) => void;
  /** Koneksi putus — loop menunggu backoff; tampilkan "reconnecting". */
  applyRetry: (e: ChatRetryEvent) => void;
  /** Form elicitation baru dari server MCP (mcp:elicit). */
  applyElicit: (e: MCPElicitEvent) => void;
  /** Form elicitation ditutup tanpa jawaban (mcp:elicit_closed). */
  applyElicitClosed: (e: { id: string }) => void;
  /** Pertanyaan ask_user baru (chat:ask). */
  applyAsk: (e: AskUserEvent) => void;
  /** Pertanyaan ditutup tanpa jawaban (chat:ask_closed). */
  applyAskClosed: (e: { id: string }) => void;
  /** Optimis: tandai giliran mulai SEKETIKA saat submit, sebelum delta pertama. */
  beginTurn: (convId: string) => void;
  /**
   * Backend mengonfirmasi giliran mulai (chat:turn_start). Dipakai untuk
   * giliran yang tidak dipicu composer — Continue, resume gate, antrean —
   * supaya UI menampilkan indikator alih-alih diam sampai token pertama.
   */
  applyTurnStart: (e: ChatTurnStartEvent) => void;
  /** Rollback beginTurn kalau chatSend gagal sebelum satu delta pun tiba. */
  cancelPendingTurn: () => void;
  applyProviderStatus: (e: ProviderStatusEvent) => void;
  setChatError: (msg: string | null) => void;
  /** Tutup panel error tanpa menyentuh riwayat pesan. */
  dismissChatError: () => void;
  addAttachment: (a: AttachmentInfo) => void;
  removeAttachment: (id: string) => void;
  setAttachmentReference: (id: string, referenceOnly: boolean) => void;
  setComposerText: (text: string) => void;
  /**
   * consumeSubmittedDraft menghapus hanya snapshot teks/attachment yang
   * dikirim untuk percakapan asal, tanpa menyentuh percakapan aktif lain
   * atau draft yang lebih baru di percakapan yang sama.
   */
  consumeSubmittedDraft: (
    draftKey: string,
    submitted: { text: string; attachmentIds: string[]; references?: Map<string, boolean | undefined> },
  ) => void;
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
  dropDraft: (convId: string) => void;
}

let loadToken = 0;
let turnCompletionToken = 0;
// Request generation untuk daftar percakapan. Setiap request baru dan
// setiap mutasi lokal (create/delete/setConversations langsung) menaikkan
// token ini, sehingga respons list lama tidak bisa menimpa state lebih baru.
let conversationListRequestToken = 0;

/** Mulai request conversationList baru; hanya token terbaru yang boleh apply. */
export function beginConversationListRequest(): number {
  conversationListRequestToken += 1;
  return conversationListRequestToken;
}

export function isConversationListRequestCurrent(token: number): boolean {
  return token === conversationListRequestToken;
}

/** Batalkan semua request list yang masih in-flight (mutasi lokal). */
export function invalidateConversationListRequests(): void {
  conversationListRequestToken += 1;
}

/** Current conversation navigation generation; used by async create flows. */
export function getChatNavigationToken(): number {
  return loadToken;
}

/** Current turn generation; invalidated by any newer turn or navigation. */
export function getChatTurnToken(): number {
  return turnCompletionToken;
}

/**
 * startTurnState — keadaan live yang bersih untuk giliran baru. Semua
 * pemicu giliran (composer, Continue, resume gate, antrean) memakai
 * bentuk yang sama: streaming menyala, timeline/thought/tool lama
 * dibuang, dan banner hasil giliran sebelumnya hilang.
 */
function startTurnState() {
  return {
    streaming: true,
    streamingMsgId: null,
    activeRunId: null,
    turnSegments: [] as TurnSegment[],
    turnThoughts: "",
    turnTools: [] as { tool: string; taskId?: string }[],
    turnRetrying: null,
    chatError: null,
    turnPartial: false as const,
    partialRunId: null,
    contextNotice: null,
    contextAnnouncement: "",
    playbackTruncated: false,
    livePlayback: [] as ChatPlaybackEvent[],
    turnAwaitingGate: false,
    finalizing: false,
    turnStartedAt: Date.now(),
  };
}

const emptyLiveTurn = {
  ...startTurnState(),
  streaming: false,
  turnStartedAt: 0,
  finalMessageId: null as string | null,
  asks: [] as AskUserEvent[],
  elicitations: [] as MCPElicitEvent[],
};

type LiveTurn = Pick<ChatState, keyof typeof emptyLiveTurn>;

function liveTurnOf(state: LiveTurn): LiveTurn {
  const keys = Object.keys(emptyLiveTurn) as (keyof LiveTurn)[];
  return Object.fromEntries(keys.map((key) => [key, state[key]])) as LiveTurn;
}

function switchLiveTurn(state: ChatState, to: string | null) {
  const backgroundTurns = { ...state.backgroundTurns };
  if (state.activeConvId && state.activeConvId !== to) {
    if (state.streaming || state.turnAwaitingGate || state.chatError || state.asks.length || state.elicitations.length) {
      backgroundTurns[state.activeConvId] = liveTurnOf(state);
    } else {
      delete backgroundTurns[state.activeConvId];
    }
  }
  const incoming = to ? backgroundTurns[to] : undefined;
  if (to) delete backgroundTurns[to];
  return { ...emptyLiveTurn, ...incoming, backgroundTurns };
}

function queuePositions(queue: QueuedMessage[]) {
  const positions = new Map<string, number>();
  return queue.map((item) => {
    const position = (positions.get(item.convId) ?? 0) + 1;
    positions.set(item.convId, position);
    return item.position === position ? item : { ...item, position };
  });
}

export const useChatStore = create<ChatState>((set, get) => {
  // Project inactive chats onto the existing live renderer's state shape.
  // Only the conversation-owned fields are saved from a background reducer.
  const setTurn = (
    convId: string | undefined,
    update: (state: ChatState) => Partial<ChatState>,
    msgId?: string | null,
    playback?: ChatPlaybackEvent,
  ) => set((state) => {
    if (convId && msgId && state.finishedStreams[convId] === msgId) return state;
    const visible = !convId || convId === state.activeConvId;
    const view = visible ? state : {
      ...state,
      ...emptyLiveTurn,
      ...state.backgroundTurns[convId],
      activeConvId: convId,
      messages: [],
    };
    if (playback && msgId && view.streamingMsgId && msgId !== view.streamingMsgId) return state;
    // Even after eviction from the replay tail an old packet is not new text.
    if (playback?.sequence && view.livePlayback.length &&
        (view.livePlayback.length >= 384 || view.playbackTruncated) &&
        playback.sequence < view.livePlayback[0].sequence) return state;
    if (playback?.sequence && view.livePlayback.some((event) => event.sequence === playback.sequence)) return state;
    const patch = update(view);
    const record = playback?.sequence &&
      (playback.name !== "chat:context" || playback.payload.runId === view.activeRunId);
    if (patch === view && !record) return state;
    const next = record && playback
      ? { ...(patch === view ? {} : patch), livePlayback: [...view.livePlayback, playback].slice(-384) }
      : patch;
    if (visible) return next;
    return {
      turnOrders: next.turnOrders ?? state.turnOrders,
      finishedStreams: next.finishedStreams ?? state.finishedStreams,
      backgroundTurns: {
        ...state.backgroundTurns,
        [convId]: liveTurnOf({ ...view, ...next }),
      },
    };
  });

  const restorePlayback = (convId: string, active: NonNullable<ConversationDetail["activeTurn"]>) => {
    const state = get();
    if (state.activeConvId !== convId || state.finishedStreams[convId] === active.messageId ||
        (state.activeRunId && state.activeRunId !== active.runId) ||
        (state.streamingMsgId && state.streamingMsgId !== active.messageId)) return;
    if (active.order && active.order < (state.turnOrders[convId] ?? 0)) return;
    const snapshot = active.playback ?? [];
    const local = state.livePlayback;
    if (!snapshot.some((event) => !local.some((received) => received.sequence === event.sequence))) return;
    const all = new Map<number, ChatPlaybackEvent>();
    for (const event of [...snapshot, ...local]) all.set(event.sequence, event);
    set({
      ...startTurnState(),
      playbackTruncated: !!active.playbackTruncated,
      activeRunId: active.runId,
      streamingMsgId: active.messageId,
      turnStartedAt: active.startedAt,
    });
    for (const item of [...all.values()].sort((a, b) => a.sequence - b.sequence)) {
      switch (item.name) {
        case "chat:delta": state.applyDelta(item.payload); break;
        case "chat:thought": state.applyThought(item.payload); break;
        case "chat:tool": state.applyToolEvent(item.payload); break;
        case "chat:reset": state.applyReset(item.payload); break;
        case "chat:retry": state.applyRetry(item.payload); break;
        case "chat:context": state.applyContextNotice(item.payload); break;
      }
    }
  };

  const closePrompt = (key: "asks" | "elicitations", id: string) => set((state) => {
    const backgroundTurns = { ...state.backgroundTurns };
    for (const [convId, turn] of Object.entries(backgroundTurns)) {
      if (turn[key].some((prompt) => prompt.id === id)) {
        backgroundTurns[convId] = { ...turn, [key]: turn[key].filter((prompt) => prompt.id !== id) };
      }
    }
    return { [key]: state[key].filter((prompt) => prompt.id !== id), backgroundTurns };
  });

  return {
  conversations: [],
  backgroundTurns: {},
  finishedStreams: {},
  turnOrders: {},
  playbackTruncated: false,
  livePlayback: [],
  activeConvId: null,
  loadingConv: false,
  historyError: null,
  finalMessageId: null,
  messages: [],
  streaming: false,
  streamingMsgId: null,
  activeRunId: null,
  turnTools: [],
  turnSegments: [],
  turnStartedAt: 0,
  finalizing: false,
  turnRetrying: null,
  chatError: null,
  elicitations: [],
  asks: [],
  turnThoughts: "",
  turnPartial: false,
  partialRunId: null,
  contextNotice: null,
  contextAnnouncement: "",
  turnAwaitingGate: false,
  providerStatus: null,
  providerConfigured: null,
  attachments: [],
  composerText: "",
  drafts: {},
  autonomyMode: "standard",
  setAutonomyMode: (m) => set({ autonomyMode: m }),
  pendingWorkspaceId: null,
  queue: [],
  onOpenTask: null,
  workVisibility: {},
  setWorkVisibility: (messageId, open) => set((state) => ({
    workVisibility: { ...state.workVisibility, [messageId]: open },
  })),

  setConversations: (list) => {
    invalidateConversationListRequests();
    set({ conversations: list });
  },

  // User receipts can arrive after a run starts or while another run is active.
  // Context notices belong to the run and reset when the next run starts.
  applyLocalUser: (convId, text, receipt) =>
    set((state) => {
      if (convId !== state.activeConvId || state.loadingConv ||
          state.messages.some((message) => receipt?.id && message.id === receipt.id)) return state;
      return {
        turnPartial: false,
        partialRunId: null,
        turnAwaitingGate: false,
        messages: [
          ...state.messages,
          {
            id: "",
            conversationId: convId,
            role: "user",
            content: text,
            createdAt: Math.floor(Date.now() / 1000),
            ...receipt,
          },
        ],
      };
    }),

  setActive: (conv) => {
    loadToken++;
    turnCompletionToken++;
    set((state) => {
      const prevKey = state.activeConvId ?? "__new__";
      const drafts: Record<string, ChatDraft> = { ...state.drafts };
      const prevDraft: ChatDraft = { text: state.composerText, attachments: state.attachments };
      let nextDraft = drafts[conv.id];
      if (!nextDraft && prevKey === "__new__") {
        // New conversation created from the unsent new-chat draft: move it
        // to the real conversation id instead of leaving it behind.
        nextDraft = prevDraft;
        drafts[conv.id] = prevDraft;
        delete drafts["__new__"];
      } else {
        drafts[prevKey] = prevDraft;
      }
      if (!nextDraft) nextDraft = { text: "", attachments: [] };
      return {
        ...switchLiveTurn(state, conv.id),
        activeConvId: conv.id,
        messages: Array.isArray(conv.messages) ? conv.messages : [],
        loadingConv: false,
        historyError: null,
        autonomyMode: "standard",
        composerText: nextDraft.text,
        attachments: nextDraft.attachments,
        drafts,
        asks: [],
      };
    });
  },

  openConversation: async (id: string) => {
    if (get().activeConvId === id && !get().loadingConv && !get().historyError) {
      return;
    }

    const token = ++loadToken;
    turnCompletionToken++;
    // Set immediate active conversation ID & loading state to prevent UI freeze/race.
    // Simpan draft percakapan lama dan pulihkan draft percakapan tujuan.
    set((state) => {
      const prevKey = state.activeConvId ?? "__new__";
      const drafts: Record<string, ChatDraft> = { ...state.drafts };
      drafts[prevKey] = { text: state.composerText, attachments: state.attachments };
      const nextDraft = drafts[id] ?? { text: "", attachments: [] };
      return {
        ...switchLiveTurn(state, id),
        activeConvId: id,
        loadingConv: true,
        historyError: null,
        messages: [],
        autonomyMode: "standard",
        composerText: nextDraft.text,
        attachments: nextDraft.attachments,
        drafts,
        // Percakapan lain dibuka → rencana "chat baru di proyek X" batal.
        pendingWorkspaceId: null,
      };
    });

    try {
      const startedAt = turnCompletionToken;
      let detail = await conversationGet(id);
      if (token === loadToken && startedAt !== turnCompletionToken && !get().streaming) {
        detail = await conversationGet(id);
      }
      // Discard stale out-of-order fetch if user moved to another chat
      if (token !== loadToken) return;

      if (detail?.id === id && detail.messages.every((message) => message.conversationId === id)) {
        // An acknowledged queue item has not started a new turn yet.
        const last = detail.messages.findLast((message) => message.submissionState !== "queued");
        const partial = partialTurnReason(last?.responseState);
        const activeTurn = detail.activeTurn;
        const active = activeTurn &&
          (!activeTurn.order || activeTurn.order >= (get().turnOrders[id] ?? 0)) &&
          !detail.messages.some((message) => message.id === activeTurn.messageId)
          ? activeTurn
          : undefined;
        set({
          turnPartial: get().streaming ? false : partial,
          partialRunId: !get().streaming && partial ? last?.runId ?? null : null,
          ...(active && !get().activeRunId && get().finishedStreams[id] !== active.messageId ? {
            streaming: true,
            ...(active.order ? { turnOrders: { ...get().turnOrders, [id]: active.order } } : {}),
            playbackTruncated: !!active.playbackTruncated,
            activeRunId: active.runId,
            streamingMsgId: active.messageId,
            turnStartedAt: active.startedAt,
          } : {}),
          messages: Array.isArray(detail.messages) ? detail.messages : [],
          loadingConv: false,
          chatError: null,
        });
        if (active) restorePlayback(id, active);
      } else {
        set({ loadingConv: false, historyError: "load" });
      }
    } catch {
      if (token !== loadToken) return;
      set({ loadingConv: false, historyError: "load" });
    }
  },

  refreshHistory: async () => {
    const { activeConvId, historyError, finalMessageId, streaming } = get();
    if (!activeConvId) return;
    if (historyError === "load") {
      await get().openConversation(activeConvId);
      return;
    }
    const navigation = loadToken;
    const completion = turnCompletionToken;
    const detail = await conversationGet(activeConvId).catch(() => null);
    if (navigation !== loadToken || completion !== turnCompletionToken) return;
    if (
      detail?.id !== activeConvId ||
      detail.messages.some((message) => message.conversationId !== activeConvId) ||
      (finalMessageId && !detail.messages.some((message) => message.id === finalMessageId))
    ) {
      set({ historyError: "refresh" });
      return;
    }
    set({
      messages: detail.messages,
      historyError: null,
      finalMessageId: null,
      ...(streaming ? {} : { turnSegments: [], turnThoughts: "", finalizing: false }),
    });
  },

  reset: () => {
    loadToken++;
    turnCompletionToken++;
    set((state) => {
      const drafts: Record<string, ChatDraft> = { ...state.drafts };
      if (state.activeConvId) {
        drafts[state.activeConvId] = { text: state.composerText, attachments: state.attachments };
      }
      return {
        ...switchLiveTurn(state, null),
        activeConvId: null,
        loadingConv: false,
        historyError: null,
        messages: [],
        autonomyMode: "standard",
        composerText: "",
        attachments: [],
        drafts,
        asks: [],
      };
    });
  },

  applyDelta: (e) =>
    setTurn(e.convId, (state) => {
      if (e.convId !== state.activeConvId ||
          (e.msgId && state.streamingMsgId && e.msgId !== state.streamingMsgId)) return state;
      // Teks mengalir lagi setelah fase tool — bersihkan jejak tool sekali
      // (delta berikutnya melihat array sudah kosong, tanpa churn state).
      const toolsCleared = state.turnTools.length > 0 ? { turnTools: [] } : null;
      // Timeline live: delta menempel ke segmen teks terakhir, atau
      // membuka segmen baru setelah tool row — urutan kejadian terjaga.
      // Placeholder per-pesan tidak dipakai lagi: bubble giliran
      // merender turnSegments, dan tampilan final datang dari DB saat
      // chat:done (backend mempersist leadText per tool call).
      const segs = [...state.turnSegments];
      const last = segs[segs.length - 1];
      if (last && last.kind === "text") {
        segs[segs.length - 1] = { kind: "text", text: last.text + e.delta };
      } else {
        segs.push({ kind: "text", text: e.delta });
      }
      return {
        ...state,
        ...toolsCleared,
        streaming: true,
        streamingMsgId: e.msgId,
        turnRetrying: null,
        turnSegments: segs,
      };
    }, e.msgId, { name: "chat:delta", payload: e, sequence: e.sequence ?? 0 }),

  applyReset: (e) =>
    setTurn(e.convId, (state) => {
      if (e.convId !== state.activeConvId ||
          (e.msgId && state.streamingMsgId && e.msgId !== state.streamingMsgId)) return state;
      // Attempt baru meregenerasi dari awal: buang SEMUA segmen teks
      // di ekor timeline (generasi in-flight) — tool row dipertahankan.
      const segs = [...state.turnSegments];
      let cut = segs.length;
      while (cut > 0 && segs[cut - 1].kind === "text") cut--;
      if (e.replacement && state.streaming && e.msgId === state.streamingMsgId) {
        return {
          ...state, turnRetrying: null,
          turnSegments: [...segs.slice(0, cut), { kind: "text", text: e.replacement }],
        };
      }
      if (e.replacement || cut === segs.length) return state;
      return { ...state, turnSegments: segs.slice(0, cut) };
    }, e.msgId, { name: "chat:reset", payload: e, sequence: e.sequence ?? 0 }),

  applyRetry: (e) =>
    setTurn(e.convId, (state) => {
      if (e.convId !== state.activeConvId ||
          (e.msgId && state.streamingMsgId && e.msgId !== state.streamingMsgId)) return state;
      return {
        ...state,
        turnRetrying: {
          attempt: e.attempt, max: e.max, error: e.error,
          ...(e.retryAt ? { retryAt: e.retryAt } : {}),
          ...(e.kind ? { kind: e.kind } : {}),
        },
      };
    }, e.msgId, { name: "chat:retry", payload: e, sequence: e.sequence ?? 0 }),

  applyElicit: (e) =>
    setTurn(e.convId, (state) => {
      // Elicitation tanpa convId (call di luar giliran) tetap tampil —
      // hanya saja tidak difilter per percakapan.
      if (e.convId && e.convId !== state.activeConvId) return state;
      if (state.elicitations.some((x) => x.id === e.id)) return state;
      return { ...state, elicitations: [...state.elicitations, e] };
    }),

  applyElicitClosed: (e) => closePrompt("elicitations", e.id),

  applyAsk: (e) =>
    setTurn(e.convId, (state) => {
      if (e.convId && e.convId !== state.activeConvId) return state;
      if (state.asks.some((x) => x.id === e.id)) return state;
      return { ...state, asks: [...state.asks, e] };
    }),

  applyAskClosed: (e) => closePrompt("asks", e.id),

  applyDone: async (e) => {
    const visible = e.convId === get().activeConvId;
    let applied = false;
    setTurn(e.convId, (state) => {
      if (state.activeRunId && e.runId && e.runId !== state.activeRunId) return state;
      if (state.streamingMsgId && e.msgId && e.msgId !== state.streamingMsgId) return state;
      const finished = e.msgId ?? state.streamingMsgId;
      applied = true;
      if (visible) ++turnCompletionToken;
      const partial = partialTurnReason(e.reason);
      return {
        ...(finished ? { finishedStreams: { ...state.finishedStreams, [e.convId]: finished } } : {}),
        streaming: false,
        streamingMsgId: null,
        activeRunId: null,
        finalMessageId: e.reason !== "error" ? e.msgId ?? null : null,
        turnTools: [],
        turnRetrying: null,
        // Giliran selesai = tidak ada pertanyaan yang masih bisa dijawab.
        asks: [],
        elicitations: [],
        livePlayback: [],
        // Timeline live TETAP tampil sampai riwayat DB tiba (finalizing):
        // kalau dibuang sekarang, jawaban yang sudah terbaca menghilang
        // sekejap lalu muncul lagi — terlihat seperti pesan hantu.
        finalizing: visible && (state.turnSegments.length > 0 || state.turnThoughts !== ""),
        ...(visible ? {} : { turnSegments: [], turnThoughts: "" }),
        // Satu kegagalan = satu kartu. `kind` datang dari backend, jadi
        // judul kartu tidak lagi ditebak dari teks pesan; `canContinue`
        // menandai partial work sudah tersimpan dan bisa dilanjutkan.
        chatError:
          e.reason === "error"
            ? { message: e.error ?? "The turn failed.", kind: e.kind, canContinue: !e.userMessageId, userMessageId: e.userMessageId }
            : null,
        turnPartial: partial,
        partialRunId: partial ? e.runId ?? null : null,
        // waiting_approval = giliran berakhir menunggu keputusan gate;
        // lanjutannya otomatis dari backend setelah user memutuskan.
        turnAwaitingGate: e.reason === "waiting_approval",
      };
    });
    if (visible && applied) await get().refreshHistory();
  },

  applyThought: (e) =>
    setTurn(e.convId, (state) => {
      if (e.convId !== state.activeConvId ||
          (e.msgId && state.streamingMsgId && e.msgId !== state.streamingMsgId)) return state;
      const next = state.turnThoughts + e.delta;
      // Buffer live hanya untuk tampilan; teks lengkap dipersist backend
      // dan dibaca dari riwayat setelah giliran selesai. Menyimpan
      // puluhan ribu karakter berarti konkatenasi O(n) tiap fragmen dan
      // string besar yang dipertahankan sampai chat:done — jadi simpan
      // ekornya saja.
      if (next.length > LIVE_THOUGHT_BUFFER_MAX) {
        return { ...state, turnThoughts: next.slice(next.length - LIVE_THOUGHT_BUFFER_MAX) };
      }
      return { ...state, turnThoughts: next };
    }, e.msgId, { name: "chat:thought", payload: e, sequence: e.sequence ?? 0 }),

  applyToolEvent: (e) =>
    setTurn(e.convId, (state) => {
      if (e.convId !== state.activeConvId ||
          (e.msgId && state.streamingMsgId && e.msgId !== state.streamingMsgId)) return state;
      // Timeline live: event pengumuman (tanpa status) membuka baris;
      // event penyelesaian (ber-status) MEMPERBARUI baris yang sama —
      // dicocokkan lewat taskId, atau baris terakhir tool yang sama
      // yang masih terbuka (pengumuman tidak membawa taskId, jadi
      // pencocokan taskId saja membuat setiap tool muncul dua kali:
      // "RUNNING" di posisi annons + "COMPLETED" di posisi selesai).
      const segs = [...state.turnSegments];
      if (e.status) {
        let idx = -1;
        for (let i = segs.length - 1; i >= 0; i--) {
          const s = segs[i];
          if (s.kind !== "tool" || s.tool !== e.tool) continue;
          if ((s.taskId && s.taskId === e.taskId) || (!s.taskId && !s.status)) {
            idx = i;
            break;
          }
        }
        const seg = {
          kind: "tool" as const,
          tool: e.tool,
          taskId: e.taskId,
          status: e.status,
          args: e.args,
        };
        if (idx >= 0) {
          const prev = segs[idx];
          if (prev.kind === "tool" && !seg.args && prev.args) seg.args = prev.args;
          segs[idx] = seg;
        } else {
          segs.push(seg);
        }
      } else {
        // Pengumuman persis satu per call dari loop — selalu baris baru.
        segs.push({
          kind: "tool",
          tool: e.tool,
          taskId: e.taskId,
          status: e.status,
          args: e.args,
        });
      }
      // Trail aktivitas ("Running X…"): hanya PENGUMUMAN yang menambah
      // baris; event ber-status memperbarui timeline saja.
      let turnTools = state.turnTools;
      if (!e.status) {
        const last = turnTools[turnTools.length - 1];
        if (!(last && last.tool === e.tool && last.taskId === e.taskId)) {
          turnTools = [...turnTools, { tool: e.tool, taskId: e.taskId }].slice(-8);
        }
      }
      return { ...state, turnTools, turnSegments: segs };
    }, e.msgId, { name: "chat:tool", payload: e, sequence: e.sequence ?? 0 }),

  beginTurn: (convId) => {
    if (get().activeConvId !== convId) return;
    turnCompletionToken++;
    set(startTurnState());
  },

  applyContextNotice: (event) =>
    setTurn(event.convId, (state) => {
      // Event milik run dan percakapan aktif saja; yang lain dibuang.
      if (event.convId !== state.activeConvId || event.runId !== state.activeRunId) return state;
      const current = state.contextNotice;
      // Pembaruan in-turn tidak boleh menghapus batas riwayat, tanda terima
      // input, atau status ringkasan tersimpan dari notice awal. Revision
      // monoton per run: duplikat dan revisi basi diabaikan.
      if (event.inTurn) {
        const previous = current?.inTurn;
        if (previous && event.inTurn.revision <= previous.revision) return state;
        // Announce only when the visible OUTCOME changes: disposition,
        // exchange count, or provider evidence — never the estimate alone.
        const changed = contextOutcomeKey(event.inTurn) !== contextOutcomeKey(previous);
        const announcement = changed ? contextAnnouncementFor(event.inTurn) : state.contextAnnouncement;
        // Notice awal (riwayat) datang dengan runId yang sama; bila belum
        // ada, penyesuaian in-turn pertama berdiri sendiri.
        return {
          contextNotice: {
            ...(current ?? {
              convId: event.convId,
              runId: event.runId,
              estimatedTokens: 0,
              inputBudget: event.inTurn.inputBudget,
              omittedMessages: 0,
              compactedMessages: 0,
            }),
            inTurn: event.inTurn,
            // Estimasi terbaru menggambarkan request yang benar-benar dikirim.
            estimatedTokens: event.inTurn.estimatedTokens,
            inputBudget: event.inTurn.inputBudget,
          },
          contextAnnouncement: announcement,
        };
      }
      // Notice riwayat awal (atau payload lama tanpa inTurn): timpa utuh,
      // tapi pertahankan penyesuaian in-turn yang sudah tercatat untuk run
      // ini — notice awal bisa tiba setelah event in-turn pertama. Estimasi
      // in-turn lebih baru, jadi ia yang menggambarkan request terkini.
      if (current?.inTurn) {
        return {
          contextNotice: {
            ...event,
            inTurn: current.inTurn,
            estimatedTokens: current.inTurn.estimatedTokens,
            inputBudget: current.inTurn.inputBudget,
          },
        };
      }
      return { contextNotice: event };
    }, undefined, { name: "chat:context", payload: event, sequence: event.sequence ?? 0 }),

  applyTurnStart: (e) => {
    setTurn(e.convId, (state) => {
      if (e.order && e.order <= (state.turnOrders[e.convId] ?? 0)) return state;
      if (e.runId && e.runId === state.activeRunId) return state;
      if (e.convId === get().activeConvId) turnCompletionToken++;
      return {
        ...startTurnState(),
        ...(e.order ? { turnOrders: { ...state.turnOrders, [e.convId]: e.order } } : {}),
        activeRunId: e.runId ?? null,
        streamingMsgId: e.msgId ?? null,
        messages: state.messages.map((message) =>
          message.id === e.userMessageId && message.submissionState === "queued"
            ? { ...message, submissionState: "started" }
            : message,
        ),
      };
    }, e.msgId);
  },

  cancelPendingTurn: () =>
    set((state) => {
      // Delta sudah tiba berarti giliran benar-benar berjalan — biarkan.
      if (state.streamingMsgId !== null) return state;
      return { streaming: false };
    }),

  setChatError: (msg) =>
    set({ chatError: msg ? { message: msg, canContinue: false } : null }),

  dismissChatError: () => set({ chatError: null }),

  applyProviderStatus: (e) => set({ providerStatus: { ...e, at: Date.now() } }),

  setProviderConfigured: (configured) => set({ providerConfigured: configured }),

  addAttachment: (a) =>
    set((state) => {
      const attachments = [...state.attachments, a];
      const key = state.activeConvId ?? "__new__";
      return {
        ...state,
        attachments,
        drafts: { ...state.drafts, [key]: { text: state.composerText, attachments } },
      };
    }),

  setAttachmentReference: (id, referenceOnly) =>
    set((state) => {
      const attachments = state.attachments.map((item) =>
        item.id === id ? { ...item, referenceOnly } : item,
      );
      const key = state.activeConvId ?? "__new__";
      return { attachments, drafts: { ...state.drafts, [key]: { text: state.composerText, attachments } } };
    }),

  removeAttachment: (id) =>
    set((state) => {
      const attachments = state.attachments.filter((a) => a.id !== id);
      const key = state.activeConvId ?? "__new__";
      return {
        ...state,
        attachments,
        drafts: { ...state.drafts, [key]: { text: state.composerText, attachments } },
      };
    }),

  setComposerText: (text) =>
    set((state) => {
      const key = state.activeConvId ?? "__new__";
      return {
        composerText: text,
        drafts: { ...state.drafts, [key]: { text, attachments: state.attachments } },
      };
    }),

  consumeSubmittedDraft: (draftKey, submitted) =>
    set((state) => {
      const activeKey = state.activeConvId ?? "__new__";
      const isActive = activeKey === draftKey;
      const existing = state.drafts[draftKey];
      if (!isActive && !existing) return state;
      const current = isActive
        ? { text: state.composerText, attachments: state.attachments }
        : existing!;
      const nextText = current.text === submitted.text ? "" : current.text;
      const submittedIds = new Set(submitted.attachmentIds);
      const nextAttachments = current.attachments.filter((attachment) =>
        !submittedIds.has(attachment.id) ||
        (submitted.references && submitted.references.get(attachment.id) !== attachment.referenceOnly),
      );
      if (nextText === current.text && nextAttachments.length === current.attachments.length) {
        return state;
      }
      const drafts = {
        ...state.drafts,
        [draftKey]: { text: nextText, attachments: nextAttachments },
      };
      return isActive
        ? { ...state, composerText: nextText, attachments: nextAttachments, drafts }
        : { ...state, drafts };
    }),

  setPendingWorkspace: (wsId) => set({ pendingWorkspaceId: wsId }),

  setQueue: (list) =>
    set({ queue: [...list].sort((a, b) => a.position - b.position) }),

  // position 0 berarti keluar dari antrean: dikirim, atau dibatalkan
  // user. Posisi item dihitung dalam antrean percakapannya sendiri.
  applyQueueEvent: (e) =>
    set((state) => {
      const rest = state.queue.filter((q) => q.id !== e.id);
      if (!e.position) {
        return {
          queue: queuePositions(rest),
          messages: e.state ? state.messages.map((message) =>
            message.id === e.messageId ? { ...message, submissionState: e.state } : message,
          ) : state.messages,
        };
      }
      return { queue: queuePositions([...rest, e]) };
    }),

  dropQueued: (id) =>
    set((state) => ({ ...state, queue: queuePositions(state.queue.filter((q) => q.id !== id)) })),

  setOpenTaskHandler: (fn) => set({ onOpenTask: fn }),

  dropDraft: (convId) =>
    set((state) => {
      const drafts = { ...state.drafts };
      delete drafts[convId];
      const backgroundTurns = { ...state.backgroundTurns };
      const finishedStreams = { ...state.finishedStreams };
      const turnOrders = { ...state.turnOrders };
      delete backgroundTurns[convId];
      delete finishedStreams[convId];
      delete turnOrders[convId];
      return { drafts, backgroundTurns, finishedStreams, turnOrders, queue: state.queue.filter((item) => item.convId !== convId) };
    }),
  };
});

/**
 * Ambil daftar percakapan dari backend dengan ownership request.
 * Respons hanya diterapkan bila tidak ada request/mutasi yang lebih baru;
 * error tetap dilempar ke pemanggil agar bisa ditangani/diobservasi.
 */
export async function refreshConversationList(
  fetchList: () => Promise<Conversation[]>,
): Promise<void> {
  const token = beginConversationListRequest();
  const list = await fetchList();
  if (!isConversationListRequestCurrent(token)) return;
  useChatStore.getState().setConversations(list);
}

// Debug handle khusus build dev (inspeksi state dari devtools/e2e).
if (import.meta.env.DEV) {
  (window as unknown as { __chatStore?: unknown }).__chatStore = useChatStore;
}
