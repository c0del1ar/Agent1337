import { useEffect } from "react";
import { toast } from "../../stores/toastStore";
import { createStreamBatcher } from "../../lib/streamBatch";
import {
  beginConversationListRequest,
  invalidateConversationListRequests,
  isConversationListRequestCurrent,
  useChatStore,
} from "../../stores/chatStore";
import type {
  AgentRun,
  AgentUpdateEvent,
  AskUserEvent,
  ChatDeltaEvent,
  ChatDoneEvent,
  ChatContextEvent,
  ChatResetEvent,
  ChatRetryEvent,
  ChatThoughtEvent,
  ChatToolEvent,
  ChatTurnStartEvent,
  Conversation,
  DesktopSnapshot,
  MCPElicitEvent,
  PlaybookStepEvent,
  ProviderStatusEvent,
  QueuedMessage,
  RunEventPayload,
  TaskCountersEvent,
  TaskCreatedEvent,
  TaskDTO,
  TaskGateDecisionEvent,
  TaskLogEvent,
  TaskProgressEvent,
  TaskResultsEvent,
  TaskStatusEvent,
  WorkspaceRecoveredEvent,
} from "../../lib/wails";

export type RuntimeEventSubscribe = <T>(
  name: string,
  cb: (payload: T) => void,
) => () => void;

export interface UseRuntimeEventsDeps {
  showThinkingRef: { current: boolean };
  onEvent: RuntimeEventSubscribe;
  desktopSnapshot: () => Promise<DesktopSnapshot>;
  taskList: () => Promise<TaskDTO[]>;
  hydrateTasks: (tasks: TaskDTO[]) => void;
  conversationList: () => Promise<Conversation[]>;
  setConversations: (list: Conversation[]) => void;
  applyCreated: (e: TaskCreatedEvent) => void;
  applyStatus: (e: TaskStatusEvent) => void;
  applyProgress: (e: TaskProgressEvent) => void;
  applyCounters: (e: TaskCountersEvent) => void;
  applyLog: (e: TaskLogEvent) => void;
  applyResults: (e: TaskResultsEvent) => void;
  applyGateDecision: (e: TaskGateDecisionEvent) => void;
  applyRecovered: (e: WorkspaceRecoveredEvent) => void;
  applyTurnStart: (e: ChatTurnStartEvent) => void;
  applyDelta: (e: ChatDeltaEvent) => void;
  applyThought: (e: ChatThoughtEvent) => void;
  applyDone: (e: ChatDoneEvent) => Promise<void>;
  applyToolEvent: (e: ChatToolEvent) => void;
  applyReset: (e: ChatResetEvent) => void;
  applyRetry: (e: ChatRetryEvent) => void;
  applyElicit: (e: MCPElicitEvent) => void;
  applyElicitClosed: (e: { id: string }) => void;
  applyAsk: (e: AskUserEvent) => void;
  applyAskClosed: (e: { id: string }) => void;
  applyProviderStatus: (e: ProviderStatusEvent) => void;
  applyQueueEvent: (e: QueuedMessage) => void;
  onAgentUpdate: (e: AgentUpdateEvent) => void;
  onRunUpdate: (e: AgentRun) => void;
  onRunEvent: (e: RunEventPayload) => void;
  onPlaybookStep: (e: PlaybookStepEvent) => void;
}

type BufferedTaskEvent =
  | { kind: "created"; payload: TaskCreatedEvent }
  | { kind: "status"; payload: TaskStatusEvent }
  | { kind: "progress"; payload: TaskProgressEvent }
  | { kind: "counters"; payload: TaskCountersEvent }
  | { kind: "log"; payload: TaskLogEvent }
  | { kind: "results"; payload: TaskResultsEvent }
  | { kind: "gate_decision"; payload: TaskGateDecisionEvent }
  | { kind: "recovered"; payload: WorkspaceRecoveredEvent };

type TaskEventHandlers = Pick<
  UseRuntimeEventsDeps,
  | "applyCreated"
  | "applyStatus"
  | "applyProgress"
  | "applyCounters"
  | "applyLog"
  | "applyResults"
  | "applyGateDecision"
  | "applyRecovered"
>;

function applyBufferedTaskEvent(
  event: BufferedTaskEvent,
  handlers: TaskEventHandlers,
): void {
  switch (event.kind) {
    case "created":
      handlers.applyCreated(event.payload);
      return;
    case "status":
      handlers.applyStatus(event.payload);
      return;
    case "progress":
      handlers.applyProgress(event.payload);
      return;
    case "counters":
      handlers.applyCounters(event.payload);
      return;
    case "log":
      handlers.applyLog(event.payload);
      return;
    case "results":
      handlers.applyResults(event.payload);
      return;
    case "gate_decision":
      handlers.applyGateDecision(event.payload);
      return;
    case "recovered":
      handlers.applyRecovered(event.payload);
      return;
  }
}

export function useRuntimeEvents({
  showThinkingRef,
  onEvent,
  desktopSnapshot,
  taskList,
  hydrateTasks,
  conversationList,
  setConversations,
  applyCreated,
  applyStatus,
  applyProgress,
  applyCounters,
  applyLog,
  applyResults,
  applyGateDecision,
  applyRecovered,
  applyTurnStart,
  applyDelta,
  applyThought,
  applyDone,
  applyToolEvent,
  applyReset,
  applyRetry,
  applyElicit,
  applyElicitClosed,
  applyAsk,
  applyAskClosed,
  applyProviderStatus,
  applyQueueEvent,
  onAgentUpdate,
  onRunUpdate,
  onRunEvent,
  onPlaybookStep,
}: UseRuntimeEventsDeps): void {
  useEffect(() => {
    let disposed = false;
    let taskHydrationPending = true;
    const bufferedTaskEvents: BufferedTaskEvent[] = [];
    const taskHandlers: TaskEventHandlers = {
      applyCreated,
      applyStatus,
      applyProgress,
      applyCounters,
      applyLog,
      applyResults,
      applyGateDecision,
      applyRecovered,
    };
    const dispatchTaskEvent = (event: BufferedTaskEvent) => {
      if (disposed) return;
      if (taskHydrationPending) {
        bufferedTaskEvents.push(event);
        return;
      }
      applyBufferedTaskEvent(event, taskHandlers);
    };
    const replayBufferedTaskEvents = () => {
      while (bufferedTaskEvents.length > 0) {
        const batch = bufferedTaskEvents.splice(0);
        for (const event of batch) {
          applyBufferedTaskEvent(event, taskHandlers);
        }
      }
      taskHydrationPending = false;
    };
    // Streaming digabung per frame: provider mengirim delta per token, dan
    // satu render per token membuat tombol tidak responsif. Event non-stream
    // (tool/done/reset) selalu mendahului flush supaya urutan timeline
    // tetap benar.
    const batcher = createStreamBatcher({
      onDelta: applyDelta,
      onThought: (e) => {
        if (showThinkingRef.current) applyThought(e);
      },
    });
    const subscribe = <T,>(name: string, cb: (payload: T) => void) =>
      onEvent<T>(name, (payload) => {
        if (!disposed) cb(payload);
      });
    // Subscribe first. An older snapshot cannot undo closes or completions
    // observed while the IPC request was in flight.
    let hydratingPrompts = true;
    let recoveryReceived = false;
    const closed = new Set<string>();
    const completed = new Set<string>();
    const offs = [
      subscribe<TaskCreatedEvent>("task:created", (e) =>
        dispatchTaskEvent({ kind: "created", payload: e }),
      ),
      subscribe<TaskStatusEvent>("task:status", (e) =>
        dispatchTaskEvent({ kind: "status", payload: e }),
      ),
      subscribe<TaskProgressEvent>("task:progress", (e) =>
        dispatchTaskEvent({ kind: "progress", payload: e }),
      ),
      subscribe<TaskCountersEvent>("task:counters", (e) =>
        dispatchTaskEvent({ kind: "counters", payload: e }),
      ),
      subscribe<TaskLogEvent>("task:log", (e) =>
        dispatchTaskEvent({ kind: "log", payload: e }),
      ),
      subscribe<TaskResultsEvent>("task:results", (e) =>
        dispatchTaskEvent({ kind: "results", payload: e }),
      ),
      subscribe<TaskGateDecisionEvent>("task:gate_decision", (e) =>
        dispatchTaskEvent({ kind: "gate_decision", payload: e }),
      ),
      subscribe<WorkspaceRecoveredEvent>("workspace:recovered", (e) => {
        recoveryReceived = true;
        dispatchTaskEvent({ kind: "recovered", payload: e });
      }),
      subscribe<ChatTurnStartEvent>("chat:turn_start", applyTurnStart),
      subscribe<ChatContextEvent>("chat:context", (event) => {
        // In-turn adjustments arrive mid-stream: flush the text that came
        // before them so the notice never renders ahead of earlier output.
        batcher.flush();
        useChatStore.getState().applyContextNotice(event);
      }),
      subscribe<ChatDeltaEvent>("chat:delta", batcher.pushDelta),
      subscribe<ChatThoughtEvent>("chat:thought", batcher.pushThought),
      subscribe<ChatDoneEvent>("chat:done", (e) => {
        batcher.flush();
        if (hydratingPrompts) completed.add(e.convId);
        void applyDone(e);
      }),
      subscribe<ChatToolEvent>("chat:tool", (e) => {
        batcher.flush();
        applyToolEvent(e);
      }),
      subscribe<ChatResetEvent>("chat:reset", (e) => {
        // Attempt baru meregenerasi dari awal: fragmen attempt yang putus
        // dibuang, bukan dikirim lalu ditimpa.
        batcher.drop(e.convId, e.msgId, e.sequence);
        applyReset(e);
      }),
      subscribe<ChatRetryEvent>("chat:retry", (e) => {
        batcher.flush();
        applyRetry(e);
      }),
      subscribe<MCPElicitEvent>("mcp:elicit", (e) => {
        batcher.flush();
        applyElicit(e);
      }),
      subscribe<{ id: string }>("mcp:elicit_closed", (event) => {
        if (hydratingPrompts) closed.add(event.id);
        applyElicitClosed(event);
      }),
      subscribe<AskUserEvent>("chat:ask", (e) => {
        batcher.flush();
        applyAsk(e);
      }),
      subscribe<{ id: string }>("chat:ask_closed", (event) => {
        if (hydratingPrompts) closed.add(event.id);
        applyAskClosed(event);
      }),
      subscribe<ProviderStatusEvent>("provider:status", applyProviderStatus),
      subscribe<QueuedMessage>("chat:queue", applyQueueEvent),
      subscribe<AgentUpdateEvent>("agent:update", onAgentUpdate),
      subscribe<AgentRun>("run:update", onRunUpdate),
      subscribe<RunEventPayload>("run:event", onRunEvent),
      subscribe<PlaybookStepEvent>("playbook:step", onPlaybookStep),
    ];
    desktopSnapshot().then(({ recoveredTaskIds, asks, elicitations }) => {
      if (disposed) return;
      if (!recoveryReceived && recoveredTaskIds.length) {
        dispatchTaskEvent({ kind: "recovered", payload: { taskIds: recoveredTaskIds } });
      }
      for (const ask of asks) {
        if (!closed.has(ask.id) && !completed.has(ask.convId)) applyAsk(ask);
      }
      for (const form of elicitations) {
        if (!closed.has(form.id) && !(form.convId && completed.has(form.convId))) applyElicit(form);
      }
    }).catch(() => {
      if (!disposed) toast.error("Could not restore pending prompts. Reload the window to retry.");
    }).finally(() => {
      hydratingPrompts = false;
      completed.clear();
      closed.clear();
    });
    taskList()
      .then((tasks) => {
        if (disposed) return;
        hydrateTasks(tasks);
        replayBufferedTaskEvents();
      })
      .catch(() => {
        if (disposed) return;
        // Snapshot gagal: event yang tertunda tetap direplay berurutan
        // tanpa snapshot, lalu alur kembali ke pemrosesan langsung.
        replayBufferedTaskEvents();
      });
    const conversationListToken = beginConversationListRequest();
    conversationList()
      .then((list) => {
        if (disposed) return;
        if (!isConversationListRequestCurrent(conversationListToken)) return;
        setConversations(list);
      })
      .catch(() => undefined);
    return () => {
      disposed = true;
      taskHydrationPending = false;
      bufferedTaskEvents.length = 0;
      if (isConversationListRequestCurrent(conversationListToken)) {
        invalidateConversationListRequests();
      }
      batcher.flush();
      offs.forEach((off) => off());
    };
  }, [
    applyCreated,
    applyStatus,
    applyProgress,
    applyCounters,
    applyLog,
    applyResults,
    applyGateDecision,
    applyRecovered,
    applyTurnStart,
    applyDelta,
    applyThought,
    applyDone,
    applyToolEvent,
    applyReset,
    applyRetry,
    applyElicit,
    applyElicitClosed,
    applyAsk,
    applyAskClosed,
    applyProviderStatus,
    applyQueueEvent,
    onAgentUpdate,
    onRunUpdate,
    onRunEvent,
    onPlaybookStep,
    onEvent,
    desktopSnapshot,
    taskList,
    hydrateTasks,
    conversationList,
    setConversations,
    showThinkingRef,
  ]);
}
