import { Component, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { ArrowDownIcon, CheckIcon, CompassIcon, CopyIcon, GlobeIcon, HexagonIcon, PlugIcon, RadioIcon } from "./icons";
import {
  taskApprove,
  taskDeny,
  type ChatMessageRow,
  type ToolCallRecord,
  type ToolResultRecord,
} from "../lib/wails";
import { useChatStore } from "../stores/chatStore";
import { StepIndicator } from "./StepIndicator";
import { toolDisplayName } from "./TaskCard";

const QUICK_ACTIONS: { icon: typeof RadioIcon; title: string; sub: string; prompt: string }[] = [
  {
    icon: RadioIcon,
    title: "Discover Hosts",
    sub: "Find active hosts in local subnet via TCP ping",
    prompt: "Discover live hosts in the 127.0.0.1/32 subnet using TCP ping",
  },
  {
    icon: GlobeIcon,
    title: "Workspace Scope",
    sub: "Inspect allowed targets, boundaries & workspace data",
    prompt: "Show me the workspace info and the active scan scope",
  },
  {
    icon: PlugIcon,
    title: "Port Scan",
    sub: "Scan TCP ports and fingerprint active services",
    prompt: "Check open TCP ports on my targets",
  },
  {
    icon: CompassIcon,
    title: "Subdomain Enumeration",
    sub: "Enumerate DNS records and discover web targets",
    prompt: "Enumerate subdomains for a domain",
  },
];

function EmptyState() {
  const setComposerText = useChatStore((s) => s.setComposerText);
  return (
    <div className="empty-state">
      <span className="empty-badge">Security Workspace</span>
      <h1 className="empty-title">What would you like to check?</h1>
      <p className="empty-subtitle">
        Select a common security assessment workflow below or type your objective in the composer.
      </p>
      <div className="quick-grid" role="group" aria-label="Quick actions">
        {QUICK_ACTIONS.map((a) => (
          <button key={a.title} className="quick-tile" onClick={() => setComposerText(a.prompt)}>
            <div className="quick-icon-box">
              <a.icon size={20} />
            </div>
            <div className="quick-tile-body">
              <div className="quick-title">{a.title}</div>
              <div className="quick-sub">{a.sub}</div>
            </div>
          </button>
        ))}
      </div>
      <p className="empty-note">
        Tools execute locally. Chat instructions and task summaries are sent to your configured provider.
      </p>
    </div>
  );
}

function formatShortArgs(args?: Record<string, unknown>): string {
  if (!args) return "";
  const parts: string[] = [];
  if (args.command) return String(args.command);
  if (args.targets) {
    if (Array.isArray(args.targets)) parts.push(`${args.targets.length} targets`);
    else parts.push(String(args.targets));
  }
  if (args.domain) parts.push(String(args.domain));
  if (args.ports) parts.push(`ports: ${args.ports}`);
  if (parts.length > 0) return parts.join(" · ");
  const keys = Object.keys(args).slice(0, 2);
  return keys.map((k) => `${k}: ${String(args[k])}`).join(" · ");
}

function ZCodeToolRow({
  call,
  result,
  onOpenTask,
}: {
  call: ToolCallRecord;
  result?: ToolResultRecord;
  onOpenTask?: ((id: string) => void) | null;
}) {
  const isError = result?.status === "error" || result?.status === "failed";
  const isDone = result?.status === "completed" || result?.status === "ok";
  const isRunning = !result || result.status === "running" || result.status === "queued";
  const isGate = result?.status === "pending_confirmation";
  const argsText = formatShortArgs(call.args);
  const isBackgroundTask = Boolean(result?.taskId);

  return (
    <div
      className={`zcode-tool ${
        isError ? "zcode-tool--error" : isDone ? "zcode-tool--done" : "zcode-tool--running"
      }`}
    >
      <div className="zcode-tool-main">
        <span className="zcode-tool-icon">
          {isRunning ? (
            <span className="zcode-spin">⟳</span>
          ) : isError ? (
            <span className="text-error">✗</span>
          ) : isGate ? (
            <span className="text-warn">⚠</span>
          ) : (
            <span className="text-ok">✓</span>
          )}
        </span>
        <span
          className={`zcode-badge ${
            isBackgroundTask ? "zcode-badge--task" : "zcode-badge--tool"
          }`}
          title={isBackgroundTask ? "Background Task (runs independently, tracks output/logs)" : "Inline Tool Execution"}
        >
          {isBackgroundTask ? "Task" : "Tool"}
        </span>
        <span className="zcode-tool-name">{toolDisplayName(call.name)}</span>
        {argsText && <span className="zcode-tool-param mono">{argsText}</span>}
      </div>
      <div className="zcode-tool-actions">
        <span
          className={`zcode-status-tag ${
            isError ? "tag--error" : isDone ? "tag--ok" : isGate ? "tag--warn" : "tag--info"
          }`}
        >
          {isGate ? "Needs approval" : result ? result.status : "running…"}
        </span>
        {isGate && result?.taskId && (
          <div className="zcode-gate-btns">
            <button
              className="btn btn--primary zcode-btn-sm"
              onClick={() => taskApprove(result.taskId!).catch(() => undefined)}
            >
              Allow
            </button>
            <button
              className="btn btn--danger zcode-btn-sm"
              onClick={() => taskDeny(result.taskId!, "denied_by_user").catch(() => undefined)}
            >
              Deny
            </button>
          </div>
        )}
        {result?.taskId && onOpenTask && (
          <button
            className="zcode-tool-open-btn"
            onClick={() => onOpenTask(result.taskId!)}
            title="Inspect background task details"
            aria-label={`Open ${call.name} task details`}
          >
            Task details ↗
          </button>
        )}
      </div>
    </div>
  );
}

interface MessageErrorBoundaryProps {
  children: ReactNode;
}

interface MessageErrorBoundaryState {
  hasError: boolean;
}

class MessageErrorBoundary extends Component<MessageErrorBoundaryProps, MessageErrorBoundaryState> {
  constructor(props: MessageErrorBoundaryProps) {
    super(props);
    this.state = { hasError: false };
  }

  static getDerivedStateFromError() {
    return { hasError: true };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    console.error("Message render failure:", error, info);
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="zcode-msg zcode-msg--error">
          <div className="banner banner--error">
            Unable to display message content.
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}

function CodeBlock({ language, code }: { language?: string; code: string }) {
  const [copied, setCopied] = useState(false);

  const lines = useMemo(() => code.split("\n"), [code]);
  const lineCount = lines.length;

  const handleCopy = useCallback(() => {
    navigator.clipboard?.writeText(code).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    });
  }, [code]);

  const displayLang = (language || "code").toLowerCase();

  return (
    <div className="chat-code-block" data-language={displayLang}>
      <div className="chat-code-header">
        <span className="chat-code-lang mono">{displayLang}</span>
        <span className="chat-code-meta mono">
          {lineCount} {lineCount === 1 ? "line" : "lines"}
        </span>
        <button
          type="button"
          className={`chat-code-copy-btn ${copied ? "is-copied" : ""}`}
          onClick={handleCopy}
          title="Copy code to clipboard"
          aria-label="Copy code to clipboard"
        >
          {copied ? (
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
      </div>
      <pre className="chat-code-pre mono">
        <code>{code}</code>
      </pre>
    </div>
  );
}

function MessageView({ m }: { m: ChatMessageRow }) {
  const openTask = useChatStore((s) => s.onOpenTask);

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

  const timeStr = useMemo(() => {
    if (!m.createdAt) return "";
    const ms = m.createdAt < 1e11 ? m.createdAt * 1000 : m.createdAt;
    return new Date(ms).toLocaleTimeString([], {
      hour: "2-digit",
      minute: "2-digit",
    });
  }, [m.createdAt]);

  if (m.role === "system_error") {
    return (
      <div className="zcode-msg zcode-msg--error">
        <div className="banner banner--error">{m.content}</div>
      </div>
    );
  }

  const isUser = m.role === "user";

  if (isUser) {
    return (
      <div className="zcode-msg zcode-msg--user">
        <div className="zcode-user-bubble">
          <div className="zcode-user-text">{m.content}</div>
          {timeStr && <span className="zcode-msg-time mono">{timeStr}</span>}
        </div>
      </div>
    );
  }

  return (
    <div className="zcode-msg zcode-msg--assistant">
      <div className="zcode-assistant-head">
        <span className="zcode-assistant-badge">
          <HexagonIcon size={14} className="logo-mark" />
          Agent1337
        </span>
        {timeStr && <span className="zcode-msg-time mono">{timeStr}</span>}
      </div>

      {toolPairs.length > 0 && (
        <div className="zcode-tools-container">
          {toolPairs.map(({ call, result }, idx) => (
            <ZCodeToolRow key={call.id || `call-${idx}`} call={call} result={result} onOpenTask={openTask} />
          ))}
        </div>
      )}

      {m.content && (
        <div className="zcode-msg-body md">
          <ReactMarkdown
            remarkPlugins={[remarkGfm]}
            components={{
              pre({ children }) {
                return <>{children}</>;
              },
              code({ className, children, ...props }) {
                const match = /language-([a-zA-Z0-9_-]+)/.exec(className || "");
                const codeStr = String(children).replace(/\n$/, "");
                const isBlock = Boolean(match) || String(children).includes("\n");
                if (isBlock) {
                  return <CodeBlock language={match ? match[1] : undefined} code={codeStr} />;
                }
                return (
                  <code className="zcode-inline-code" {...props}>
                    {children}
                  </code>
                );
              },
            }}
          >
            {typeof m.content === "string" ? m.content : String(m.content)}
          </ReactMarkdown>
        </div>
      )}
    </div>
  );
}

export interface ChatAreaProps {
  busy: boolean;
  onRetry: (text: string) => void;
}

export function ChatArea({ busy, onRetry }: ChatAreaProps) {
  const activeConvId = useChatStore((s) => s.activeConvId);
  const loadingConv = useChatStore((s) => s.loadingConv);
  const messages = useChatStore((s) => s.messages);
  const streaming = useChatStore((s) => s.streaming);
  const sendError = useChatStore((s) => s.sendError);
  const bottomRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const prevConvIdRef = useRef<string | null>(activeConvId);
  const prevMsgCountRef = useRef<number>(messages.length);

  const [isPinned, setIsPinned] = useState(true);
  const [hasNewMessages, setHasNewMessages] = useState(false);
  const isPinnedRef = useRef(true);

  // Monitor user scroll position: pin when within 80px of bottom, unpin when scrolled up
  const handleScroll = useCallback(() => {
    const el = scrollRef.current;
    if (!el) return;
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const pinned = distanceFromBottom <= 80;
    isPinnedRef.current = pinned;
    setIsPinned(pinned);
    if (pinned) {
      setHasNewMessages(false);
    }
  }, []);

  // When changing conversation, reset pinning state and immediately jump to bottom
  useEffect(() => {
    if (prevConvIdRef.current !== activeConvId) {
      prevConvIdRef.current = activeConvId;
      isPinnedRef.current = true;
      setIsPinned(true);
      setHasNewMessages(false);
      prevMsgCountRef.current = messages.length;
      if (scrollRef.current) {
        scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
      }
    }
  }, [activeConvId, messages.length]);

  // When messages or streaming deltas arrive:
  // If user is pinned to bottom: smoothly maintain bottom scroll
  // If user scrolled up to read earlier messages: NEVER hijack scroll, flag hasNewMessages
  useEffect(() => {
    if (prevConvIdRef.current !== activeConvId) return;

    if (isPinnedRef.current) {
      if (scrollRef.current) {
        scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
      }
    } else {
      if (messages.length > prevMsgCountRef.current || streaming) {
        setHasNewMessages(true);
      }
    }
    prevMsgCountRef.current = messages.length;
  }, [activeConvId, messages, streaming]);

  const scrollToBottom = useCallback(() => {
    const el = scrollRef.current;
    if (!el) return;
    el.scrollTo({ top: el.scrollHeight, behavior: "smooth" });
    isPinnedRef.current = true;
    setIsPinned(true);
    setHasNewMessages(false);
  }, []);

  if (loadingConv) {
    return (
      <div className="chat-area-wrapper">
        <div className="chat-scroll" ref={scrollRef} key="loading">
          <div className="chat-inner">
            <div className="zcode-loading-convo">
              <span className="zcode-spin">⟳</span>
              <span>Loading conversation…</span>
            </div>
          </div>
        </div>
      </div>
    );
  }

  if (messages.length === 0 && !busy) {
    return (
      <div className="chat-area-wrapper">
        <div className="chat-scroll" ref={scrollRef} key={activeConvId || "empty"}>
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
            <StepIndicator />
            <EmptyState />
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="chat-area-wrapper">
      <div
        className="chat-scroll"
        role="log"
        aria-live="polite"
        ref={scrollRef}
        onScroll={handleScroll}
        key={activeConvId || "active"}
      >
        <div className="chat-inner">
          {messages.filter(Boolean).map((m, idx) => (
            <MessageErrorBoundary key={m.id || `msg-${m.role}-${m.createdAt || idx}-${idx}`}>
              <MessageView m={m} />
            </MessageErrorBoundary>
          ))}
          <StepIndicator />
          {streaming && (
            <div className="zcode-msg zcode-msg--assistant">
              <div className="zcode-assistant-head">
                <span className="zcode-assistant-badge">
                  <HexagonIcon size={14} className="logo-mark" />
                  Agent1337
                </span>
              </div>
              <div className="zcode-thinking">
                <span className="zcode-thinking-label">Thinking</span>
                <span className="zcode-thinking-dots" aria-label="Working">
                  <span className="dot" />
                  <span className="dot" />
                  <span className="dot" />
                </span>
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

      {!isPinned && (
        <button
          type="button"
          className={`chat-scroll-bottom-btn ${hasNewMessages ? "chat-scroll-bottom-btn--unread" : ""}`}
          onClick={scrollToBottom}
          title="Scroll to bottom"
          aria-label="Scroll to latest messages"
        >
          <ArrowDownIcon size={14} />
          <span>{hasNewMessages ? "New messages ↓" : "Scroll to bottom"}</span>
        </button>
      )}
    </div>
  );
}
