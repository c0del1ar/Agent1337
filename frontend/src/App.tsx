import { useCallback, useEffect, useRef, useState } from "react";
import { ChatArea } from "./components/ChatArea";
import { Composer } from "./components/Composer";
import { HeaderBar } from "./components/HeaderBar";
import { Sidebar } from "./components/Sidebar";
import { TaskCardsArea } from "./components/TaskCard";
import { TaskDetailDrawer } from "./components/TaskDetailDrawer";
import { SettingsModal } from "./components/SettingsModal";
import { ScopeModal } from "./components/ScopeModal";
import { OnboardingModal } from "./components/OnboardingModal";
import { DevPanel } from "./features/dev/DevPanel";
import { useSettings } from "./features/settings/useSettings";
import {
  conversationCreate,
  conversationGet,
  conversationList,
  getWorkspaceInfo,
  onEvent,
  taskList,
  type ChatDeltaEvent,
  type ChatDoneEvent,
  type TaskCountersEvent,
  type TaskCreatedEvent,
  type TaskLogEvent,
  type TaskProgressEvent,
  type ScopeEntry,
  type TaskStatusEvent,
  type WorkspaceInfo,
  type WorkspaceRecoveredEvent,
  scopeGet,
  onboardingGet,
  onboardingAccept,
} from "./lib/wails";
import { useChatStore } from "./stores/chatStore";
import { useTaskStore } from "./stores/taskStore";

export default function App() {
  const settings = useSettings();
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [workspace, setWorkspace] = useState<WorkspaceInfo | null>(null);
  const [drawerTaskId, setDrawerTaskId] = useState<string | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [scopeOpen, setScopeOpen] = useState(false);
  const [scopeReason, setScopeReason] = useState<string | null>(null);
  const [scope, setScope] = useState<string[]>([]);
  const [onboardingOpen, setOnboardingOpen] = useState(false);

  const applyCreated = useTaskStore((s) => s.applyCreated);
  const applyStatus = useTaskStore((s) => s.applyStatus);
  const applyProgress = useTaskStore((s) => s.applyProgress);
  const applyCounters = useTaskStore((s) => s.applyCounters);
  const applyLog = useTaskStore((s) => s.applyLog);
  const applyRecovered = useTaskStore((s) => s.applyRecovered);
  const hydrateTasks = useTaskStore((s) => s.hydrate);

  const applyDelta = useChatStore((s) => s.applyDelta);
  const applyDone = useChatStore((s) => s.applyDone);
  const setConversations = useChatStore((s) => s.setConversations);
  const resetChat = useChatStore((s) => s.reset);
  const setOpenTaskHandler = useChatStore((s) => s.setOpenTaskHandler);

  // Event bus + hydrate awal (PLAN/01 §6).
  useEffect(() => {
    const offs = [
      onEvent<TaskCreatedEvent>("task:created", applyCreated),
      onEvent<TaskStatusEvent>("task:status", applyStatus),
      onEvent<TaskProgressEvent>("task:progress", applyProgress),
      onEvent<TaskCountersEvent>("task:counters", applyCounters),
      onEvent<TaskLogEvent>("task:log", applyLog),
      onEvent<WorkspaceRecoveredEvent>("workspace:recovered", applyRecovered),
      onEvent<ChatDeltaEvent>("chat:delta", applyDelta),
      onEvent<ChatDoneEvent>("chat:done", (e) => void applyDone(e)),
      onEvent<{ reason: string }>("workspace:scope-required", (e) => {
        setScopeReason(e.reason);
        setScopeOpen(true);
      }),
      onEvent<{ scope: string[] }>("workspace:scope-changed", (e) => setScope(e.scope ?? [])),
    ];
    taskList().then(hydrateTasks).catch(() => undefined);
    conversationList()
      .then(setConversations)
      .catch(() => undefined);
    return () => offs.forEach((off) => off());
  }, [
    applyCreated, applyStatus, applyProgress, applyCounters, applyLog,
    applyRecovered, applyDelta, applyDone, setConversations, hydrateTasks,
  ]);

  useEffect(() => {
    setOpenTaskHandler(setDrawerTaskId);
  }, [setOpenTaskHandler]);

  useEffect(() => {
    getWorkspaceInfo().then(setWorkspace);
    scopeGet()
      .then((entries: ScopeEntry[]) => setScope(entries.map((e) => e.cidr)))
      .catch(() => undefined);
    onboardingGet()
      .then((state) => setOnboardingOpen(!state?.acknowledged))
      .catch(() => undefined);
  }, []);

  const newChat = useCallback(() => {
    resetChat();
  }, [resetChat]);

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

  // Pastikan ada percakapan aktif sebelum kirim; kembalikan ID-nya.
  const ensureConversation = useCallback(async (): Promise<string | null> => {
    const active = useChatStore.getState().activeConvId;
    if (active) return active;
    try {
      const conv = await conversationCreate();
      const list = await conversationList();
      setConversations(list);
      const detail = await conversationGet(conv.id);
      if (detail) useChatStore.getState().setActive(detail);
      return conv.id;
    } catch {
      return null;
    }
  }, [setConversations]);

  const recovered = useTaskStore((s) => s.recovered);
  const dismissRecovered = useTaskStore((s) => s.dismissRecovered);

  return (
    <div className="app-shell">
      <Sidebar
        collapsed={sidebarCollapsed}
        onNewChat={newChat}
        onOpenTask={setDrawerTaskId}
        onOpenScope={() => {
          setScopeReason(null);
          setScopeOpen(true);
        }}
        scope={scope}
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
          onOpenSettings={() => setSettingsOpen(true)}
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
          busy={false}
          taskCards={<TaskCardsArea onDetails={setDrawerTaskId} />}
        />
        <Composer disabled={false} onEnsureConversation={ensureConversation} />
      </div>

      {drawerTaskId && (
        <TaskDetailDrawer taskId={drawerTaskId} onClose={() => setDrawerTaskId(null)} />
      )}
      <SettingsModal
        open={settingsOpen}
        theme={settings.theme}
        onClose={() => setSettingsOpen(false)}
        onToggleTheme={() =>
          settings.setTheme(settings.theme === "dark" ? "light" : "dark")
        }
      />
      <OnboardingModal
        open={onboardingOpen}
        onAccept={async () => {
          await onboardingAccept();
          setOnboardingOpen(false);
        }}
      />
      <ScopeModal
        open={scopeOpen}
        reason={scopeReason}
        onClose={() => setScopeOpen(false)}
        onSaved={(entries: ScopeEntry[]) => setScope(entries.map((e) => e.cidr))}
      />
    </div>
  );
}
