import { includedTextLabel } from "../../lib/chatInputText";
import type { ChatContextEvent } from "../../lib/wails";

interface TurnContextNoticeProps {
  notice: ChatContextEvent;
  hasMessage: (id: string) => boolean;
  onJump: (id: string) => void;
}

export function TurnContextNotice({ notice, hasMessage, onJump }: TurnContextNoticeProps) {
  const first = notice.omittedRange?.firstMessageId;
  const last = notice.omittedRange?.lastMessageId;
  const through = notice.summaryThrough;
  const historyJumps = first && hasMessage(first) || last && last !== first && hasMessage(last);
  return (
    <details className="chat-work chat-context-notice">
      <summary>Context adjusted for this turn</summary>
      <div className="chat-context-details">
        <p>
          Estimated input: {notice.estimatedTokens.toLocaleString()} of {notice.inputBudget.toLocaleString()} tokens.
        </p>
        {notice.omittedMessages > 0 && (
          <p>
            {notice.omittedMessages === 1 ? "1 earlier message was" : `${notice.omittedMessages.toLocaleString()} earlier messages were`} left out of the full-text request. The transcript still contains them.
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
            <p>A saved summary based on {notice.compactedMessages.toLocaleString()} earlier {notice.compactedMessages === 1 ? "message" : "messages"} was included.</p>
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
