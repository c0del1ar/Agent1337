import { memo, Suspense, useCallback, useMemo, useState } from "react";
import { CheckIcon, CopyIcon, HexagonIcon } from "../icons";
import { chatRetrySave, type ChatMessageRow, type ToolResultRecord } from "../../lib/wails";
import { useChatStore } from "../../stores/chatStore";
import { ChatErrorCard, ERROR_KIND_TITLES } from "../ChatErrorCard";
import { MarkdownBody, PlainTextBody } from "./MarkdownText";
import { ZCodeToolRow } from "./ZCodeToolRow";
import { ResponseOutcome, responseOutcome } from "./ResponseOutcome";
import { MessageInputs } from "./MessageInputs";
import { useTaskStore } from "../../stores/taskStore";
import { workStepStatus } from "./workStepStatus";
import { CopyWorkLog } from "./CopyWorkLog";

function WorkIssues({ steps }: { steps: { result?: ToolResultRecord }[] }) {
  const issues = useTaskStore((state) => {
    let failed = 0;
    let other = 0;
    for (const { result } of steps) {
      const task = result?.taskId ? state.tasks[result.taskId] : undefined;
      const status = workStepStatus(result, task);
      if (status === "failed") failed++;
      else if (status === "rejected" || status === "denied" || status === "canceled" ||
        status === "completed_with_errors") other++;
    }
    return other ? ` · ${other + failed} ended with issues` : failed ? ` · ${failed} failed` : "";
  });
  return <>{issues}</>;
}

/**
 * Kunci render satu baris pesan. Dipakai juga sebagai kunci anchor rail
 * riwayat, jadi bentuknya harus stabil antar-render (id DB bila ada,
 * kombinasi role/waktu/indeks untuk baris optimis).
 */
export function messageKey(m: ChatMessageRow, idx: number): string {
  return m.id || `msg-${m.role}-${m.createdAt || idx}-${idx}`;
}

/**
 * MessageView di-memo: pesan yang sudah selesai tidak boleh ikut render
 * ulang tiap fragmen stream. Tanpa memo, setiap delta merender ulang
 * SELURUH riwayat — termasuk ReactMarkdown untuk tiap jawaban lama — dan
 * biaya itu tumbuh linear terhadap panjang percakapan.
 */
export const MessageView = memo(function MessageView({
  m,
  showThinking,
  approvalPending,
  announceOutcome = false,
  onContinue,
  onRetry,
}: {
  m: ChatMessageRow;
  showThinking: boolean;
  approvalPending?: boolean;
  announceOutcome?: boolean;
  onContinue?: () => void;
  onRetry?: (messageId: string) => void;
}) {
  const openTask = useChatStore((s) => s.onOpenTask);
  const [copiedMsg, setCopiedMsg] = useState(false);
  const refreshHistory = useChatStore((s) => s.refreshHistory);
  const preferredWorkVisibility = useChatStore((s) => s.workVisibility[m.id]);
  const setWorkVisibility = useChatStore((s) => s.setWorkVisibility);
  const workOpen = Boolean(approvalPending) || (preferredWorkVisibility ?? m.responseState === "waiting_approval");
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState(false);

  const toolPairs = useMemo(() => {
    const calls = Array.isArray(m.toolCalls) ? m.toolCalls : [];
    const results = Array.isArray(m.toolResults) ? m.toolResults : [];
    const pairs = calls.map((call) => {
      const res = results.find((r) => r && r.id === call?.id);
      return { call: call || { id: "unknown", name: "tool" }, result: res };
    });
    for (const res of results) {
      if (res && !calls.some((c) => c && c.id === res.id)) {
        pairs.push({ call: { id: res.id || "res", name: "task" }, result: res });
      }
    }
    return pairs;
  }, [m.toolCalls, m.toolResults]);

  const lastLead = [...toolPairs].reverse().find(({ call }) => call.leadText)?.call.leadText;
  const outcome = responseOutcome(m.responseState);
  const partial = outcome !== undefined && outcome !== "waiting_approval";
  const answer = (!m.responseState || partial) && lastLead === m.content ? "" : m.content;
  const hasWork = toolPairs.length > 0 || Boolean(showThinking && m.reasoning);
  const handleCopyMessage = useCallback(() => {
    const text = m.role === "user" ? m.content : answer;
    if (!text) return;
    void navigator.clipboard?.writeText(text).then(() => {
      setCopiedMsg(true);
      setTimeout(() => setCopiedMsg(false), 2000);
    }).catch(() => setCopiedMsg(false));
  }, [m.role, m.content, answer]);

  const timeStr = useMemo(() => {
    if (!m.createdAt) return "";
    const ms = m.createdAt < 1e11 ? m.createdAt * 1000 : m.createdAt;
    return new Date(ms).toLocaleTimeString([], {
      hour: "2-digit",
      minute: "2-digit",
    });
  }, [m.createdAt]);

  if (m.role === "system_error") {
    const title = m.errorKind ? ERROR_KIND_TITLES[m.errorKind] : undefined;
    return (
      <div
        className="zcode-msg zcode-msg--error"
        data-message-content={m.content}
        data-message-role="error"
      >
        <ChatErrorCard
          title={title}
          message={m.content}
          live={false}

        />
      </div>
    );
  }

  const isUser = m.role === "user";

  if (isUser) {
    return (
      <div
        className="zcode-msg zcode-msg--user"
        data-message-content={m.content}
        data-message-role="user"
      >
        <div className="zcode-user-bubble">
          <MessageInputs message={m} />
          <div className="zcode-user-text">{m.content}</div>
          {(m.submissionState === "canceled" || m.submissionState === "interrupted" ||
            m.submissionState === "failed" || m.submissionState === "queued") && (
            <div className="chat-submission-state">
              {m.submissionState === "canceled" ? "Canceled before starting"
                : m.submissionState === "interrupted" ? "Interrupted"
                : m.submissionState === "failed" ? "Turn failed" : "Queued"}
              {onRetry && (m.submissionState === "failed" || m.submissionState === "interrupted") && (
                <button type="button" className="chat-error-btn" onClick={() => onRetry(m.id)}>
                  Retry this message
                </button>
              )}
            </div>
          )}
          <div className="zcode-msg-footer">
            {timeStr && <span className="zcode-msg-time mono">{timeStr}</span>}
            {m.content && (
              <button
                type="button"
                className={`zcode-copy-btn ${copiedMsg ? "is-copied" : ""}`}
                onClick={handleCopyMessage}
                title="Copy message"
                aria-label="Copy user message"
              >
                {copiedMsg ? (
                  <>
                    <CheckIcon size={12} className="text-ok" />
                    <span>Copied!</span>
                  </>
                ) : (
                  <>
                    <CopyIcon size={12} />
                    <span>Copy</span>
                  </>
                )}
              </button>
            )}
          </div>
        </div>
      </div>
    );
  }

  return (
    <div
      className="zcode-msg zcode-msg--assistant"
      data-message-content={m.content}
      data-message-role="assistant"
    >
      <div className="zcode-assistant-head">
        <span className="zcode-assistant-badge">
          <HexagonIcon size={14} className="logo-mark" />
          Agent1337
        </span>
      </div>

      {hasWork && (
        <details className="chat-work" open={workOpen}>
          <summary role="button" aria-expanded={workOpen} aria-disabled={approvalPending || undefined}
            onClick={(event) => {
              event.preventDefault();
              if (!approvalPending) setWorkVisibility(m.id, !workOpen);
            }}>
            Work{toolPairs.length > 0 && ` · ${toolPairs.length} ${toolPairs.length === 1 ? "step" : "steps"}`}
            {toolPairs.length > 0 && <WorkIssues steps={toolPairs} />}
            {approvalPending && " · Needs approval"}
          </summary>
          {toolPairs.length > 0 && <CopyWorkLog getEntries={() => toolPairs.flatMap(({ call, result }) => [
            call.leadText ?? "", { tool: call.name, result },
          ])} />}
          {showThinking && m.reasoning && (
            <details className="zcode-thoughts">
              <summary className="zcode-thoughts-head">Thought process</summary>
              <div className="zcode-thoughts-body mono">{m.reasoning}</div>
            </details>
          )}
          {toolPairs.map(({ call, result }, index) => (
            <div key={call.id || index}>
              {call.leadText && (
                <div className="zcode-msg-body md">
                  <Suspense fallback={<PlainTextBody text={call.leadText} />}>
                    <MarkdownBody text={call.leadText} />
                  </Suspense>
                </div>
              )}
              <ZCodeToolRow call={call} result={result} onOpenTask={openTask} />
            </div>
          ))}
        </details>
      )}
      {outcome && (
        <ResponseOutcome outcome={outcome} results={toolPairs.map(({ result }) => result)}
          hasAnswer={Boolean(answer)} live={announceOutcome}
          action={onContinue && <button type="button" className="btn btn--ghost" onClick={onContinue}>Continue</button>}
        />
      )}
      {answer && (
        <div className="zcode-msg-body md chat-response">
          <Suspense fallback={<PlainTextBody text={answer} />}>
            <MarkdownBody text={answer} conversationId={m.conversationId} />
          </Suspense>
        </div>
      )}
      {m.responseState === "unsaved" && (
        <div className="chat-submission-state" role="alert">
          {saveError ? "The response still could not be saved." : "Response not saved."}
          <button className="chat-error-btn" type="button" disabled={saving} onClick={async () => {
            setSaving(true);
            setSaveError(false);
            try {
              await chatRetrySave(m.conversationId, m.id);
              await refreshHistory();
            } catch {
              setSaveError(true);
            } finally {
              setSaving(false);
            }
          }}>{saving ? "Saving…" : "Retry save"}</button>
        </div>
      )}
      <div className="zcode-msg-footer">
        {timeStr && <span className="zcode-msg-time mono">{timeStr}</span>}
        {answer && (
          <button type="button" className="zcode-copy-btn" onClick={handleCopyMessage}>
            {copiedMsg ? <CheckIcon size={12} /> : <CopyIcon size={12} />}
            Copy response
          </button>
        )}
        <span className="sr-only" role="status">{copiedMsg ? "Response copied" : ""}</span>
      </div>
    </div>
  );
});
