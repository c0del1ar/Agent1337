import { includedTextLabel } from "../../lib/chatInputText";
import {
  CONSEQUENCE,
  REASSURANCE,
  inTurnHeadline,
  summaryEvidenceSentenceFor,
  summaryPauseSentence,
} from "../../lib/contextNoticeText";
import type { ChatContextEvent } from "../../lib/wails";

interface TurnContextNoticeProps {
  notice: ChatContextEvent;
  hasMessage: (id: string) => boolean;
  onJump: (id: string) => void;
}

function countLabel(n: number, singular: string, plural: string): string {
  return n === 1 ? `1 ${singular}` : `${n.toLocaleString()} ${plural}`;
}

/**
 * ContextAnnouncer is the polite live region for in-turn adjustments. It is
 * mounted whenever a turn is active — BEFORE any adjustment arrives — so the
 * first announcement is a text change inside an existing region, which is
 * what screen readers announce. It lives outside the disclosure and outside
 * the transcript, so collapsing or scrolling never hides it.
 */
export function ContextAnnouncer({ text }: { text: string }) {
  return (
    <span role="status" aria-live="polite" className="sr-only chat-context-announce">
      {text}
    </span>
  );
}

export function TurnContextNotice({ notice, hasMessage, onJump }: TurnContextNoticeProps) {
  const first = notice.omittedRange?.firstMessageId;
  const last = notice.omittedRange?.lastMessageId;
  const through = notice.summaryThrough;
  const historyJumps = first && hasMessage(first) || last && last !== first && hasMessage(last);
  const inTurn = notice.inTurn;
  // Label summary tetap pendek dan konstan supaya disclosure tertutup tidak
  // melebar di jendela sempit (520px) dan tidak berubah-ubah saat estimasi
  // token diperbarui. Hasil penyesuaian ada di dalam; pengumuman ada di
  // ContextAnnouncer.
  const summaryLabel = "Context adjusted for this turn";
  const headline = inTurn ? inTurnHeadline(inTurn.exchanges, inTurn.disposition) : "";
  // Evidence and consequence are independent: what is in the request versus
  // what happened at the provider.
  const evidence = inTurn
    ? summaryEvidenceSentenceFor(inTurn.summaryRequest, inTurn.paused, { latest: inTurn.latestExchanges, cumulative: inTurn.exchanges })
    : "";
  // Independent of disposition and of the evidence sentence: the pause is
  // shown and announced whenever the backend reports one.
  const pause = inTurn ? summaryPauseSentence(inTurn.paused) : "";

  return (
    <details className="chat-work chat-context-notice">
      <summary>{summaryLabel}</summary>
      <div className="chat-context-details">
        <p>
          {/* Estimasi diberi label eksplisit: ini perkiraan, bukan hitungan
              token dari provider. */}
          Estimated input: {notice.estimatedTokens.toLocaleString()} of {notice.inputBudget.toLocaleString()} tokens (estimate).
        </p>
        {inTurn && (
          <div className="chat-context-in-turn">
            <p>{headline} {REASSURANCE}</p>
            <p>{CONSEQUENCE[inTurn.disposition]} {evidence} {pause}</p>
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
        {notice.summaryRefresh === "refresh_budget_skipped" && (
          <p role="status">
            {notice.compactedMessages > 0
              ? "There wasn’t room to refresh the saved summary for this turn; the previous saved summary is still included."
              : "There wasn’t room to create a saved summary for this turn."}
          </p>
        )}
        {notice.summaryRefresh === "unavailable" && (
          <p role="status">The saved summary could not be read from this device, so this turn runs without it. Nothing was asked of the provider.</p>
        )}
        {notice.summaryRefresh === "unsaved" && (
          <p role="status">
            {notice.compactedMessages > 0
              ? "The provider wrote a new summary, but it could not be saved on this device. This turn uses the previous saved summary."
              : "The provider wrote a new summary, but it could not be saved on this device. This turn has no saved summary included."}
          </p>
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
