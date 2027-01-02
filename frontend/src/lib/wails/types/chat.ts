// Domain types for chat — re-exported by lib/wails.ts.

// ---- conversations & chat ----

export interface Conversation {
  id: string;
  title: string;
  createdAt: number;
  updatedAt: number;
  /** Proyek yang percakapan ini ikuti; kosong = percakapan umum. */
  workspaceId?: string;
  /** Sesi Private/Ephemeral: state & artifact dibuang saat ditutup. */
  ephemeral?: boolean;
}

export interface ToolCallRecord {
  id: string;
  name: string;
  args?: Record<string, unknown>;
  /**
   * Teks yang dialirkan model pada iterasi SEBELUM tool call ini
   * (call pertama tiap iterasi saja) — bahan timeline terjalin:
   * teks → tool → teks, bukan blok langkah terpisah.
   */
  leadText?: string;
}

export interface ToolResultRecord {
  id: string;
  status: string;
  taskId?: string;
  error?: string;
  summary?: { status?: string };
}

export interface MessageInput {
  id: string;
  name: string;
  kind: "excerpt" | "reference" | "image" | "paste" | "skill";
  text?: string;
  truncated?: boolean;
}

export interface MessageAttachmentReceipt {
  id: string;
  name: string;
  sizeBytes: number;
  folder?: boolean;
}

export interface ChatSubmission {
  id: string;
  conversationId: string;
  text: string;
  attachmentIds: string[];
  skill?: string;
  inputs?: MessageInput[];
}

export interface ChatReceipt {
  messageId: string;
  createdAt: number;
}

export type PartialTurnReason = "partial" | "output_limit" | "context_limit" | "no_progress" | "incomplete_reply";

export function partialTurnReason(reason: string | undefined): PartialTurnReason | false {
  switch (reason) {
    case "partial":
    case "output_limit":
    case "context_limit":
    case "no_progress":
    case "incomplete_reply":
      return reason;
    default:
      return false;
  }
}

export interface ChatMessageRow {
  id: string;
  conversationId: string;
  role: "user" | "assistant" | "system_error";
  content: string;
  runId?: string;
  submissionId?: string;
  submissionState?: "queued" | "started" | "finished" | "canceled" | "failed" | "interrupted";
  responseState?: PartialTurnReason | "complete" | "waiting_approval" | "unsaved" | "provider_error" | "interrupted";
  inputs?: MessageInput[];
  /** Thinking model (reasoning_content) — tampil sebagai blok "Thoughts". */
  reasoning?: string;
  toolCalls?: ToolCallRecord[];
  toolResults?: ToolResultRecord[];
  attachments?: string[];
  attachmentReceipts?: MessageAttachmentReceipt[];
  /** Klasifikasi error backend untuk baris system_error. */
  errorKind?: string;
  createdAt: number;
}

export interface ConversationDetail extends Conversation {
  messages: ChatMessageRow[];
  activeTurn?: { order?: number; playbackTruncated?: boolean; runId: string; messageId: string; startedAt: number; playback?: ChatPlaybackEvent[] };
}

// ---- chat events ----

/**
 * Giliran benar-benar mulai di backend — apa pun pemicunya (composer,
 * Continue, resume gate, antrean). Datang SEBELUM delta pertama, jadi UI
 * bisa menampilkan indikator "thinking" tanpa menunggu token, dan
 * mengosongkan buffer giliran sebelumnya dengan aman.
 */
export interface ChatTurnStartEvent {
  order?: number;
  convId: string;
  runId?: string;
  msgId?: string;
  userMessageId?: string;
}

export interface ChatDeltaEvent {
  sequence?: number;
  convId: string;
  msgId: string;
  delta: string;
}

/** Fragmen thinking model (reasoning_content/reasoning) selama giliran. */
export interface ChatThoughtEvent {
  sequence?: number;
  convId: string;
  msgId: string;
  delta: string;
}

export interface ChatToolEvent {
  sequence?: number;
  convId: string;
  msgId: string;
  tool: string;
  args?: Record<string, unknown>;
  taskId?: string;
  status?: string;
}

export interface ChatDoneEvent {
  convId: string;
  runId?: string;
  userMessageId?: string;
  msgId?: string;
  /** waiting_approval = giliran berakhir dengan task menunggu keputusan gate. */
  reason: PartialTurnReason | "complete" | "error" | "waiting_approval" | "save_failed";
  /**
   * Klasifikasi error dari backend (auth|quota|rate_limit|timeout|network|
   * interrupted|stopped|provider|unknown) — dipakai judul kartu error supaya UI
   * tidak menebak penyebab dari potongan teks pesan.
   */
  kind?: string;
  error?: string;
}

/** Stream putus di tengah: attempt baru meregenerasi dari awal — UI membuang teks in-flight. */
export interface ChatResetEvent {
  sequence?: number;
  convId: string;
  msgId?: string;
  replacement?: string;
}

/** Koneksi provider terputus; loop menunggu backoff sebelum mencoba ulang. */
export interface ChatRetryEvent {
  sequence?: number;
  convId: string;
  msgId?: string;
  attempt: number;
  max: number;
  retryAt?: number;
  kind?: "text_recovery";
  error?: string;
}

// ---- antrean giliran (PLAN/13 §5 #2) ----

/**
 * Satu pesan user yang menunggu giliran. position 0 berarti item
 * dikeluarkan dari antrean — sudah dikirim atau dibatalkan user.
 */
export interface QueuedMessage {
  id: string;
  convId: string;
  text: string;
  position: number;
  messageId?: string;
  state?: "started" | "canceled";
}

/** Satu pilihan pada pertanyaan ask_user. */
export interface AskOption {
  label: string;
  description?: string;
  /** Teks monospace opsional (potongan kode/konfigurasi/diagram). */
  preview?: string;
}

/** Event chat:ask — model menanyakan satu keputusan; giliran MEMBLOKIR. */
export interface AskUserEvent {
  id: string;
  convId: string;
  question: string;
  header: string;
  options: AskOption[];
  multiSelect: boolean;
}


export interface ChatContextEvent {
  sequence?: number;
  convId: string;
  runId: string;
  estimatedTokens: number;
  inputBudget: number;
  omittedMessages: number;
  compactedMessages: number;
  summaryThrough?: string;
  omittedRange?: { firstMessageId: string; lastMessageId: string };
  currentInputs?: Array<{
    name: string;
    kind: "excerpt" | "paste" | "image" | "reference";
    bytes?: number;
    truncated?: boolean;
  }>;
  summaryRefresh?:
    | "failed"
    | "deferred"
    | "incompatible"
    | "budget_skipped"
    | "refresh_budget_skipped"
    | "unsaved"
    | "unavailable";
  /**
   * In-turn adjustment (mid-turn tool-exchange compaction). Absent on the
   * initial history notice and on older payloads. `revision` is monotonic
   * per run; `exchanges` is the cumulative count of affected tool
   * exchanges, kept separate from `omittedMessages` (stored history rows).
   *
   * `disposition` describes what is IN the request; `summaryRequest`
   * describes what happened at the provider. They are independent: a
   * `condensed` digest can follow "not asked" or "asked and failed".
   * "failed" and "canceled" mean an attempt was made; neither proves the
   * request arrived. "skipped" means it was refused locally for budget and
   * nothing left this machine.
   * `summaryRequest` is absent on older payloads and means unknown.
   */
  inTurn?: {
    revision: number;
    /** Cumulative affected exchanges since the run began. */
    exchanges: number;
    /**
     * Exchanges dropped by THIS adjustment alone — the only ones a provider
     * attempt in this event could have carried. Absent on older payloads.
     */
    latestExchanges?: number;
    disposition: "summary" | "condensed" | "omitted";
    estimatedTokens: number;
    inputBudget: number;
    summaryRequest?: "none" | "succeeded" | "failed" | "canceled" | "skipped";
    paused?: boolean;
  };
}


// A bounded snapshot of events for a single active response.
export type ChatPlaybackEvent = { sequence: number } & (
  | { name: "chat:delta"; payload: ChatDeltaEvent }
  | { name: "chat:thought"; payload: ChatThoughtEvent }
  | { name: "chat:tool"; payload: ChatToolEvent }
  | { name: "chat:reset"; payload: ChatResetEvent }
  | { name: "chat:retry"; payload: ChatRetryEvent }
  | { name: "chat:context"; payload: ChatContextEvent }
);
