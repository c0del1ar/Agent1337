import { Suspense, memo, useEffect, useRef, useState } from "react";
import { ChevronRightIcon, HexagonIcon } from "../icons";
import { useChatStore } from "../../stores/chatStore";
import { toolDisplayName } from "../TaskCard";
import { ElapsedTimer } from "../ElapsedTimer";
import { ZCodeToolRow } from "./ZCodeToolRow";
import { MarkdownBody, PlainTextBody } from "./MarkdownText";
import { useChatFollow } from "./useChatFollow";
import { CopyWorkLog } from "./CopyWorkLog";

/**
 * useThrottledValue — trailing throttle: nilai baru dirender paling cepat
 * sekali per `ms`. Selama stream terus mengalir, render terjadi tiap `ms`;
 * saat berhenti, nilai terakhir selalu ter-render (tidak ada fragmen
 * hilang di akhir). Dipakai LiveMarkdownBody supaya re-parse markdown
 * tumbuh ter-batas (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §4.2 — 150ms).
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
 * YANG SAMA dengan pesan final (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §4.2): tidak ada lagi MD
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

// Thought output has its own scrolling and does not move the transcript.
function LiveThoughtBody({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  const { scrollRef, onActivity, onScroll, onWheel, onKeyDown } = useChatFollow(null, open);
  useEffect(() => {
    if (open) onActivity();
  }, [open, text, onActivity]);

  return (
    <div className={`zcode-thinking ${open ? "zcode-thinking--open" : ""}`}>
      <button
        type="button"
        className="zcode-thinking-toggle"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
      >
        <ChevronRightIcon size={12} className="zcode-thinking-chevron" />
        <span className="zcode-thinking-label">Thought process</span>
      </button>
      {open && (
        <div
          className="zcode-thoughts-body mono"
          ref={scrollRef}
          tabIndex={0}
          role="region"
          aria-label="Thought output"
          onScroll={onScroll}
          onWheel={onWheel}
          onKeyDown={onKeyDown}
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
  waiting,
}: {
  showThinking: boolean;
  onActivity: () => void;
  waiting?: "approval" | "input";
}) {
  const turnSegments = useChatStore((s) => s.turnSegments);
  const messageId = useChatStore((s) => s.streamingMsgId);
  const savedWorkOpen = useChatStore((s) => messageId ? s.workVisibility[messageId] : undefined);
  const [unidentifiedWorkOpen, setUnidentifiedWorkOpen] = useState(true);
  const workOpen = messageId ? savedWorkOpen ?? true : unidentifiedWorkOpen;
  const setWorkVisibility = useChatStore((s) => s.setWorkVisibility);
  const turnThoughts = useChatStore((s) => s.turnThoughts);
  const turnTools = useChatStore((s) => s.turnTools);
  const turnRetrying = useChatStore((s) => s.turnRetrying);
  const finalizing = useChatStore((s) => s.finalizing);
  const turnStartedAt = useChatStore((s) => s.turnStartedAt);
  const openTask = useChatStore((s) => s.onOpenTask);

  useEffect(() => {
    onActivity();
  }, [turnSegments, turnThoughts, onActivity]);

  const activeToolSeg = [...turnSegments]
    .reverse()
    .find(
      (seg) =>
        seg.kind === "tool" &&
        (!seg.status || seg.status === "running" || seg.status === "queued"),
    );
  const retryPhase = turnRetrying?.kind === "text_recovery" ? "recovering" : "retrying";
  const phase = waiting ?? (finalizing ? "saving" : turnRetrying ? retryPhase :
    activeToolSeg ? "tool" : turnSegments.length || turnThoughts ? "responding" : "preparing");
  const labels = {
    approval: "Waiting for approval",
    input: "Waiting for your reply",
    saving: "Loading saved response",
    recovering: "Finishing text reply",
    retrying: turnRetrying ? `Retrying provider (${turnRetrying.attempt}/${turnRetrying.max})` : "Retrying provider",
    tool: activeToolSeg?.kind === "tool" ? `Running ${toolDisplayName(activeToolSeg.tool)}` : "Running a tool",
    responding: "Responding",
    preparing: "Preparing response",
  };
  const activePhase = phase === "preparing" || phase === "responding" || phase === "tool" || phase === "recovering";
  const retryAt = phase === "retrying" ? turnRetrying?.retryAt : undefined;
  const [lastStartedRetry, setLastStartedRetry] = useState<number>();
  useEffect(() => {
    if (!retryAt) return;
    const timer = window.setTimeout(() => setLastStartedRetry(retryAt), Math.max(0, retryAt - Date.now()));
    return () => window.clearTimeout(timer);
  }, [retryAt]);
  const nextRetry = retryAt && retryAt !== lastStartedRetry
    ? new Date(retryAt).toLocaleTimeString([], { hour: "numeric", minute: "2-digit", second: "2-digit" }) : null;
  const liveStatus = nextRetry ? labels[phase] + " · Next at " + nextRetry : labels[phase];

  const lastTool = turnSegments.reduce((index, segment, position) =>
    segment.kind === "tool" ? position : index, -1);
  const work = turnSegments.slice(0, lastTool + 1);
  const response = turnSegments.slice(lastTool + 1);
  const workLockedOpen = waiting === "approval";
  const workExpanded = workLockedOpen || workOpen;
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
        <span className="zcode-turn-strip-dot" data-active={activePhase || undefined} aria-hidden="true" />
        <span className="zcode-turn-strip-label">{liveStatus}</span>
        {turnTools.length > 0 && (
          <span className="zcode-turn-strip-stat">
            {turnTools.length} {turnTools.length === 1 ? "tool" : "tools"}
          </span>
        )}
        {phase !== "approval" && phase !== "input" && phase !== "saving" &&
          <ElapsedTimer startedAt={turnStartedAt} active className="zcode-turn-strip-timer" />}
      </div>
      <div className="sr-only" role="status" aria-live="polite" aria-atomic="true">
        {liveStatus}
      </div>
      {(work.length > 0 || (showThinking && turnThoughts)) && (
        <details className="chat-work" open={workExpanded}>
          <summary role="button" aria-expanded={workExpanded} aria-disabled={workLockedOpen || undefined}
            onClick={(event) => {
              event.preventDefault();
              if (workLockedOpen) return;
              if (messageId) setWorkVisibility(messageId, !workOpen);
              else setUnidentifiedWorkOpen(!workOpen);
            }}>Work</summary>
          {work.length > 0 && <CopyWorkLog getEntries={() => work.map((segment, index) =>
            segment.kind === "text" ? segment.text : {
              tool: segment.tool,
              result: { id: `live-${index}`, status: segment.status ?? "running", taskId: segment.taskId },
            },
          )} />}
          {showThinking && turnThoughts && <LiveThoughtBody text={turnThoughts} />}
          {work.map((segment, index) =>
            segment.kind === "text" ? (
              <LiveMarkdownBody key={`live-text-${index}`} text={segment.text} />
            ) : (
              <ZCodeToolRow
                key={`live-tool-${index}`}
                call={{ id: `live-${index}`, name: segment.tool, args: segment.args }}
                result={{ id: `live-${index}`, status: segment.status ?? "running", taskId: segment.taskId }}
                onOpenTask={openTask}
              />
            ),
          )}
        </details>
      )}
      {response.map((segment, index) => segment.kind === "text" &&
        <LiveMarkdownBody key={`live-response-${index}`} text={segment.text} />)}

    </div>
  );
});
