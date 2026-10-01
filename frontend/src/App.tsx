import { useCallback, useEffect, useRef, useState } from "react";
import { ChatArea, type ChatMessage } from "./components/ChatArea";
import { Composer } from "./components/Composer";
import { HeaderBar } from "./components/HeaderBar";
import { Sidebar } from "./components/Sidebar";
import { TaskCardsArea } from "./components/TaskCard";
import { TaskDetailDrawer } from "./components/TaskDetailDrawer";
import { DevPanel } from "./features/dev/DevPanel";
import { useSettings } from "./features/settings/useSettings";
import {
  getWorkspaceInfo,
  onEvent,
  taskList,
  type TaskCountersEvent,
  type TaskCreatedEvent,
  type TaskLogEvent,
  type TaskProgressEvent,
  type TaskStatusEvent,
  type WorkspaceInfo,
  type WorkspaceRecoveredEvent,
} from "./lib/wails";
import { useTaskStore } from "./stores/taskStore";

let nextMsgId = 1;

function nowTime(): string {
  return new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

const PLACEHOLDER_REPLY =
  "Phase 1: the task pipeline is live. Use the Dev panel (sidebar) to run " +
  "discover_hosts through the real gateway → task manager path, or wait for " +
  "Phase 2 where the LLM agent drives it from this chat. Replies here are " +
  "still placeholders.";

export default function App() {
  const settings = useSettings();
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [busy, setBusy] = useState(false);
  const [workspace, setWorkspace] = useState<WorkspaceInfo | null>(null);
  const [drawerTaskId, setDrawerTaskId] = useState<string | null>(null);
  const replyTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const applyCreated = useTaskStore((s) => s.applyCreated);
  const applyStatus = useTaskStore((s) => s.applyStatus);
  const applyProgress = useTaskStore((s) => s.applyProgress);
  const applyCounters = useTaskStore((s) => s.applyCounters);
  const applyLog = useTaskStore((s) => s.applyLog);
  const applyRecovered = useTaskStore((s) => s.applyRecovered);
  const hydrateTasks = useTaskStore((s) => s.hydrate);

  // Event bus + hydrate awal task list (PLAN/01 §6).
  useEffect(() => {
    const offs = [
      onEvent<TaskCreatedEvent>("task:created", applyCreated),
      onEvent<TaskStatusEvent>("task:status", applyStatus),
      onEvent<TaskProgressEvent>("task:progress", applyProgress),
      onEvent<TaskCountersEvent>("task:counters", applyCounters),
      onEvent<TaskLogEvent>("task:log", applyLog),
      onEvent<WorkspaceRecoveredEvent>("workspace:recovered", applyRecovered),
    ];
    taskList()
      .then(hydrateTasks)
      .catch(() => undefined);
    return () => offs.forEach((off) => off());
  }, [applyCreated, applyStatus, applyProgress, applyCounters, applyLog, applyRecovered, hydrateTasks]);

  useEffect(() => {
    getWorkspaceInfo().then(setWorkspace);
    return () => {
      if (replyTimer.current) clearTimeout(replyTimer.current);
    };
  }, []);

  const send = useCallback((text: string) => {
    setMessages((prev) => [
      ...prev,
      { id: nextMsgId++, role: "user", text, time: nowTime() },
    ]);
    setBusy(true);
    // Dummy (Phase 0): jalur ChatSend → agent runtime menggantikan ini di Phase 2.
    replyTimer.current = setTimeout(() => {
      setMessages((prev) => [
        ...prev,
        { id: nextMsgId++, role: "assistant", text: PLACEHOLDER_REPLY, time: nowTime() },
      ]);
      setBusy(false);
    }, 400);
  }, []);

  const newChat = useCallback(() => {
    if (replyTimer.current) clearTimeout(replyTimer.current);
    setMessages([]);
    setBusy(false);
  }, []);

  // Ctrl+N: chat baru (PLAN 05 §6).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "n") {
        e.preventDefault();
        newChat();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [newChat]);

  const recovered = useTaskStore((s) => s.recovered);
  const dismissRecovered = useTaskStore((s) => s.dismissRecovered);

  return (
    <div className="app-shell">
      <Sidebar
        collapsed={sidebarCollapsed}
        onNewChat={newChat}
        onOpenTask={setDrawerTaskId}
        devPanel={<DevPanel onSubmitted={(taskId) => taskId && setDrawerTaskId(taskId)} />}
      />
      <div className="main-col">
        <HeaderBar
          theme={settings.theme}
          workspace={workspace}
          sidebarCollapsed={sidebarCollapsed}
          onToggleSidebar={() => setSidebarCollapsed((c) => !c)}
          onToggleTheme={() =>
            settings.setTheme(settings.theme === "dark" ? "light" : "dark")
          }
        />
        {recovered && recovered.length > 0 && (
          <div className="banner banner--warn" role="alert">
            {recovered.length} task(s) interrupted by a previous crash — artifacts are
            kept.{" "}
            <button className="btn btn--ghost" onClick={dismissRecovered}>
              Dismiss
            </button>
          </div>
        )}
        <ChatArea
          messages={messages}
          busy={busy}
          onQuickAction={send}
          taskCards={<TaskCardsArea onDetails={setDrawerTaskId} />}
        />
        <Composer disabled={busy} onSend={send} />
      </div>

      {drawerTaskId && (
        <TaskDetailDrawer taskId={drawerTaskId} onClose={() => setDrawerTaskId(null)} />
      )}
    </div>
  );
}
