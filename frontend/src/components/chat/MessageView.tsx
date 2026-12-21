import { memo, Suspense, useCallback, useMemo, useState } from "react";
import { CheckIcon, ChevronDownIcon, ChevronRightIcon, CopyIcon, HexagonIcon } from "../icons";
import type { ChatMessageRow, ToolCallRecord, ToolResultRecord } from "../../lib/wails";
import { useChatStore } from "../../stores/chatStore";
import { ChatErrorCard, ERROR_KIND_TITLES } from "../ChatErrorCard";
import { MarkdownBody, PlainTextBody } from "./MarkdownText";
import { ZCodeToolRow } from "./ZCodeToolRow";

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
  onRetry,
  retryText,
}: {
  m: ChatMessageRow;
  showThinking: boolean;
  onRetry?: (text: string) => void;
  retryText?: string;
}) {
  const openTask = useChatStore((s) => s.onOpenTask);
  const [copiedMsg, setCopiedMsg] = useState(false);
  const [thoughtsOpen, setThoughtsOpen] = useState(false);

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

  /**
   * Timeline terjalin (chatflow ala agent modern): teks narasi model,
   * baris tool, teks lagi — persis urutan keputusan model. Teks antar
   * langkah dibaca dari leadText yang dipersist backend pada call
   * pertama tiap iterasi; jawaban final adalah segmen teks terakhir.
   */
  const timeline = useMemo(() => {
    const segs: Array<
      | { kind: "text"; text: string }
      | { kind: "tool"; call: ToolCallRecord; result?: ToolResultRecord }
    > = [];
    let lastLead: string | undefined;
    for (const { call, result } of toolPairs) {
      if (call.leadText && call.leadText !== lastLead) {
        segs.push({ kind: "text", text: call.leadText });
        lastLead = call.leadText;
      }
      segs.push({ kind: "tool", call, result });
    }
    // Content = jawaban final; kalau turn berhenti kena iteration cap,
    // backend menyimpan teks iterasi terakhir di content SEKALIGUS
    // sebagai leadText call terakhir — render salah satu saja.
    if (m.content && m.content !== lastLead) {
      segs.push({ kind: "text", text: m.content });
    }
    return segs;
  }, [toolPairs, m.content]);

  const fullText = useMemo(
    () =>
      timeline
        .filter((s) => s.kind === "text")
        .map((s) => (s.kind === "text" ? s.text : ""))
        .join("\n\n") || m.content,
    [timeline, m.content],
  );

  const handleCopyMessage = useCallback(
    (e?: React.MouseEvent) => {
      e?.stopPropagation();
      if (!fullText) return;
      navigator.clipboard?.writeText(fullText).then(() => {
        setCopiedMsg(true);
        setTimeout(() => setCopiedMsg(false), 2000);
      });
    },
    [fullText],
  );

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
          extraActions={
            onRetry && retryText ? (
              <button
                type="button"
                className="chat-error-btn chat-error-btn--retry"
                onClick={() => onRetry(retryText)}
                title="Retry last message"
                aria-label="Retry last message"
              >
                Retry
              </button>
            ) : undefined
          }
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
          <div className="zcode-user-text">{m.content}</div>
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
        <div className="zcode-assistant-actions">
          {timeStr && <span className="zcode-msg-time mono">{timeStr}</span>}
          {fullText && (
            <button
              type="button"
              className={`zcode-copy-btn ${copiedMsg ? "is-copied" : ""}`}
              onClick={handleCopyMessage}
              title="Copy response (Markdown)"
              aria-label="Copy assistant response"
            >
              {copiedMsg ? (
                <>
                  <CheckIcon size={12} className="text-ok" />
                  <span>Copied response!</span>
                </>
              ) : (
                <>
                  <CopyIcon size={12} />
                  <span>Copy response</span>
                </>
              )}
            </button>
          )}
        </div>
      </div>

      {showThinking && m.reasoning && (
        <div className="zcode-thoughts">
          <button
            type="button"
            className="zcode-thoughts-head"
            onClick={() => setThoughtsOpen((v) => !v)}
            aria-expanded={thoughtsOpen}
          >
            {thoughtsOpen ? <ChevronDownIcon size={12} /> : <ChevronRightIcon size={12} />}
            <span className="zcode-thoughts-label">Thought process</span>
          </button>
          {thoughtsOpen && <div className="zcode-thoughts-body mono">{m.reasoning}</div>}
        </div>
      )}

      {timeline.map((seg, idx) =>
        seg.kind === "text" ? (
          <div className="zcode-msg-body md" key={`seg-text-${idx}`}>
            <Suspense fallback={<PlainTextBody text={seg.text} />}>
              <MarkdownBody text={seg.text} />
            </Suspense>
          </div>
        ) : (
          <ZCodeToolRow
            key={seg.call.id || `seg-tool-${idx}`}
            call={seg.call}
            result={seg.result}
            onOpenTask={openTask}
          />
        ),
      )}
    </div>
  );
});
