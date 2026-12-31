import { useEffect, useRef, useState } from "react";
import { includedTextLabel } from "../../lib/chatInputText";
import type { ChatContextEvent } from "../../lib/wails";

interface TurnContextNoticeProps {
  notice: ChatContextEvent;
  hasMessage: (id: string) => boolean;
  onJump: (id: string) => void;
}

function countLabel(n: number, singular: string, plural: string): string {
  return n === 1 ? `1 ${singular}` : `${n.toLocaleString()} ${plural}`;
}

// Penyesuaian in-turn digambarkan dengan bahasa biasa, bukan istilah teknis.
// "condensed" = transkrip ringkas lokal; "omitted" = dibuang tanpa digest.
function inTurnHeadline(exchanges: number, disposition: "summary" | "condensed" | "omitted"): string {
  const what = countLabel(exchanges, "earlier exchange was", "earlier exchanges were");
  switch (disposition) {
    case "summary":
      return `${what} replaced with a short summary for this request.`;
    case "condensed":
      return `${what} shortened for this request.`;
    default:
      return `${what} left out of this request.`;
  }
}

const IN_TURN_DETAILS: Record<"summary" | "condensed" | "omitted", string> = {
  summary: "The model continues from a summary it wrote of those exchanges.",
  condensed: "A local outline of those exchanges is used instead; the model was not asked to summarize them.",
  omitted: "No summary of those exchanges was included, so the model is working from the most recent results only.",
};

export function TurnContextNotice({ notice, hasMessage, onJump }: TurnContextNoticeProps) {
  const first = notice.omittedRange?.firstMessageId;
  const last = notice.omittedRange?.lastMessageId;
  const through = notice.summaryThrough;
  const historyJumps = first && hasMessage(first) || last && last !== first && hasMessage(last);
  const inTurn = notice.inTurn;
  // Label summary tetap pendek dan konstan supaya disclosure tertutup tidak
  // melebar di jendela sempit (520px) dan tidak berubah-ubah saat estimasi
  // token diperbarui. Hasil penyesuaian ada di dalam dan di pengumuman.
  const summaryLabel = "Context adjusted for this turn";

  // Pengumuman sopan hanya saat HASIL yang terlihat berubah — bukan setiap
  // kali estimasi token diperbarui, supaya pembaca layar tidak dibuang.
  const outcomeKey = inTurn
    ? `${inTurn.disposition}:${inTurn.exchanges}`
    : "";
  const lastAnnounced = useRef<string | null>(null);
  const [announcement, setAnnouncement] = useState("");
  useEffect(() => {
    if (inTurn && outcomeKey && outcomeKey !== lastAnnounced.current) {
      lastAnnounced.current = outcomeKey;
      // Pengumuman menyebut kalimat yang sama dengan yang terlihat, supaya
      // pembaca layar dan pembaca layar mata menerima hasil yang identik.
      setAnnouncement(inTurnHeadline(inTurn.exchanges, inTurn.disposition));
    }
  }, [outcomeKey, inTurn]);

  // Kalimat penenang yang sama untuk tampilan dan pengumuman.
  const reassurance = "They remain in the transcript.";

  return (
    <details className="chat-work chat-context-notice">
      <summary>{summaryLabel}</summary>
      {announcement && (
        <p role="status" aria-live="polite" className="sr-only">{announcement} {reassurance}</p>
      )}
      <div className="chat-context-details">
        <p>
          {/* Estimasi diberi label eksplisit: ini perkiraan, bukan hitungan
              token dari provider. */}
          Estimated input: {notice.estimatedTokens.toLocaleString()} of {notice.inputBudget.toLocaleString()} tokens (estimate).
        </p>
        {inTurn && (
          <div className="chat-context-in-turn">
            <p>{inTurnHeadline(inTurn.exchanges, inTurn.disposition)} {reassurance}</p>
            <p>{IN_TURN_DETAILS[inTurn.disposition]}</p>
          </div>
        )}
        {notice.omittedMessages > 0 && (
          <p>
            {countLabel(notice.omittedMessages, "earlier message was", "earlier messages were")} left out of the full-text request. The transcript still contains them.
          </p>
        )}
        {historyJumps && (
          <div className="chat-context-actions">
            {first && hasMessage(first) && (
              <button type="button" className="chat-error-btn" onClick={() => onJump(first)}>
                {first === last ? "Show omitted message" : "Show first omitted message"}
              </button>
            )}
            {last && last !== first && hasMessage(last) && (
              <button type="button" className="chat-error-btn" onClick={() => onJump(last)}>Show last omitted message</button>
            )}
          </div>
        )}
        {notice.compactedMessages > 0 && (
          <>
            <p>A saved summary based on {countLabel(notice.compactedMessages, "message", "messages")} was included.</p>
            {through && hasMessage(through) && (
              <button type="button" className="chat-error-btn" onClick={() => onJump(through)}>Show last summarized message</button>
            )}
          </>
        )}
        {notice.summaryRefresh === "failed" && <p role="status">The summary could not be refreshed for this turn.</p>}
        {notice.summaryRefresh === "deferred" && <p>Summary refresh is paused briefly after a failed attempt.</p>}
        {notice.summaryRefresh === "incompatible" && (
          <p role="status">This version of Agent1337 can’t read the saved summary. Your full conversation is still available.</p>
        )}
        {notice.summaryRefresh === "budget_skipped" && (
          <p role="status">There wasn’t room for the saved summary after including your prompt and recent context.</p>
        )}
        {notice.currentInputs && notice.currentInputs.length > 0 && (
          <div>
            <h3>Inputs for this turn</h3>
            <ul>
              {notice.currentInputs.map((input, index) => {
                const label = input.kind === "paste" ? "Pasted text included"
                  : input.kind === "excerpt" ? includedTextLabel(input.bytes, input.truncated)
                  : input.kind === "image" ? "Image included" : "Reference only";
                return (
                  <li key={index}>
                    <strong>{input.name}</strong> · {label}
                    {input.kind !== "excerpt" && input.bytes ? ` · ${input.bytes.toLocaleString()} bytes` : ""}
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>
    </details>
  );
}
