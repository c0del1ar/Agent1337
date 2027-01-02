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
import { ContextAnnouncer, TurnContextNotice } from "./chat/TurnContextNotice";
import { ResponseOutcome } from "./chat/ResponseOutcome";
import { useChatFollow } from "./chat/useChatFollow";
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
  const turnPartial = useChatStore((s) => s.turnPartial);
  const partialRunId = useChatStore((s) => s.partialRunId);
  const playbackTruncated = useChatStore((s) => s.playbackTruncated);
  const contextNotice = useChatStore((s) => s.contextNotice);
  const contextAnnouncement = useChatStore((s) => s.contextAnnouncement);
  const turnAwaitingGate = useChatStore((s) => s.turnAwaitingGate);
  const elicitations = useChatStore((s) => s.elicitations);
  const asks = useChatStore((s) => s.asks);
  const bottomRef = useRef<HTMLDivElement>(null);
  const showTranscript = !loadingConv && historyError !== "load" &&
    (messages.length > 0 || busy || streaming || finalizing);
  const follow = useChatFollow(activeConvId, showTranscript);
  const { scrollRef, onActivity: followStream } = follow;
  // Kunci pesan → elemen di timeline, untuk lompatan dari rail riwayat.
  const anchorsRef = useRef(new Map<string, HTMLElement>());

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
  useEffect(() => setDismissedErrorKeys(new Set()), [activeConvId]);
  const lastMessage = messages.at(-1);
  const lastMessageId = lastMessage ? messageKey(lastMessage, messages.length - 1) : null;
  const lastActivity = useRef<{
    conversationId: string | null;
    messageId: string | null;
    pending: number;
  } | null>(null);
  const pendingCount = pendingGateTasks.length + elicitations.length + asks.length;
  useEffect(() => {
    const previous = lastActivity.current;
    lastActivity.current = showTranscript
      ? { conversationId: activeConvId, messageId: lastMessageId, pending: pendingCount }
      : null;
    if (showTranscript && previous?.conversationId === activeConvId &&
        (previous.messageId !== lastMessageId || previous.pending < pendingCount)) {
      followStream();
    }
  }, [showTranscript, activeConvId, lastMessageId, pendingCount, followStream]);

  const pendingGateIds = useMemo(() => new Set(pendingGateTasks.map((task) => task.id)), [pendingGateTasks]);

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

  const liveOutcome = turnPartial || undefined;
  const canContinue = liveOutcome === "partial" || liveOutcome === "context_limit";
  const latestResponse = useMemo(
    () => [...renderedMessages].reverse().find(({ m }) => m.role === "assistant"),
    [renderedMessages],
  );
  const outcomeRowKey = !streaming && !finalizing && liveOutcome && latestResponse?.m.responseState === liveOutcome &&
      (!partialRunId || latestResponse.m.runId === partialRunId)
    ? latestResponse.key : undefined;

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
          onScroll={follow.onScroll}
          onWheel={follow.onWheel}
          onKeyDown={follow.onKeyDown}
          onFocus={(event) => {
            // Cancel any pending transcript jump before the browser scrolls
            // a nested reader into view. End then belongs to that reader.
            const transcript = event.currentTarget;
            if (transcript.scrollHeight > transcript.clientHeight &&
                event.target.matches(".zcode-foldout-terminal, .chat-input-receipt pre")) {
              follow.pause();
            }
          }}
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
                tabIndex={-1}
                ref={(el) => {
                  if (el) anchorsRef.current.set(key, el);
                  else anchorsRef.current.delete(key);
                }}
              >
                <MessageErrorBoundary>
                  <MessageView
                    m={m}
                    showThinking={showThinking}
                    approvalPending={m.toolResults?.some((result) => result.taskId && pendingGateIds.has(result.taskId))}
                    announceOutcome={key === outcomeRowKey}
                    onContinue={key === outcomeRowKey && canContinue ? onContinue : undefined}
                    onRetry={chatError?.userMessageId === m.id ? undefined : onRetry}
                  />
                </MessageErrorBoundary>
              </div>
            ))}
            {/* finalizing = giliran sudah selesai, riwayat DB belum tiba:
                timeline live tetap tampil (tanpa spinner) sampai baris
                final menggantikannya dalam satu update. */}
            {/* Live region for in-turn adjustments. Mounted for the whole
                active turn, BEFORE any adjustment, so the first announcement
                is a change inside an existing region. Empty text = silent. */}
            {(streaming || finalizing) && (
              <ContextAnnouncer text={contextAnnouncement} />
            )}
            {streaming && playbackTruncated && (
              <p role="status" className="chat-submission-state">
                Only part of the live response could be restored. Saved messages will refresh when the turn ends.
              </p>
            )}
            {contextNotice && (
              <TurnContextNotice
                notice={contextNotice}
                hasMessage={(id) => renderedMessages.some(({ key }) => key === id)}
                onJump={(id) => {
                  const anchor = anchorsRef.current.get(id);
                  const transcript = scrollRef.current;
                  if (!anchor || !transcript) return;
                  follow.pause();
                  anchor.focus({ preventScroll: true });
                  transcript.scrollTop += anchor.getBoundingClientRect().top - transcript.getBoundingClientRect().top - 12;
                }}
              />
            )}
            {(streaming || finalizing) && (
              <LiveTurn
                showThinking={showThinking}
                onActivity={followStream}
                waiting={pendingGateTasks.length ? "approval" : (asks.length || elicitations.length) ? "input" : undefined}
              />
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
            {liveOutcome && !streaming && !outcomeRowKey && (
              <ResponseOutcome outcome={liveOutcome} live
                action={canContinue && <button type="button" className="btn btn--ghost" onClick={onContinue}>Continue</button>}
              />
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
          onJump={follow.pause}
        />

        {!follow.isPinned && (
          <button
            type="button"
            className={`chat-scroll-bottom-btn ${follow.hasNewActivity ? "chat-scroll-bottom-btn--unread" : ""}`}
            onClick={follow.jumpToLatest}
            aria-label="Jump to latest messages"
          >
            <ArrowDownIcon size={14} />
            <span>{follow.hasNewActivity ? "New activity · Jump to latest" : "Jump to latest"}</span>
          </button>
        )}
      </div>

      {historyError === "refresh" && historyNotice}
        {stickyError}
    </div>
  );
}
