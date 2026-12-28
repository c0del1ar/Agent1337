import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ArrowDownIcon } from "./icons";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { StepIndicator } from "./StepIndicator";
import { MessageNavRail, type MessageNavItem } from "./MessageNavRail";
import { ChatErrorPanel } from "./chat/ChatErrorPanel";
import { EmptyState } from "./chat/EmptyState";
import { MessageErrorBoundary } from "./chat/MessageErrorBoundary";
import { MessageView, messageKey } from "./chat/MessageView";
import { LiveTurn } from "./chat/LiveTurn";
import { AskUserCard, ElicitForm } from "./chat/UserPrompts";
import { AssessmentSummaryCard } from "./chat/AssessmentSummaryCard";

// Re-export: baris tool dipakai test dan beberapa pemanggil lama lewat
// modul ini. Implementasinya ada di chat/ZCodeToolRow.
export { ZCodeToolRow } from "./chat/ZCodeToolRow";

export interface ChatAreaProps {
  busy: boolean;
  onRetry: (messageId: string) => void;
  onContinue: () => void;
  /**
   * Tampilkan blok "Thought process" (live dan di riwayat). Dimatikan lewat
   * Settings: reasoning model yang mengalir terus adalah beban render
   * terbesar saat giliran berjalan.
   */
  showThinking?: boolean;
  /** Home / Command Center actions forwarded to the unified EmptyState. */
  homeProjects?: import("../lib/wails").WorkspaceEntry[];
  onOpenProject?: (project: import("../lib/wails").WorkspaceEntry) => void;
  onCreateProject?: () => void;
  onOpenSettings?: () => void;
  onOpenConversation?: (id: string) => void;
  onOpenTask?: (id: string) => void;
}

export function ChatArea({
  busy,
  onRetry,
  onContinue,
  showThinking = true,
  homeProjects,
  onOpenProject,
  onCreateProject,
  onOpenSettings,
  onOpenConversation,
  onOpenTask,
}: ChatAreaProps) {
  const activeConvId = useChatStore((s) => s.activeConvId);
  const loadingConv = useChatStore((s) => s.loadingConv);
  const historyError = useChatStore((s) => s.historyError);
  const refreshHistory = useChatStore((s) => s.refreshHistory);
  const messages = useChatStore((s) => s.messages);
  const conversations = useChatStore((s) => s.conversations);
  const streaming = useChatStore((s) => s.streaming);
  const finalizing = useChatStore((s) => s.finalizing);
  const chatError = useChatStore((s) => s.chatError);
  const dismissChatError = useChatStore((s) => s.dismissChatError);
  const turnCapped = useChatStore((s) => s.turnCapped);
  const turnPartial = useChatStore((s) => s.turnPartial);
  const contextNotice = useChatStore((s) => s.contextNotice);
  const turnAwaitingGate = useChatStore((s) => s.turnAwaitingGate);
  const elicitations = useChatStore((s) => s.elicitations);
  const asks = useChatStore((s) => s.asks);
  const bottomRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const prevConvIdRef = useRef<string | null>(activeConvId);
  const prevMsgCountRef = useRef<number>(messages.length);
  // Kunci pesan → elemen di timeline, untuk lompatan dari rail riwayat.
  const anchorsRef = useRef(new Map<string, HTMLElement>());

  const [isPinned, setIsPinned] = useState(true);
  const [hasNewMessages, setHasNewMessages] = useState(false);
  const [dismissedErrorKeys, setDismissedErrorKeys] = useState<Set<string>>(() => new Set());
  const taskMap = useTaskStore((s) => s.tasks);
  const pendingGateTasks = useMemo(
    () =>
      Object.values(taskMap).filter(
        (t) =>
          t.conversationId === activeConvId &&
          t.status === "pending_confirmation" &&
          !t.gateDecision,
      ),
    [taskMap, activeConvId],
  );
  const isPinnedRef = useRef(true);
  // Follow stream ter-batch rAF: satu penulisan scrollTop per frame,
  // bukan per fragmen (kontrak scroll DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §4.1).
  const followRafRef = useRef(0);

  const FOLLOW_THRESHOLD = 120;

  // Satu-satunya evaluator keadaan pin. Scroll dari elemen DALAM container
  // (thought box, code block) bubble ke sini dan SELALU diabaikan — mereka
  // punya kepemilikan scroll sendiri.
  const handleScroll = useCallback((e: React.UIEvent<HTMLDivElement>) => {
    const el = scrollRef.current;
    if (!el || e.target !== el) return;
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const pinned = distanceFromBottom <= FOLLOW_THRESHOLD;
    isPinnedRef.current = pinned;
    setIsPinned(pinned);
    if (pinned) {
      setHasNewMessages(false);
    }
  }, []);

  // Wheel ke atas adalah NIAT membaca ke belakang: lepas pin seketika,
  // sebelum event scroll (dan fragmen stream berikutnya) sempat membalikkan
  // keadaan. Inilah yang membunuh "nyangkut ke bawah mulu".
  const handleWheel = useCallback((e: React.WheelEvent<HTMLDivElement>) => {
    if (e.deltaY < 0 && isPinnedRef.current) {
      isPinnedRef.current = false;
      setIsPinned(false);
    }
  }, []);

  // When changing conversation, reset pinning state and immediately jump to bottom
  useEffect(() => {
    if (prevConvIdRef.current !== activeConvId) {
      prevConvIdRef.current = activeConvId;
      setDismissedErrorKeys(new Set());
      isPinnedRef.current = true;
      setIsPinned(true);
      setHasNewMessages(false);
      prevMsgCountRef.current = messages.length;
      if (scrollRef.current) {
        // EmptyState (no messages) starts at the top so its posture bar and
        // scope hint are visible; conversations with messages jump to bottom.
        scrollRef.current.scrollTop =
          messages.length === 0 ? 0 : scrollRef.current.scrollHeight;
      }
    }
  }, [activeConvId, messages.length]);

  // When messages or live stream content arrives:
  // If user is pinned to bottom: smoothly maintain bottom scroll
  // If user scrolled up to read earlier messages: NEVER hijack scroll, flag hasNewMessages
  //
  // Teks live TIDAK menambah messages (baris DB baru ditulis saat
  // chat:done), jadi LiveTurn melapor lewat onActivity tiap fragmen
  // terkumpul. Callback-nya imperatif: tidak ada state yang ditulis di sini,
  // sehingga langganan state stream tetap terkunci di leaf LiveTurn.
  const followStream = useCallback(() => {
    if (!isPinnedRef.current) {
      setHasNewMessages(true);
      return;
    }
    if (followRafRef.current) return;
    followRafRef.current = requestAnimationFrame(() => {
      followRafRef.current = 0;
      const el = scrollRef.current;
      if (el && isPinnedRef.current) el.scrollTop = el.scrollHeight;
    });
  }, []);

  useEffect(
    () => () => {
      if (followRafRef.current) cancelAnimationFrame(followRafRef.current);
    },
    [],
  );

  useEffect(() => {
    if (prevConvIdRef.current !== activeConvId) return;

    if (isPinnedRef.current) {
      if (scrollRef.current) {
        if (messages.length === 0 && !streaming) {
          scrollRef.current.scrollTop = 0;
        } else {
          scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
        }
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
    // behavior:"smooth" in scrollTo options ignores CSS scroll-behavior, so
    // reduced motion must be checked here (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §2).
    const reduceMotion =
      typeof window !== "undefined" &&
      window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    el.scrollTo({ top: el.scrollHeight, behavior: reduceMotion ? "auto" : "smooth" });
    isPinnedRef.current = true;
    setIsPinned(true);
    setHasNewMessages(false);
  }, []);

  // Satu tanda per pesan user di rail riwayat. Teksnya dirapatkan supaya
  // tooltip tetap satu baris walau pesannya multi-baris.
  const navItems = useMemo<MessageNavItem[]>(
    () =>
      messages
        .map((m, idx) => ({ m, key: messageKey(m, idx) }))
        .filter(({ m }) => m && m.role === "user")
        .map(({ m, key }) => ({ key, text: (m.content || "").trim().replace(/\s+/g, " ") })),
    [messages],
  );

  const renderedMessages = useMemo(() => {
    const list: Array<{ m: (typeof messages)[number]; key: string }> = [];
    messages.forEach((m, idx) => {
      if (!m) return;
      const key = messageKey(m, idx);
      const isActiveError = Boolean(
        chatError && m.role === "system_error" && m.content === chatError.message,
      );
      if (m.role === "system_error" && (isActiveError || dismissedErrorKeys.has(key))) return;
      list.push({ m, key });
    });
    return list;
  }, [messages, chatError, dismissedErrorKeys]);

  const dismissStickyError = useCallback(() => {
    if (!chatError) return;
    const idx = messages.findIndex(
      (m) => m && m.role === "system_error" && m.content === chatError.message,
    );
    if (idx >= 0 && messages[idx]) {
      const key = messageKey(messages[idx], idx);
      setDismissedErrorKeys((prev) => {
        const next = new Set(prev);
        next.add(key);
        return next;
      });
    }
    dismissChatError();
  }, [chatError, messages, dismissChatError]);

  // Panel sticky dirender di SEMUA jalur (percakapan kosong, memuat,
  // normal) supaya satu kegagalan tidak berpindah tempat atau hilang.
  const historyNotice = historyError ? (
    <div className="chat-error-dock" role="alert">
      <p>{historyError === "load" ? "Could not load this conversation." : "Could not refresh conversation history."}</p>
      <button type="button" className="chat-error-btn" onClick={() => void refreshHistory()}>
        Retry history
      </button>
    </div>
  ) : null;
  const stickyError = chatError ? (
    <ChatErrorPanel
      error={chatError}
      onDismiss={dismissStickyError}
      onContinue={onContinue}
      onRetry={onRetry}
    />
  ) : null;

  if (loadingConv || historyError === "load") {
    return (
      <div className="chat-area-wrapper pp-chat">
        <div className="chat-scroll" ref={scrollRef} key="loading">
          <div className="chat-inner">
            {loadingConv && <div className="zcode-loading-convo" role="status">
              <span className="zcode-spin">⟳</span>
              <span>Loading conversation…</span>
            </div>}
            {historyNotice}
          </div>
        </div>
        {stickyError}
      </div>
    );
  }

  // Giliran yang sudah berjalan tanpa satu pun pesan tersimpan (mis.
  // Continue pada percakapan yang baru dikompaksi) tetap butuh timeline
  // live — bukan layar kosong. finalizing juga: jawaban sudah dialirkan
  // tapi baris DB-nya belum tiba.
  if (messages.length === 0 && !busy && !streaming && !finalizing) {
    const activeConv = activeConvId
      ? conversations.find((c) => c.id === activeConvId)
      : undefined;
    if (activeConvId) {
      return (
        <div className="chat-area-wrapper pp-chat">
          <div className="chat-scroll" ref={scrollRef} key={activeConvId || "empty"}>
            <div className="chat-inner">
              <div className="chat-empty-existing" role="region" aria-label="Empty conversation">
                <h2 className="chat-empty-existing-title">This chat is empty</h2>
                <p className="chat-empty-existing-sub">
                  {activeConv?.title ? `“${activeConv.title}”` : "This conversation"} has no
                  messages yet. Describe what to investigate below — the agent will use this
                  conversation&apos;s project scope and settings.
                </p>
              </div>
            </div>
          </div>
          {historyError === "refresh" && historyNotice}
          {stickyError}
        </div>
      );
    }
    return (
      <div className="chat-area-wrapper pp-chat">
        <div className="chat-scroll" ref={scrollRef} key={activeConvId || "empty"}>
          <div className="chat-inner">
            <StepIndicator />
            <EmptyState
              projects={homeProjects}
              onOpenProject={onOpenProject}
              onCreateProject={onCreateProject}
              onOpenSettings={onOpenSettings}
              onOpenConversation={onOpenConversation}
              onOpenTask={onOpenTask}
            />
          </div>
        </div>
        {historyError === "refresh" && historyNotice}
        {stickyError}
      </div>
    );
  }

  return (
    <div className="chat-area-wrapper pp-chat">
      <div className="chat-scroll-region">
        <div
          id="chat-messages-scroll"
          className="chat-scroll"
          role="log"
          // Saat streaming, aria-live membuat screen reader (dan accessibility
          // tree browser) memproses ulang seluruh pane untuk tiap fragmen.
          // Announcement dikembalikan begitu giliran selesai — pesan final
          // tetap terbaca, tapi token-token antar tidak.
          aria-live={streaming ? "off" : "polite"}
          tabIndex={0}
          aria-label="Chat messages history"
          ref={scrollRef}
          onScroll={handleScroll}
          onWheel={handleWheel}
          key={activeConvId || "active"}
        >
          <div className="chat-inner">
            {renderedMessages.map(({ m, key }) => (
              // Anchor rail riwayat: pembungkus ini satu-satunya
              // penanda posisi pesan di DOM. Dibersihkan saat elemen
              // dilepas supaya peta tidak menahan node mati.
              <div
                key={key}
                data-nav-anchor={key}
                ref={(el) => {
                  if (el) anchorsRef.current.set(key, el);
                  else anchorsRef.current.delete(key);
                }}
              >
                <MessageErrorBoundary>
                  <MessageView
                    m={m}
                    showThinking={showThinking}
                    onRetry={chatError?.userMessageId === m.id ? undefined : onRetry}
                  />
                </MessageErrorBoundary>
              </div>
            ))}
            {/* finalizing = giliran sudah selesai, riwayat DB belum tiba:
                timeline live tetap tampil (tanpa spinner) sampai baris
                final menggantikannya dalam satu update. */}
            {contextNotice && (
              <details className="chat-work chat-context-notice">
                <summary>Context adjusted for this turn</summary>
                <p>
                  Estimated input {contextNotice.estimatedTokens.toLocaleString()} / {contextNotice.inputBudget.toLocaleString()} tokens.
                  {" "}{contextNotice.omittedMessages} earlier messages were left out of the full-text request.
                  {contextNotice.compactedMessages > 0 && ` A summary covers ${contextNotice.compactedMessages} earlier messages.`}
                </p>
              </details>
            )}
            {(streaming || finalizing) && (
              <LiveTurn showThinking={showThinking} onActivity={followStream} />
            )}
            {elicitations.map((e) => (
              <MessageErrorBoundary key={e.id}>
                <ElicitForm e={e} />
              </MessageErrorBoundary>
            ))}
            {asks.map((e) => (
              <MessageErrorBoundary key={e.id}>
                <AskUserCard e={e} />
              </MessageErrorBoundary>
            ))}
            {(turnCapped || turnPartial) && !streaming && (
              <div className="banner banner--info" role="status">
                {turnPartial ? "The model ended before completing its response. Partial work was saved."
                  : "The agent reached the iteration limit. Partial work was saved."}
                <button className="btn btn--ghost" onClick={onContinue}>
                  Continue
                </button>
              </div>
            )}
            {!streaming && (turnAwaitingGate || pendingGateTasks.length > 0) && (
              <div className="banner banner--warn gate-paused-banner" role="status">
                <strong>The agent is paused — approval needed.</strong>{" "}
                {pendingGateTasks.length > 0
                  ? `${pendingGateTasks.length} tool call${pendingGateTasks.length === 1 ? "" : "s"} waiting for your decision.`
                  : "A tool call is waiting for your decision."}{" "}
                Use Allow / Deny on the tool row above, or open the approval inbox (Ctrl+G). It
                resumes automatically once you decide.
              </div>
            )}
            {!streaming && !finalizing && !busy && (
              <AssessmentSummaryCard conversationId={activeConvId} />
            )}
            <div ref={bottomRef} />
          </div>
        </div>

        {/* Rail di-remount per percakapan: .chat-scroll punya key
            activeConvId dan ikut dilepas saat ganti percakapan, sedangkan
            effect rail hanya bergantung pada `visible`. Tanpa key, listener
            scroll dan ResizeObserver tetap menempel ke node lama yang sudah
            tidak di DOM — tanda aktif berhenti mengikuti scroll. */}
        <MessageNavRail
          key={`nav-${activeConvId || "active"}`}
          items={navItems}
          scrollRef={scrollRef}
          anchors={anchorsRef}
        />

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

      {historyError === "refresh" && historyNotice}
        {stickyError}
    </div>
  );
}
