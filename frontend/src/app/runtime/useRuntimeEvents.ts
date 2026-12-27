import { useEffect } from "react";
import { createStreamBatcher } from "../../lib/streamBatch";
import type {
  AgentRun,
  AgentUpdateEvent,
  AskUserEvent,
  ChatDeltaEvent,
  ChatDoneEvent,
  ChatResetEvent,
  ChatRetryEvent,
  ChatThoughtEvent,
  ChatToolEvent,
  ChatTurnStartEvent,
  Conversation,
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

export function useRuntimeEvents({
  showThinkingRef,
  onEvent,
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
    const offs = [
      onEvent<TaskCreatedEvent>("task:created", applyCreated),
      onEvent<TaskStatusEvent>("task:status", applyStatus),
      onEvent<TaskProgressEvent>("task:progress", applyProgress),
      onEvent<TaskCountersEvent>("task:counters", applyCounters),
      onEvent<TaskLogEvent>("task:log", applyLog),
      onEvent<TaskResultsEvent>("task:results", applyResults),
      onEvent<TaskGateDecisionEvent>("task:gate_decision", applyGateDecision),
      onEvent<WorkspaceRecoveredEvent>("workspace:recovered", applyRecovered),
      onEvent<ChatTurnStartEvent>("chat:turn_start", applyTurnStart),
      onEvent<ChatDeltaEvent>("chat:delta", batcher.pushDelta),
      onEvent<ChatThoughtEvent>("chat:thought", batcher.pushThought),
      onEvent<ChatDoneEvent>("chat:done", (e) => {
        batcher.flush();
        void applyDone(e);
      }),
      onEvent<ChatToolEvent>("chat:tool", (e) => {
        batcher.flush();
        applyToolEvent(e);
      }),
      onEvent<ChatResetEvent>("chat:reset", (e) => {
        // Attempt baru meregenerasi dari awal: fragmen attempt yang putus
        // dibuang, bukan dikirim lalu ditimpa.
        batcher.drop(e.convId);
        applyReset(e);
      }),
      onEvent<ChatRetryEvent>("chat:retry", (e) => {
        batcher.flush();
        applyRetry(e);
      }),
      onEvent<MCPElicitEvent>("mcp:elicit", (e) => {
        batcher.flush();
        applyElicit(e);
      }),
      onEvent<{ id: string }>("mcp:elicit_closed", applyElicitClosed),
      onEvent<AskUserEvent>("chat:ask", (e) => {
        batcher.flush();
        applyAsk(e);
      }),
      onEvent<{ id: string }>("chat:ask_closed", applyAskClosed),
      onEvent<ProviderStatusEvent>("provider:status", applyProviderStatus),
      onEvent<QueuedMessage>("chat:queue", applyQueueEvent),
      onEvent<AgentUpdateEvent>("agent:update", onAgentUpdate),
      onEvent<AgentRun>("run:update", onRunUpdate),
      onEvent<RunEventPayload>("run:event", onRunEvent),
      onEvent<PlaybookStepEvent>("playbook:step", onPlaybookStep),
    ];
    taskList().then(hydrateTasks).catch(() => undefined);
    conversationList()
      .then(setConversations)
      .catch(() => undefined);
    return () => {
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
    taskList,
    hydrateTasks,
    conversationList,
    setConversations,
    showThinkingRef,
  ]);
}
