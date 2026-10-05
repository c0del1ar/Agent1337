import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ChatArea } from "./components/ChatArea";
import { Composer } from "./components/Composer";
import { CommandPalette, type Command } from "./components/CommandPalette";
import { HeaderBar } from "./components/HeaderBar";
import { Sidebar } from "./components/Sidebar";
import { TaskDetailDrawer } from "./components/TaskDetailDrawer";
import { TaskSidebar } from "./components/TaskSidebar";
import { SettingsModal } from "./components/SettingsModal";
import { ShortcutsModal } from "./components/ShortcutsModal";
import { DevPanel } from "./features/dev/DevPanel";
import { useSettings } from "./features/settings/useSettings";
import {
  chatSend,
  chatContinue,
  conversationCreate,
  conversationGet,
  conversationList,
  conversationExportReport,
  getWorkspaceInfo,
  onEvent,
  taskCancel,
  taskList,
  type AgentUpdateEvent,
  type ChatDeltaEvent,
  type ChatDoneEvent,
  type ProviderStatusEvent,
  type QueuedMessage,
  type TaskCountersEvent,
  type TaskCreatedEvent,
  type PlaybookStepEvent,
  type TaskGateDecisionEvent,
  type TaskLogEvent,
  type TaskProgressEvent,
  type TaskStatusEvent,
  type WorkspaceInfo,
  type WorkspaceRecoveredEvent,
} from "./lib/wails";
import { useAgentStore } from "./stores/agentStore";
import { useChatStore } from "./stores/chatStore";
import { useTaskStore } from "./stores/taskStore";

export default function App() {
  const settings = useSettings();
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [workspace, setWorkspace] = useState<WorkspaceInfo | null>(null);
  const [drawerTaskId, setDrawerTaskId] = useState<string | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [tasksOpen, setTasksOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);

  const tasks = useTaskStore((s) => s.tasks);
  const activeConvId = useChatStore((s) => s.activeConvId);
  const runningTasksCount = useMemo(
    () =>
      activeConvId
        ? Object.values(tasks).filter(
            (t) => t.conversationId === activeConvId && (t.status === "running" || t.status === "queued"),
          ).length
        : 0,
    [tasks, activeConvId],
  );

  const agents = useAgentStore((s) => s.agents);
  const activeAgentsCount = useMemo(
    () =>
      Object.values(agents).filter(
        (a) => a.status === "running" || a.status === "waiting",
      ).length,
    [agents],
  );

  const applyCreated = useTaskStore((s) => s.applyCreated);
  const applyStatus = useTaskStore((s) => s.applyStatus);
  const applyProgress = useTaskStore((s) => s.applyProgress);
  const applyCounters = useTaskStore((s) => s.applyCounters);
  const applyLog = useTaskStore((s) => s.applyLog);
  const applyGateDecision = useTaskStore((s) => s.applyGateDecision);
  const applyRecovered = useTaskStore((s) => s.applyRecovered);
  const hydrateTasks = useTaskStore((s) => s.hydrate);

  const applyDelta = useChatStore((s) => s.applyDelta);
  const applyDone = useChatStore((s) => s.applyDone);
  const applyProviderStatus = useChatStore((s) => s.applyProviderStatus);
  const applyQueueEvent = useChatStore((s) => s.applyQueueEvent);
  const providerStatus = useChatStore((s) => s.providerStatus);
  const setConversations = useChatStore((s) => s.setConversations);
  const resetChat = useChatStore((s) => s.reset);
  const setOpenTaskHandler = useChatStore((s) => s.setOpenTaskHandler);
  const applyAgentUpdate = useAgentStore((s) => s.applyUpdate);
  const clearAgents = useAgentStore((s) => s.clear);

  // Event bus + hydrate awal (PLAN/01 §6).
  useEffect(() => {
    const offs = [
      onEvent<TaskCreatedEvent>("task:created", applyCreated),
      onEvent<TaskStatusEvent>("task:status", applyStatus),
      onEvent<TaskProgressEvent>("task:progress", applyProgress),
      onEvent<TaskCountersEvent>("task:counters", applyCounters),
      onEvent<TaskLogEvent>("task:log", applyLog),
      onEvent<TaskGateDecisionEvent>("task:gate_decision", applyGateDecision),
      onEvent<WorkspaceRecoveredEvent>("workspace:recovered", applyRecovered),
      onEvent<ChatDeltaEvent>("chat:delta", applyDelta),
      onEvent<ChatDoneEvent>("chat:done", (e) => void applyDone(e)),
      onEvent<ProviderStatusEvent>("provider:status", applyProviderStatus),
      onEvent<QueuedMessage>("chat:queue", applyQueueEvent),
      onEvent<AgentUpdateEvent>("agent:update", applyAgentUpdate),
      onEvent<PlaybookStepEvent>("playbook:step", (e) => {
        // Progres normal terlihat lewat task sidebar; yang perlu
        // diperlihatkan eksplisit hanya kegagalan/jeda run.
        if (e.status === "failed" || e.status === "paused") {
          const step = e.step > 0 ? ` (step ${e.step}/${e.total})` : "";
          const why = e.error ? `: ${e.error}` : "";
          alert(`Playbook "${e.name}" ${e.status}${step}${why}`);
        }
      }),
    ];
    taskList().then(hydrateTasks).catch(() => undefined);
    conversationList()
      .then(setConversations)
      .catch(() => undefined);
    return () => offs.forEach((off) => off());
  }, [
    applyCreated, applyStatus, applyProgress, applyCounters, applyLog,
    applyGateDecision,
    applyRecovered, applyDelta, applyDone, applyProviderStatus,
    setConversations, hydrateTasks,
    applyAgentUpdate,
  ]);

  // Pohon agen mengikuti conversation aktif: hydrate saat berpindah,
  // kosongkan saat chat baru.
  useEffect(() => {
    const unsub = useChatStore.subscribe((state, prev) => {
      if (state.activeConvId === prev.activeConvId) return;
      if (state.activeConvId) {
        void useAgentStore.getState().hydrate(state.activeConvId);
      } else {
        clearAgents();
      }
    });
    return unsub;
  }, [clearAgents]);

  // Hydrate pertama saat aplikasi buka conversation tersimpan.
  useEffect(() => {
    if (activeConvId) void useAgentStore.getState().hydrate(activeConvId);
  }, [activeConvId]);

  useEffect(() => {
    setOpenTaskHandler(setDrawerTaskId);
  }, [setOpenTaskHandler]);

  useEffect(() => {
    ensureConversationRef.current = ensureConversation;
    chatSendRef.current = async (convId, text, ids) => {
      await chatSend(convId, text, ids);
    };
  });

  useEffect(() => {
    getWorkspaceInfo().then(setWorkspace);
  }, []);

  const newChat = useCallback(() => {
    resetChat();
  }, [resetChat]);

  // Global Keyboard Shortcuts (PLAN 05 §6, Option 3)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const activeEl = document.activeElement;
      const isInput =
        activeEl instanceof HTMLInputElement ||
        activeEl instanceof HTMLTextAreaElement ||
        activeEl?.getAttribute("contenteditable") === "true";

      // Escape: Hierarchical dismissal
      if (e.key === "Escape") {
        if (paletteOpen) {
          e.preventDefault();
          setPaletteOpen(false);
          return;
        }
        if (shortcutsOpen) {
          e.preventDefault();
          setShortcutsOpen(false);
          return;
        }
        if (drawerTaskId) {
          e.preventDefault();
          setDrawerTaskId(null);
          return;
        }
        if (settingsOpen) {
          e.preventDefault();
          setSettingsOpen(false);
          return;
        }
        if (tasksOpen) {
          e.preventDefault();
          setTasksOpen(false);
          return;
        }
        if (isInput) {
          (activeEl as HTMLElement)?.blur();
          return;
        }
      }

      const ctrlOrMeta = e.ctrlKey || e.metaKey;

      // Ctrl/Cmd + K: Command palette (PLAN/05 §6)
      if (ctrlOrMeta && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + Shift + T: Toggle task drawer & agent tree
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "t") {
        e.preventDefault();
        setTasksOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + Shift + S: Toggle left navigation sidebar
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "s") {
        e.preventDefault();
        setSidebarCollapsed((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + N: New conversation
      if (ctrlOrMeta && !e.shiftKey && e.key.toLowerCase() === "n") {
        e.preventDefault();
        newChat();
        return;
      }

      // Ctrl/Cmd + / or ? (when not typing): Toggle shortcuts cheatsheet
      if ((ctrlOrMeta && e.key === "/") || (!isInput && e.key === "?")) {
        e.preventDefault();
        setShortcutsOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + Shift + C: Cancel focused/active running task
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "c") {
        e.preventDefault();
        const currentTasks = useTaskStore.getState().tasks;
        if (drawerTaskId && currentTasks[drawerTaskId]) {
          const t = currentTasks[drawerTaskId];
          if (t.status === "running" || t.status === "queued" || t.status === "canceling") {
            taskCancel(t.id).catch(() => undefined);
            return;
          }
        }
        const active = Object.values(currentTasks).find(
          (t) => t.status === "running" || t.status === "queued",
        );
        if (active) {
          taskCancel(active.id).catch(() => undefined);
        }
      }
    };

    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [drawerTaskId, newChat, paletteOpen, settingsOpen, shortcutsOpen, tasksOpen]);

  // Melanjutkan giliran yang berhenti karena iteration cap (PLAN/02 §8).
  const continueCappedTurn = useCallback(() => {
    const convId = useChatStore.getState().activeConvId;
    if (!convId) return;
    chatContinue(convId).catch((err) => {
      useChatStore.getState().setSendError(String(err));
    });
  }, []);

  // Fokus composer — bekas perilaku Ctrl+K, kini jadi perintah palette.
  const focusComposer = useCallback(() => {
    const input =
      document.getElementById("chat-composer-input") ??
      document.querySelector<HTMLTextAreaElement>(".composer-input");
    input?.focus();
  }, []);

  // Perintah palette: aksi tetap + perpindahan percakapan terbaru.
  const conversations = useChatStore((s) => s.conversations);
  const openConversation = useChatStore((s) => s.openConversation);
  const paletteCommands = useMemo<Command[]>(() => {
    const cancelActiveTask = () => {
      const currentTasks = useTaskStore.getState().tasks;
      const active = Object.values(currentTasks).find(
        (t) => t.status === "running" || t.status === "queued",
      );
      if (active) void taskCancel(active.id).catch(() => undefined);
    };
    const actions: Command[] = [
      { id: "new-chat", label: "New chat", hint: "Ctrl+N", section: "Actions", run: newChat },
      {
        id: "toggle-tasks",
        label: "Toggle tasks sidebar",
        hint: "Ctrl+Shift+T",
        section: "Actions",
        run: () => setTasksOpen((v) => !v),
      },
      {
        id: "toggle-sidebar",
        label: "Toggle navigation sidebar",
        hint: "Ctrl+Shift+S",
        section: "Actions",
        run: () => setSidebarCollapsed((v) => !v),
      },
      { id: "focus-composer", label: "Focus composer", hint: "Esc then type", section: "Actions", run: focusComposer },
      { id: "open-settings", label: "Open settings", section: "Actions", run: () => setSettingsOpen(true) },
      { id: "shortcuts", label: "Keyboard shortcuts", hint: "Ctrl+/", section: "Actions", run: () => setShortcutsOpen(true) },
      {
        id: "export-report",
        label: "Export conversation report (HTML)",
        section: "Actions",
        run: () => {
          const convId = useChatStore.getState().activeConvId;
          if (!convId) return;
          conversationExportReport(convId)
            .then((path) => path && console.info("report:", path))
            .catch((err) => console.error("export failed:", err));
        },
      },
      { id: "cancel-task", label: "Cancel active task", hint: "Ctrl+Shift+C", section: "Actions", run: cancelActiveTask },
    ];
    const convCommands: Command[] = conversations
      .slice()
      .sort((a, b) => b.updatedAt - a.updatedAt)
      .slice(0, 15)
      .map((c) => ({
        id: `conv-${c.id}`,
        label: c.title || c.id,
        section: "Conversations" as const,
        run: () => void openConversation(c.id),
      }));
    return [...actions, ...convCommands];
  }, [conversations, focusComposer, newChat, openConversation]);

  // Kirim ulang pesan user terakhir (setelah giliran gagal).
  const resendLast = useCallback(async (text: string) => {
    const convId = await ensureConversationRef.current?.();
    if (!convId) return;
    try {
      await chatSendRef.current?.(convId, text, []);
    } catch (err) {
      useChatStore.getState().setSendError(String(err));
    }
  }, []);

  // Pastikan ada percakapan aktif sebelum kirim; kembalikan ID-nya.
  const ensureConversationRef = useRef<(() => Promise<string | null>) | null>(null);
  const chatSendRef = useRef<((convId: string, text: string, ids: string[]) => Promise<void>) | null>(null);

  const ensureConversation = useCallback(async (): Promise<string | null> => {
    const active = useChatStore.getState().activeConvId;
    if (active) return active;
    try {
      // Multi-workspace: percakapan baru ikuti proyek yang dipilih di
      // sidebar (tombol New chat di bawah project); kosong = umum.
      const wsId = useChatStore.getState().pendingWorkspaceId ?? "";
      const conv = await conversationCreate(wsId);
      useChatStore.getState().setPendingWorkspace(null);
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
          onOpenShortcuts={() => setShortcutsOpen(true)}
          canExport={!!useChatStore.getState().activeConvId}
          onExportReport={() => {
            const convId = useChatStore.getState().activeConvId;
            if (!convId) return;
            conversationExportReport(convId)
              .then((path) => path && console.info("report:", path))
              .catch((err) => console.error("export failed:", err));
          }}
          tasksOpen={tasksOpen}
          onToggleTasks={() => setTasksOpen((v) => !v)}
          runningTasksCount={runningTasksCount + activeAgentsCount}
          providerStatus={providerStatus}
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
        {activeAgentsCount > 0 && !tasksOpen && (
          <div className="agent-compact-banner">
            <span className="agent-compact-dot" />
            <span className="agent-compact-text">
              {activeAgentsCount} agent{activeAgentsCount > 1 ? "s" : ""} active
            </span>
            <button
              type="button"
              className="agent-compact-btn"
              onClick={() => setTasksOpen(true)}
            >
              View tree ↗
            </button>
          </div>
        )}
        <ChatArea
          busy={false}
          onRetry={resendLast}
          onContinue={continueCappedTurn}
        />
        <Composer disabled={false} onEnsureConversation={ensureConversation} />
      </div>

      {tasksOpen && (
        <TaskSidebar
          onClose={() => setTasksOpen(false)}
          onOpenTask={setDrawerTaskId}
        />
      )}

      {drawerTaskId && (
        <TaskDetailDrawer taskId={drawerTaskId} onClose={() => setDrawerTaskId(null)} />
      )}
      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        commands={paletteCommands}
      />
      <SettingsModal
        open={settingsOpen}
        theme={settings.theme}
        fontScale={settings.fontScale}
        nativeBypass={settings.nativeBypass}
        onClose={() => setSettingsOpen(false)}
        onToggleTheme={() =>
          settings.setTheme(settings.theme === "dark" ? "light" : "dark")
        }
        onSetFontScale={settings.setFontScale}
        onToggleNativeBypass={() => settings.setNativeBypass(!settings.nativeBypass)}
      />
      <ShortcutsModal open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} />
    </div>
  );
}
