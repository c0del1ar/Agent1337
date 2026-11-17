import { Suspense, memo, useEffect, useMemo, useRef, useCallback, useState } from "react";
import { ChevronRightIcon, HexagonIcon } from "../icons";
import { useChatStore } from "../../stores/chatStore";
import { toolDisplayName } from "../TaskCard";
import { ElapsedTimer } from "../ElapsedTimer";
import { ZCodeToolRow } from "./ZCodeToolRow";
import { MarkdownBody, PlainTextBody } from "./MarkdownText";

/**
 * useThrottledValue — trailing throttle: nilai baru dirender paling cepat
 * sekali per `ms`. Selama stream terus mengalir, render terjadi tiap `ms`;
 * saat berhenti, nilai terakhir selalu ter-render (tidak ada fragmen
 * hilang di akhir). Dipakai LiveMarkdownBody supaya re-parse markdown
 * tumbuh ter-batas (DESIGN/UI.md §4.2 — 150ms).
 */
function useThrottledValue(text: string, ms = 150): string {
  const [value, setValue] = useState(text);
  const latest = useRef(text);
  const lastFlush = useRef(0);
  const timer = useRef<number | undefined>(undefined);

  useEffect(() => {
    latest.current = text;
    const now = Date.now();
    const remain = lastFlush.current + ms - now;
    if (remain <= 0) {
      lastFlush.current = now;
      setValue(text);
      return;
    }
    if (timer.current === undefined) {
      timer.current = window.setTimeout(() => {
        timer.current = undefined;
        lastFlush.current = Date.now();
        setValue(latest.current);
      }, remain);
    }
  }, [text, ms]);

  useEffect(
    () => () => {
      if (timer.current !== undefined) window.clearTimeout(timer.current);
    },
    [],
  );
  return value;
}

/**
 * LiveMarkdownBody — teks segmen live dirender lewat pipeline markdown
 * YANG SAMA dengan pesan final (DESIGN/UI.md §4.2): tidak ada lagi MD
 * mentah terlihat selama streaming lalu "snap" ter-render di akhir.
 * MarkdownBody di-lazy via MarkdownText; parse dibatasi 150ms. Fallback
 * PlainTextBody menutup jedalah chunk (dan menampung render sinkron di
 * test) — kontraknya sama dengan MessageView.
 */
function LiveMarkdownBody({ text }: { text: string }) {
  const throttled = useThrottledValue(text, 150);
  return (
    <div className="zcode-msg-body md">
      <Suspense fallback={<PlainTextBody text={throttled} />}>
        <MarkdownBody text={throttled} />
      </Suspense>
    </div>
  );
}

const FOLLOW_THRESHOLD = 120;

/**
 * LiveThoughtBody — "thinking" yang sedang mengalir (chat:thought).
 *
 * Kontrak §4.2: teks LENGKAP (tail-crop dihapus — memotong kalimat di
 * tengah terbaca sebagai glitch), tertutup secara default, dan box
 * internal-nya hanya auto-follow saat benar-benar pinned; wheel ke atas
 * MEMBEBASKAN pin seketika — user tidak pernah "nyangkut" ke bawah.
 */
function LiveThoughtBody({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  const bodyRef = useRef<HTMLDivElement>(null);
  const pinnedRef = useRef(true);
  const rafRef = useRef(0);

  const lastLine = useMemo(() => {
    const lines = text.split("\n").filter((l) => l.trim());
    return lines[lines.length - 1] ?? "";
  }, [text]);

  // Auto-follow ter-batch rAF; hanya saat pinned (kontrak §4.1).
  useEffect(() => {
    if (!open || !pinnedRef.current) return;
    if (rafRef.current) return;
    rafRef.current = requestAnimationFrame(() => {
      rafRef.current = 0;
      const el = bodyRef.current;
      if (el && pinnedRef.current) el.scrollTop = el.scrollHeight;
    });
  }, [text, open]);

  const onScroll = useCallback(() => {
    const el = bodyRef.current;
    if (!el) return;
    pinnedRef.current = el.scrollHeight - el.scrollTop - el.clientHeight <= FOLLOW_THRESHOLD;
  }, []);

  // Wheel ke atas = niat membaca ke belakang — unpin seketika, sebelum
  // scroll event berikutnya sempat membalikkan keadaan.
  const onWheel = useCallback((e: React.WheelEvent) => {
    if (e.deltaY < 0) pinnedRef.current = false;
  }, []);

  return (
    <div className={`zcode-thinking ${open ? "zcode-thinking--open" : ""}`}>
      <button
        type="button"
        className="zcode-thinking-toggle"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
      >
        <ChevronRightIcon size={12} className="zcode-thinking-chevron" />
        <span className="zcode-thinking-label">
          {open ? "Thought process" : lastLine ? `Thinking — ${lastLine}` : "Thinking"}
        </span>
      </button>
      {open && (
        <div
          className="zcode-thoughts-body mono"
          ref={bodyRef}
          onScroll={onScroll}
          onWheel={onWheel}
        >
          {text}
        </div>
      )}
    </div>
  );
}

/**
 * LiveTurn — blok jawaban yang sedang mengalir.
 *
 * Langganan turnSegments/turnThoughts/turnTools/turnRetrying sengaja
 * diletakkan DI SINI, bukan di ChatArea. streamBatch menulis state itu tiap
 * frame (~60x/detik); selama langganannya ada di ChatArea, setiap frame
 * merender ulang seluruh daftar pesan beserta error boundary-nya. Dipindah
 * ke leaf yang di-memo, per frame hanya blok live ini yang dirender.
 *
 * Kontrak scroll §4.1: komponen ini TIDAK PERNAH menulis scroll container
 * chat — pertumbuhan stream dilaporkan lewat onActivity, ChatArea satu-
 * satunya pemilik scrollTop.
 */
export const LiveTurn = memo(function LiveTurn({
  showThinking,
  onActivity,
}: {
  showThinking: boolean;
  onActivity: () => void;
}) {
  const turnSegments = useChatStore((s) => s.turnSegments);
  const turnThoughts = useChatStore((s) => s.turnThoughts);
  const turnTools = useChatStore((s) => s.turnTools);
  const turnRetrying = useChatStore((s) => s.turnRetrying);
  const finalizing = useChatStore((s) => s.finalizing);
  const turnStartedAt = useChatStore((s) => s.turnStartedAt);
  const openTask = useChatStore((s) => s.onOpenTask);

  useEffect(() => {
    onActivity();
  }, [turnSegments, turnThoughts, onActivity]);

  return (
    <div className="zcode-msg zcode-msg--assistant">
      <div className="zcode-assistant-head">
        <span className="zcode-assistant-badge">
          <HexagonIcon size={14} className="logo-mark" />
          Agent1337
        </span>
      </div>
      {/* Strip aktivitas (vibe goal-header): status + jumlah tool + jam
          berjalan — pekerjaan agen terukur, bukan spinner kosong. */}
      <div className="zcode-turn-strip mono">
        <span className="zcode-turn-strip-dot" />
        <span className="zcode-turn-strip-label">Working</span>
        {turnTools.length > 0 && (
          <span className="zcode-turn-strip-stat">
            {turnTools.length} {turnTools.length === 1 ? "tool" : "tools"}
          </span>
        )}
        <ElapsedTimer startedAt={turnStartedAt} active className="zcode-turn-strip-timer" />
      </div>
      {showThinking && turnThoughts && <LiveThoughtBody text={turnThoughts} />}
      {/* Timeline live terjalin: teks dan tool row bergantian
          persis urutan kejadian — status tool mengikuti event
          chat:tool dan taskStore (task ber-gate tampil dengan
          tombol approve/deny di tempat). */}
      {turnSegments.map((seg, i) =>
        seg.kind === "text" ? (
          <LiveMarkdownBody key={`live-text-${i}`} text={seg.text} />
        ) : (
          <ZCodeToolRow
            key={`live-tool-${i}`}
            call={{ id: `live-${i}`, name: seg.tool, args: seg.args }}
            result={{
              id: `live-${i}`,
              status: seg.status ?? "running",
              taskId: seg.taskId,
            }}
            onOpenTask={openTask}
          />
        ),
      )}
      {/* Giliran sudah selesai tapi riwayat DB belum tiba: teks di atas
          adalah jawaban final, jadi indikator kerja justru salah. */}
      {!finalizing && (
        <div className="zcode-thinking zcode-thinking--working">
          <div className="zcode-thinking-row">
            <span className="zcode-thinking-spin" />
            <span className="zcode-thinking-label">
              {turnRetrying
                ? `Connection lost — retrying (${turnRetrying.attempt}/${turnRetrying.max})…`
                : turnTools.length > 0
                  ? `Running ${toolDisplayName(turnTools[turnTools.length - 1].tool)}…`
                  : showThinking && !turnThoughts
                    ? "Thinking & Reasoning"
                    : "Thinking"}
            </span>
            <span className="zcode-thinking-dots" aria-label="Working">
              <span className="dot" />
              <span className="dot" />
              <span className="dot" />
            </span>
          </div>
        </div>
      )}
    </div>
  );
});
