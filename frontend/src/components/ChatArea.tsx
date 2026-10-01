import { useEffect, useRef, type ReactNode } from "react";
import { CompassIcon, GlobeIcon, LockIcon, PlugIcon, RadioIcon } from "./icons";

export interface ChatMessage {
  id: number;
  role: "user" | "assistant";
  text: string;
  time: string; // HH:MM
}

export interface ChatAreaProps {
  messages: ChatMessage[];
  busy: boolean;
  onQuickAction: (text: string) => void;
  /** Task cards dirender di atas pesan (objek visual utama, PLAN/05 §1). */
  taskCards?: ReactNode;
}

const QUICK_ACTIONS: { icon: typeof RadioIcon; title: string; sub: string; prompt: string }[] = [
  {
    icon: RadioIcon,
    title: "Discover",
    sub: "live hosts",
    prompt: "Discover live hosts in my subnet",
  },
  {
    icon: PlugIcon,
    title: "Check TCP",
    sub: "ports",
    prompt: "Check open TCP ports on my targets",
  },
  {
    icon: GlobeIcon,
    title: "Probe HTTP",
    sub: "services",
    prompt: "Probe HTTP services on my targets",
  },
  {
    icon: LockIcon,
    title: "Inspect TLS",
    sub: "certificates",
    prompt: "Inspect TLS certificates on my targets",
  },
  {
    icon: CompassIcon,
    title: "Enumerate",
    sub: "subdomains",
    prompt: "Enumerate subdomains for a domain",
  },
];

function EmptyState({ onQuickAction }: { onQuickAction: (t: string) => void }) {
  return (
    <div className="empty-state">
      <h1 className="empty-title">What would you like to check?</h1>
      <div className="quick-grid">
        {QUICK_ACTIONS.map((a) => (
          <button
            key={a.title}
            className="quick-tile"
            onClick={() => onQuickAction(a.prompt)}
          >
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

export function ChatArea({ messages, busy, onQuickAction, taskCards }: ChatAreaProps) {
  const bottomRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
  }, [messages, busy]);

  if (messages.length === 0 && !busy) {
    return (
      <div className="chat-scroll">
        <div className="chat-inner">
          {taskCards}
          <EmptyState onQuickAction={onQuickAction} />
        </div>
      </div>
    );
  }

  return (
    <div className="chat-scroll" role="log" aria-live="polite">
      <div className="chat-inner">
        {taskCards}
        {messages.map((m) => (
          <div key={m.id} className={`msg msg--${m.role}`}>
            <div className="msg-label">
              <span className="msg-name">{m.role === "user" ? "You" : "Assistant"}</span>
              <span className="msg-time mono">{m.time}</span>
            </div>
            <div className="msg-body">{m.text}</div>
          </div>
        ))}
        {busy && (
          <div className="msg msg--assistant">
            <div className="msg-label">
              <span className="msg-name">Assistant</span>
            </div>
            <div className="msg-body msg--thinking" aria-label="Assistant is preparing">
              <span className="dot" />
              <span className="dot" />
              <span className="dot" />
            </div>
          </div>
        )}
        <div ref={bottomRef} />
      </div>
    </div>
  );
}
