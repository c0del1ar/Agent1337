/**
 * streamBatch — menggabungkan fragmen stream (chat:delta / chat:thought)
 * ke satu pembaruan state per frame.
 *
 * Provider mengirim SSE per token. Tanpa batching, tiap token menjadi satu
 * lintasan bridge + satu set() Zustand + satu render seluruh chat pane —
 * ratusan kali per detik pada model yang menulis cepat, dan itulah yang
 * membuat tombol terasa tidak bisa diklik saat giliran berjalan.
 *
 * Urutan tetap dijaga: fragmen yang berurutan untuk pesan yang sama
 * digabung, dan antrean di-flush SEBELUM event non-stream (tool/done/reset)
 * diproses supaya timeline tidak menampilkan tool row mendahului teks yang
 * sebenarnya sudah mengalir lebih dulu.
 */

import type { ChatDeltaEvent, ChatThoughtEvent } from "./wails";

type PendingEvent =
  | { kind: "delta"; event: ChatDeltaEvent }
  | { kind: "thought"; event: ChatThoughtEvent };

export interface StreamBatcherOptions {
  onDelta: (event: ChatDeltaEvent) => void;
  onThought: (event: ChatThoughtEvent) => void;
  /** Penjadwal satu frame; bisa diganti pada test. */
  schedule?: (flush: () => void) => void;
}

export interface StreamBatcher {
  pushDelta: (event: ChatDeltaEvent) => void;
  pushThought: (event: ChatThoughtEvent) => void;
  /** Kirim semua yang tertahan sekarang juga (dipanggil sebelum event non-stream). */
  flush: () => void;
  /** Buang buffer tanpa mengirim — attempt baru meregenerasi dari awal. */
  drop: (convId: string, msgId?: string, sequence?: number) => void;
}

function defaultSchedule(flush: () => void): void {
  if (typeof requestAnimationFrame === "function") {
    requestAnimationFrame(() => flush());
    return;
  }
  setTimeout(flush, 16);
}

export function createStreamBatcher(opts: StreamBatcherOptions): StreamBatcher {
  const schedule = opts.schedule ?? defaultSchedule;
  let queue: PendingEvent[] = [];
  let scheduled = false;

  const flush = () => {
    scheduled = false;
    const pending = queue;
    queue = [];
    for (const item of pending) {
      if (item.kind === "delta") opts.onDelta(item.event);
      else opts.onThought(item.event);
    }
  };

  const enqueue = (item: PendingEvent) => {
    const last = queue[queue.length - 1];
    if (
      last &&
      !last.event.sequence && !item.event.sequence &&
      last.kind === item.kind &&
      last.event.convId === item.event.convId &&
      last.event.msgId === item.event.msgId
    ) {
      // Fragmen berurutan untuk pesan yang sama: satu set() untuk semuanya.
      last.event = { ...last.event, delta: last.event.delta + item.event.delta };
    } else {
      queue.push(item);
    }
    if (scheduled) return;
    scheduled = true;
    schedule(flush);
  };

  return {
    pushDelta: (event) => enqueue({ kind: "delta", event }),
    pushThought: (event) => enqueue({ kind: "thought", event }),
    flush: () => {
      if (queue.length === 0) return;
      flush();
    },
    drop: (convId, msgId, sequence) => {
      queue = queue.filter(({ event }) =>
        event.convId !== convId || (msgId && event.msgId !== msgId) ||
        (sequence && event.sequence && event.sequence > sequence),
      );
    },
  };
}
