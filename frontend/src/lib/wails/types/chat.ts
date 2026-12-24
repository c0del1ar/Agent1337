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
}

export interface ChatMessageRow {
  id: string;
  conversationId: string;
  role: "user" | "assistant" | "system_error";
  content: string;
  /** Thinking model (reasoning_content) — tampil sebagai blok "Thoughts". */
  reasoning?: string;
  toolCalls?: ToolCallRecord[];
  toolResults?: ToolResultRecord[];
  attachments?: string[];
  /** Klasifikasi error backend untuk baris system_error. */
  errorKind?: string;
  createdAt: number;
}

export interface ConversationDetail extends Conversation {
  messages: ChatMessageRow[];
}

// ---- chat events ----

/**
 * Giliran benar-benar mulai di backend — apa pun pemicunya (composer,
 * Continue, resume gate, antrean). Datang SEBELUM delta pertama, jadi UI
 * bisa menampilkan indikator "thinking" tanpa menunggu token, dan
 * mengosongkan buffer giliran sebelumnya dengan aman.
 */
export interface ChatTurnStartEvent {
  convId: string;
}

export interface ChatDeltaEvent {
  convId: string;
  msgId: string;
  delta: string;
}

/** Fragmen thinking model (reasoning_content/reasoning) selama giliran. */
export interface ChatThoughtEvent {
  convId: string;
  msgId: string;
  delta: string;
}

export interface ChatToolEvent {
  convId: string;
  msgId: string;
  tool: string;
  args?: Record<string, unknown>;
  taskId?: string;
  status?: string;
}

export interface ChatDoneEvent {
  convId: string;
  msgId?: string;
  /** waiting_approval = giliran berakhir dengan task menunggu keputusan gate. */
  reason: "complete" | "error" | "iteration_cap" | "waiting_approval";
  /**
   * Klasifikasi error dari backend (auth|quota|rate_limit|network|
   * interrupted|provider|unknown) — dipakai judul kartu error supaya UI
   * tidak menebak penyebab dari potongan teks pesan.
   */
  kind?: string;
  error?: string;
}

/** Stream putus di tengah: attempt baru meregenerasi dari awal — UI membuang teks in-flight. */
export interface ChatResetEvent {
  convId: string;
  msgId?: string;
}

/** Koneksi provider terputus; loop menunggu backoff sebelum mencoba ulang. */
export interface ChatRetryEvent {
  convId: string;
  msgId?: string;
  attempt: number;
  max: number;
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
