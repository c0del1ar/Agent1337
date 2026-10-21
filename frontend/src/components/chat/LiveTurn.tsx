import { memo, useEffect, useMemo, useRef, useCallback } from "react";
import { HexagonIcon } from "../icons";
import { useChatStore } from "../../stores/chatStore";
import { toolDisplayName } from "../TaskCard";
import { ZCodeToolRow } from "./ZCodeToolRow";
import { LIVE_THOUGHT_TAIL } from "./constants";

/**
 * LiveThoughtBody — teks thought yang sedang mengalir (chat:thought).
 * Terpisah dari MessageView supaya auto-scroll pin-to-bottom berdiri
 * sendiri dan tidak memicu render ulang seluruh daftar pesan.
 */
function LiveThoughtBody({ text }: { text: string }) {
  const bodyRef = useRef<HTMLDivElement>(null);
  const pinnedRef = useRef(true);

  const shown = useMemo(() => {
    if (text.length <= LIVE_THOUGHT_TAIL) return { tail: text, elided: false };
    // Potong di batas baris supaya tidak memotong kata di tengah.
    const cut = text.slice(text.length - LIVE_THOUGHT_TAIL);
    const nl = cut.indexOf("\n");
    return { tail: nl >= 0 && nl < 200 ? cut.slice(nl + 1) : cut, elided: true };
  }, [text]);

  useEffect(() => {
    const el = bodyRef.current;
    if (!el || !pinnedRef.current) return;
    el.scrollTop = el.scrollHeight;
  }, [shown.tail]);

  const onScroll = useCallback(() => {
    const el = bodyRef.current;
    if (!el) return;
    pinnedRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
  }, []);

  return (
    <div
      className="zcode-thoughts-body mono zcode-thoughts-body--live"
      ref={bodyRef}
      onScroll={onScroll}
    >
      {shown.elided && (
        <span className="zcode-thoughts-elided">… earlier reasoning elided while streaming …{"\n"}</span>
      )}
      {shown.tail}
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
  const openTask = useChatStore((s) => s.onOpenTask);

  // Scroll dikerjakan lewat callback imperatif supaya ChatArea tidak perlu
  // berlangganan state stream hanya demi menjaga pin-to-bottom.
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
      {showThinking && turnThoughts && (
        <div className="zcode-thinking">
          <LiveThoughtBody text={turnThoughts} />
        </div>
      )}
      {/* Timeline live terjalin: teks dan tool row bergantian
          persis urutan kejadian — status tool mengikuti event
          chat:tool dan taskStore (task ber-gate tampil dengan
          tombol approve/deny di tempat). */}
      {turnSegments.map((seg, i) =>
        seg.kind === "text" ? (
          <div className="zcode-msg-body md" key={`live-text-${i}`}>
            {seg.text}
          </div>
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
        <div className="zcode-thinking">
          <div className="zcode-thinking-row">
            <span className="zcode-thinking-spin" />
            <span className="zcode-thinking-label">
              {turnRetrying
                ? `Connection lost — retrying (${turnRetrying.attempt}/${turnRetrying.max})…`
                : turnTools.length > 0
                  ? `Running ${toolDisplayName(turnTools[turnTools.length - 1].tool)}…`
                  : // Tanpa aliran thought, label "& Reasoning" akan
                    // menjanjikan sesuatu yang sengaja tidak ditampilkan.
                    showThinking && !turnThoughts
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
