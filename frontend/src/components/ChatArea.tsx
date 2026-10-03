import { useEffect, useRef, type ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { CompassIcon, GlobeIcon, LockIcon, PlugIcon, RadioIcon } from "./icons";
import type { ChatMessageRow, ToolCallRecord } from "../lib/wails";
import { useChatStore } from "../stores/chatStore";
import { StepIndicator } from "./StepIndicator";
import { toolDisplayName } from "./TaskCard";

const QUICK_ACTIONS: { icon: typeof RadioIcon; title: string; sub: string; prompt: string }[] = [
  {
    icon: RadioIcon,
    title: "Discover",
    sub: "live hosts",
    prompt: "Discover live hosts in the 127.0.0.1/32 subnet using TCP ping",
  },
  {
    icon: GlobeIcon,
    title: "Workspace",
    sub: "info & scope",
    prompt: "Show me the workspace info and the active scan scope",
  },
  {
    icon: PlugIcon,
    title: "Check TCP",
    sub: "ports (phase 3)",
    prompt: "Check open TCP ports on my targets",
  },
  {
    icon: CompassIcon,
    title: "Enumerate",
    sub: "subdomains (phase 4)",
    prompt: "Enumerate subdomains for a domain",
  },
];

function EmptyState() {
  const setComposerText = useChatStore((s) => s.setComposerText);
  return (
    <div className="empty-state">
      <h1 className="empty-title">What would you like to check?</h1>
      <div className="quick-grid">
        {QUICK_ACTIONS.map((a) => (
          <button key={a.title} className="quick-tile" onClick={() => setComposerText(a.prompt)}>
            <span className="quick-icon">
              <a.icon size={18} />
            </span>
            <span className="quick-title">{a.title}</span>
            <span className="quick-sub">{a.sub}</span>
          </button>
        ))}
      </div>
      <p className="empty-note">
        Tools run locally. Chat and tool summaries are sent to the configured AI
        service.
      </p>
    </div>
  );
}

function ToolChip({ call }: { call: ToolCallRecord }) {
  return (
    <span className="tool-chip mono">
      ⚙ {call.name}
    </span>
  );
}

function MessageView({ m }: { m: ChatMessageRow }) {
  // PENTING (zustand v5): jangan buat fungsi baru di dalam selector.
  const openTask = useChatStore((s) => s.onOpenTask);
  if (m.role === "system_error") {
    return (
      <div className="msg msg--error">
        <div className="msg-label">
          <span className="msg-name">System</span>
        </div>
        <div className="msg-body">{m.content}</div>
      </div>
    );
  }
  const isUser = m.role === "user";
  return (
    <div className={`msg msg--${isUser ? "user" : "assistant"}`}>
      <div className="msg-label">
        <span className="msg-name">{isUser ? "You" : "Assistant"}</span>
        <span className="msg-time mono">
          {m.createdAt ? new Date(m.createdAt * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }) : ""}
        </span>
      </div>
      {(m.toolCalls?.length ?? 0) > 0 && (
        <div className="msg-tools">
          {m.toolCalls!.map((tc) => (
            <ToolChip key={tc.id} call={tc} />
          ))}
        </div>
      )}
      {m.content && (
        <div className={m.role === "assistant" ? "msg-body md" : "msg-body"}>
          {m.role === "assistant" ? (
            <ReactMarkdown remarkPlugins={[remarkGfm]}>{m.content}</ReactMarkdown>
          ) : (
            m.content
          )}
        </div>
      )}
      {(m.toolResults?.length ?? 0) > 0 && (
        <div className="msg-tool-results">
          {m.toolResults!.map((tr) =>
            tr.taskId ? (
              <button key={tr.id} className="tool-result-chip" onClick={() => openTask?.(tr.taskId!)}>
                {toolDisplayName(
                  m.toolCalls?.find((c) => c.id === tr.id)?.name ?? "task",
                )}{" "}
                → {tr.status}
              </button>
            ) : (
              <span key={tr.id} className="tool-result-chip">
                {m.toolCalls?.find((c) => c.id === tr.id)?.name ?? "tool"} → {tr.status}
              </span>
            ),
          )}
        </div>
      )}
    </div>
  );
}

export interface ChatAreaProps {
  busy: boolean;
  onRetry: (text: string) => void;
  taskCards?: ReactNode;
}

export function ChatArea({ busy, taskCards, onRetry }: ChatAreaProps) {
  const messages = useChatStore((s) => s.messages);
  const streaming = useChatStore((s) => s.streaming);
  const sendError = useChatStore((s) => s.sendError);
  const bottomRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
  }, [messages, busy]);

  if (messages.length === 0 && !busy) {
    return (
      <div className="chat-scroll">
        <div className="chat-inner">
          {sendError && (
            <div className="banner banner--error">
              {sendError}
              <button
                className="btn btn--ghost"
                onClick={() => {
                  const lastUser = [...messages].reverse().find((m) => m.role === "user");
                  if (lastUser) onRetry(lastUser.content);
                }}
              >
                Retry last message
              </button>
            </div>
          )}
          {taskCards}
          <StepIndicator />
          <EmptyState />
        </div>
      </div>
    );
  }

  return (
    <div className="chat-scroll" role="log" aria-live="polite">
      <div className="chat-inner">
        {taskCards}
        {messages.map((m) => (
          <MessageView key={m.id || m.createdAt} m={m} />
        ))}
        <StepIndicator />
        {streaming && (
          <div className="msg msg--assistant">
            <div className="msg-label">
              <span className="msg-name">Assistant</span>
            </div>
            <div className="msg-body msg--thinking" aria-label="Assistant is working">
              <span className="dot" />
              <span className="dot" />
              <span className="dot" />
            </div>
          </div>
        )}
        {sendError && (
          <div className="banner banner--error">
            {sendError}
            <button
              className="btn btn--ghost"
              onClick={() => {
                const lastUser = [...messages].reverse().find((m) => m.role === "user");
                if (lastUser) onRetry(lastUser.content);
              }}
            >
              Retry last message
            </button>
          </div>
        )}
        <div ref={bottomRef} />
      </div>
    </div>
  );
}
