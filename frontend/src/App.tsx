import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Group, Panel, Separator } from "react-resizable-panels";
import { ChatArea } from "./components/ChatArea";
import { Composer } from "./components/Composer";
import { CommandPalette, type Command } from "./components/CommandPalette";
import { NavigationRail } from "./components/NavigationRail";
import { StatusBar } from "./components/StatusBar";
import { WhichKeyBar } from "./components/WhichKeyBar";
import { ApprovalInboxModal } from "./components/ApprovalInboxModal";
import { Tile } from "./components/Tile";
import { Sidebar } from "./components/Sidebar";
import { TaskSidebar } from "./components/TaskSidebar";
import { ShortcutsModal } from "./components/ShortcutsModal";
import { ToastHost } from "./components/ToastHost";
import { errorText, toast } from "./stores/toastStore";
import { ContextMenu } from "./components/ContextMenu";
import { statusLabel, statusPillClass, toolDisplayName } from "./components/TaskCard";
import { PlaybookStepper } from "./components/PlaybookStepper";
import { CreateProjectModal } from "./components/CreateProjectModal";
import { ProjectWorkspace, type ProjectWorkspaceTab } from "./components/ProjectWorkspace";
import { OperationsWorkspace } from "./components/OperationsWorkspace";
import { LibraryWorkspace, type LibraryTab } from "./components/LibraryWorkspace";
import {
  WorkbenchPanel,
  type WorkbenchOrigin,
  type WorkbenchRequest,
} from "./components/WorkbenchPanel";
import type { SettingsTab } from "./components/SettingsPage";
import { usePlaybookStore } from "./stores/playbookStore";
import { useRunStore } from "./stores/runStore";
import {
  FONT_SCALE_DEFAULT,
  stepFontScale,
  useSettings,
} from "./features/settings/useSettings";
import { createStreamBatcher } from "./lib/streamBatch";
import { PROJECTS_CHANGED_EVENT } from "./lib/projectEvents";

/**
 * Panel besar dimuat saat pertama dibutuhkan. Settings (yang menarik
 * MCPPanel + PlaybooksPanel), drawer detail task, dan DevPanel bersama-sama
 * menyumbang sebagian besar bundle, tapi tidak satu pun terlihat saat app
 * dibuka — memuatnya di awal hanya memperlambat start dan menambah memori.
 * Drawer dan Settings sudah di-render kondisional, jadi chunk-nya baru
 * diambil saat user membukanya.
 */
const SettingsPage = lazy(() =>
  import("./components/SettingsPage").then((m) => ({ default: m.SettingsPage })),
);
const TaskDetailDrawer = lazy(() =>
  import("./components/TaskDetailDrawer").then((m) => ({ default: m.TaskDetailDrawer })),
);
const AttackMatrix = lazy(() =>
  import("./components/AttackMatrix").then((m) => ({ default: m.AttackMatrix })),
);
const DevPanel = lazy(() =>
  import("./features/dev/DevPanel").then((m) => ({ default: m.DevPanel })),
);

import {
  Agent1337Logo,
  EyeOffIcon,
  FileTextIcon,
  HexagonIcon,
  PanelRightIcon,
  XIcon,
} from "./components/icons";
import { useBugHuntingStatus } from "./lib/bugHuntingStatus";
import { modKeyLabel } from "./lib/platform";
import {
  chatSend,
  chatContinue,
  chatRetry,
  conversationCreate,
  conversationCreatePrivate,
  conversationGet,
  conversationList,
  conversationExportReport,
  desktopWindowState,
  getWorkspaceInfo,
  onEvent,
  runGet,
  taskApprove,
  taskCancel,
  taskDeny,
  taskGet,
  taskList,
  workspaceList,
  type WorkspaceEntry,
  type AgentUpdateEvent,
  type ChatDeltaEvent,
  type ChatDoneEvent,
  type ChatResetEvent,
  type ChatRetryEvent,
  type MCPElicitEvent,
  type AskUserEvent,
  type ChatThoughtEvent,
  type ChatToolEvent,
  type ChatTurnStartEvent,
  type ProviderStatusEvent,
  type QueuedMessage,
  type TaskCountersEvent,
  type TaskCreatedEvent,
  type PlaybookStepEvent,
  type TaskGateDecisionEvent,
  type TaskLogEvent,
  type TaskProgressEvent,
  type TaskResultsEvent,
  type TaskStatusEvent,
  type TaskDTO,
  type WorkspaceInfo,
  type WorkspaceRecoveredEvent,
  type AgentRun,
  type RunEventPayload,
} from "./lib/wails";
import { useAgentStore } from "./stores/agentStore";
import { useChatStore } from "./stores/chatStore";
import { useTaskStore } from "./stores/taskStore";

export default function App() {
  const settings = useSettings();
  // Ref, bukan state: event bus di bawah didaftarkan sekali. Membaca setting
  // lewat ref menjaga handler tetap stabil tanpa melepas-pasang listener
  // tiap toggle.
  const showThinkingRef = useRef(settings.showThinking);
  useEffect(() => {
    showThinkingRef.current = settings.showThinking;
  }, [settings.showThinking]);

  // Parser markdown ada di chunk terpisah supaya shell bisa tampil lebih
  // dulu. Mulai ambil sekarang: riwayat percakapan baru tiba setelah
  // pemanggilan async ke backend, jadi chunk-nya sudah siap sebelum pesan
  // pertama dirender dan tidak ada kedipan teks polos.
  useEffect(() => {
    void import("./components/MarkdownBody");
  }, []);
  const [workspace, setWorkspace] = useState<WorkspaceInfo | null>(null);
  const [projects, setProjects] = useState<WorkspaceEntry[]>([]);
  const [drawerTaskId, setDrawerTaskId] = useState<string | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [settingsInitialTab, setSettingsInitialTab] = useState<SettingsTab>("basic");
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [attackOpen, setAttackOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [approvalsOpen, setApprovalsOpen] = useState(false);
  const [whichKeyVisible, setWhichKeyVisible] = useState(false);
  const [createProjectOpen, setCreateProjectOpen] = useState(false);
  const [projectWorkspaceId, setProjectWorkspaceId] = useState<string | null>(null);
  const [operationsOpen, setOperationsOpen] = useState(false);
  const [operationsFocusRunId, setOperationsFocusRunId] = useState<string | null>(null);
  const [operationsSession, setOperationsSession] = useState(0);
  const [libraryOpen, setLibraryOpen] = useState(false);
  const [libraryInitialTab, setLibraryInitialTab] = useState<LibraryTab>("tools");
  const [librarySession, setLibrarySession] = useState(0);
  const [workbench, setWorkbench] = useState<WorkbenchRequest | null>(null);
  const workbenchSeq = useRef(0);
  const taskWorkbenchReq = useRef(0);
  const workbenchReturnTask = useRef<string | null>(null);
  const [projectDestination, setProjectDestination] = useState<{
    tab: ProjectWorkspaceTab;
    findingId?: string;
    assetId?: string;
    assetValue?: string;
  } | null>(null);
  const projectReloadSeq = useRef(0);
  const reloadProjects = useCallback(() => {
    const seq = ++projectReloadSeq.current;
    return workspaceList()
      .then((list) => {
        if (seq !== projectReloadSeq.current) return;
        setProjects(list);
        setProjectWorkspaceId((cur) => (cur && list.some((p) => p.id === cur) ? cur : null));
        setWorkbench((cur) => (cur && list.some((p) => p.id === cur.projectId) ? cur : null));
      })
      .catch(() => undefined);
  }, []);

  // Compositor & Tile state (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §1 & §3)
  const [activeWorkspace, setActiveWorkspace] = useState<1 | 2 | 3>(2);
  const [focusedTile, setFocusedTile] = useState<"chat" | "tasks">("chat");
  const [soloTile, setSoloTile] = useState<"chat" | "tasks" | null>(null);
  const [tasksOpen, setTasksOpen] = useState(true);

  // Sidebar state (overlay / pinned, resizable width)
  const [sidebarOpen, setSidebarOpen] = useState(() => {
    try {
      const stored = localStorage.getItem("agent1337_sidebar_open");
      if (stored !== null) return stored === "true";
      return true;
    } catch {
      return true;
    }
  });
  const [sidebarPinned, setSidebarPinned] = useState(() => {
    try {
      const stored = localStorage.getItem("agent1337_sidebar_pinned");
      if (stored !== null) return stored === "true";
      return true;
    } catch {
      return true;
    }
  });
  const [sidebarWidth, setSidebarWidth] = useState<number>(() => {
    try {
      const stored = localStorage.getItem("agent1337_sidebar_width");
      if (stored) {
        const val = Number(stored);
        if (!isNaN(val) && val >= 200 && val <= 600) return val;
      }
    } catch {}
    return 280;
  });

  // Viewport breakpoint detection for responsive compositor canvas (< 860px)
  const [isNarrow, setIsNarrow] = useState<boolean>(() => {
    try {
      return typeof window !== "undefined" && window.matchMedia
        ? window.matchMedia("(max-width: 860px)").matches
        : false;
    } catch {
      return false;
    }
  });

  // Viewport breakpoint detection for standard laptop width (< 1360px)
  const [isMediumViewport, setIsMediumViewport] = useState<boolean>(() => {
    try {
      return typeof window !== "undefined" && window.matchMedia
        ? window.matchMedia("(max-width: 1360px)").matches
        : false;
    } catch {
      return false;
    }
  });

  useEffect(() => {
    if (typeof window === "undefined" || !window.matchMedia) return;
    const mql = window.matchMedia("(max-width: 860px)");
    setIsNarrow(mql.matches);
    const onChange = (e: MediaQueryListEvent) => setIsNarrow(e.matches);
    mql.addEventListener("change", onChange);
    return () => mql.removeEventListener("change", onChange);
  }, []);

  useEffect(() => {
    if (typeof window === "undefined" || !window.matchMedia) return;
    const mql = window.matchMedia("(max-width: 1360px)");
    setIsMediumViewport(mql.matches);
    const onChange = (e: MediaQueryListEvent) => setIsMediumViewport(e.matches);
    mql.addEventListener("change", onChange);
    return () => mql.removeEventListener("change", onChange);
  }, []);

  const [sidebarClosing, setSidebarClosing] = useState(false);

  const toggleSidebar = useCallback(() => {
    if (sidebarOpen) {
      setSidebarClosing(true);
      setTimeout(() => {
        setSidebarOpen(false);
        setSidebarClosing(false);
        try {
          localStorage.setItem("agent1337_sidebar_open", "false");
        } catch {}
      }, 180);
    } else {
      setSidebarClosing(false);
      setSidebarOpen(true);
      try {
        localStorage.setItem("agent1337_sidebar_open", "true");
      } catch {}
    }
  }, [sidebarOpen]);

  const handleResizeSidebarWidth = useCallback((w: number) => {
    const clamped = Math.max(220, Math.min(560, w));
    setSidebarWidth(clamped);
    try {
      localStorage.setItem("agent1337_sidebar_width", String(clamped));
    } catch {}
  }, []);

  const toggleSidebarPin = useCallback(() => {
    setSidebarPinned((prev) => {
      const next = !prev;
      try {
        localStorage.setItem("agent1337_sidebar_pinned", String(next));
      } catch {}
      return next;
    });
  }, []);

  const tasks = useTaskStore((s) => s.tasks);
  const activeConvId = useChatStore((s) => s.activeConvId);
  const autonomyMode = useChatStore((s) => s.autonomyMode);
  const conversations = useChatStore((s) => s.conversations);
  const pendingWorkspaceId = useChatStore((s) => s.pendingWorkspaceId);
  const setPendingWorkspace = useChatStore((s) => s.setPendingWorkspace);
  const activeConvWorkspaceId = useMemo(
    () =>
      activeConvId
        ? conversations.find((c) => c.id === activeConvId)?.workspaceId ?? ""
        : "",
    [activeConvId, conversations],
  );
  const bugHuntingStatus = useBugHuntingStatus(
    activeConvId ? activeConvWorkspaceId : pendingWorkspaceId ?? "",
  );

  // Auto-collapse pinned sidebar into overlay drawer below 1360px when TaskSidebar is open
  const effectiveSidebarPinned = sidebarPinned && !(isMediumViewport && tasksOpen);

  const runningTasksCount = useMemo(
    () =>
      activeConvId
        ? Object.values(tasks).filter(
            (t) => t.conversationId === activeConvId && (t.status === "running" || t.status === "queued"),
          ).length
        : 0,
    [tasks, activeConvId],
  );

  // Preload chunk task drawer: pembukaan pertama TIDAK BOLEH melewati
  // Suspense fallback kosong (blank → pop = blink). Chunk di-warm saat
  // ada task pertama dan saat idle awal; sesudah itu ia ter-cache.
  useEffect(() => {
    const warm = () => void import("./components/TaskDetailDrawer");
    const idle = window.setTimeout(warm, 2000);
    return () => window.clearTimeout(idle);
  }, []);
  useEffect(() => {
    if (Object.keys(tasks).length > 0) void import("./components/TaskDetailDrawer");
  }, [tasks]);

  // Matriks ATT&CK hanya berbicara tentang percakapan aktif: teknik yang
  // dijalankan di chat lain bukan bagian dari engagement ini.
  const convTasks = useMemo(
    () => (activeConvId ? Object.values(tasks).filter((t) => t.conversationId === activeConvId) : []),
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

  // Security gate pending confirmation tasks
  const pendingGates = useMemo(
    () => Object.values(tasks).filter((t) => t.status === "pending_confirmation" && !t.gateDecision),
    [tasks],
  );

  const handleApprove = useCallback((id: string) => {
    useTaskStore.getState().applyGateDecision({ taskId: id, decision: "approved" });
    taskApprove(id).catch(() => undefined);
  }, []);

  const handleDeny = useCallback((id: string) => {
    useTaskStore.getState().applyGateDecision({ taskId: id, decision: "denied", reason: "denied_by_user" });
    taskDeny(id, "denied_by_user").catch(() => undefined);
  }, []);

  const handleApproveAll = useCallback(() => {
    pendingGates.forEach((t) => {
      useTaskStore.getState().applyGateDecision({ taskId: t.id, decision: "approved" });
      taskApprove(t.id).catch(() => undefined);
    });
  }, [pendingGates]);

  const handleDenyAll = useCallback(() => {
    pendingGates.forEach((t) => {
      useTaskStore.getState().applyGateDecision({ taskId: t.id, decision: "denied", reason: "denied_by_user" });
      taskDeny(t.id, "denied_by_user").catch(() => undefined);
    });
  }, [pendingGates]);

  const applyCreated = useTaskStore((s) => s.applyCreated);
  const applyStatus = useTaskStore((s) => s.applyStatus);
  const applyProgress = useTaskStore((s) => s.applyProgress);
  const applyCounters = useTaskStore((s) => s.applyCounters);
  const applyLog = useTaskStore((s) => s.applyLog);
  const applyResults = useTaskStore((s) => s.applyResults);
  const applyGateDecision = useTaskStore((s) => s.applyGateDecision);
  const applyRecovered = useTaskStore((s) => s.applyRecovered);
  const markTaskRead = useTaskStore((s) => s.markRead);
  const markAllTasksRead = useTaskStore((s) => s.markAllRead);
  const hydrateTasks = useTaskStore((s) => s.hydrate);

  const applyDelta = useChatStore((s) => s.applyDelta);
  const applyThought = useChatStore((s) => s.applyThought);
  const applyDone = useChatStore((s) => s.applyDone);
  const applyToolEvent = useChatStore((s) => s.applyToolEvent);
  const applyReset = useChatStore((s) => s.applyReset);
  const applyTurnStart = useChatStore((s) => s.applyTurnStart);
  const applyRetry = useChatStore((s) => s.applyRetry);
  const applyElicit = useChatStore((s) => s.applyElicit);
  const applyElicitClosed = useChatStore((s) => s.applyElicitClosed);
  const applyAsk = useChatStore((s) => s.applyAsk);
  const applyAskClosed = useChatStore((s) => s.applyAskClosed);
  const applyProviderStatus = useChatStore((s) => s.applyProviderStatus);
  const applyQueueEvent = useChatStore((s) => s.applyQueueEvent);
  const providerStatus = useChatStore((s) => s.providerStatus);
  const providerConfigured = useChatStore((s) => s.providerConfigured);
  const chatStreaming = useChatStore((s) => s.streaming);
  const setConversations = useChatStore((s) => s.setConversations);
  const resetChat = useChatStore((s) => s.reset);
  const openConversation = useChatStore((s) => s.openConversation);
  const setOpenTaskHandler = useChatStore((s) => s.setOpenTaskHandler);
  const applyAgentUpdate = useAgentStore((s) => s.applyUpdate);
  const clearAgents = useAgentStore((s) => s.clear);

  // Event bus + hydrate awal (PLAN/01 §6).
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
      onEvent<ChatRetryEvent>("chat:retry", applyRetry),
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
      onEvent<AgentUpdateEvent>("agent:update", (e) => {
        applyAgentUpdate(e);
        useRunStore.getState().bumpAgents();
      }),
      onEvent<AgentRun>("run:update", (e) => {
        useRunStore.getState().applyUpdate(e);
      }),
      onEvent<RunEventPayload>("run:event", (e) => {
        useRunStore.getState().applyEvent(e);
      }),
      onEvent<PlaybookStepEvent>("playbook:step", (e) => {
        usePlaybookStore.getState().applyStepEvent(e);
      }),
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
    applyCreated, applyStatus, applyProgress, applyCounters, applyLog,
    applyResults,
    applyGateDecision,
    applyRecovered, applyDelta, applyThought, applyDone, applyToolEvent, applyReset, applyTurnStart, applyRetry, applyElicit, applyElicitClosed, applyAsk, applyAskClosed, applyProviderStatus,
    setConversations, hydrateTasks,
    applyAgentUpdate,
  ]);

  // Pohon agen mengikuti conversation aktif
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

  useEffect(() => {
    if (activeConvId) void useAgentStore.getState().hydrate(activeConvId);
  }, [activeConvId]);

  useEffect(() => {
    setOpenTaskHandler((id) => {
      setDrawerTaskId(id);
      markTaskRead(id);
    });
  }, [setOpenTaskHandler, markTaskRead]);

  // Notifikasi OS ditahan saat jendela fokus DAN terlihat — laporkan
  // keduanya ke backend (desktopWindowState) setiap kali berubah.
  useEffect(() => {
    const report = () => {
      void desktopWindowState(document.hasFocus(), document.visibilityState === "visible");
    };
    report();
    window.addEventListener("focus", report);
    window.addEventListener("blur", report);
    document.addEventListener("visibilitychange", report);
    return () => {
      window.removeEventListener("focus", report);
      window.removeEventListener("blur", report);
      document.removeEventListener("visibilitychange", report);
    };
  }, []);

  useEffect(() => onEvent<{ action: string; taskId?: string }>("desktop:action", (event) => {
    if (event.action === "open-task" && event.taskId) {
      setDrawerTaskId(event.taskId);
      markTaskRead(event.taskId);
    } else if (event.action === "approvals") {
      setApprovalsOpen(true);
    } else if (event.action === "active-tasks") {
      setTasksOpen(true);
      setActiveWorkspace(3);
    } else if (event.action === "mark-all-read") {
      markAllTasksRead();
    }
  }), [markTaskRead, markAllTasksRead]);

  useEffect(() => {
    ensureConversationRef.current = ensureConversation;
    chatSendRef.current = async (convId, text, ids) => {
      await chatSend(convId, text, ids);
    };
  });

  useEffect(() => {
    let alive = true;
    getWorkspaceInfo()
      .then((info) => {
        if (alive) setWorkspace(info);
      })
      .catch(() => undefined);
    void reloadProjects();
    const onChange = () => {
      void reloadProjects();
    };
    window.addEventListener(PROJECTS_CHANGED_EVENT, onChange);
    return () => {
      alive = false;
      projectReloadSeq.current++;
      window.removeEventListener(PROJECTS_CHANGED_EVENT, onChange);
    };
  }, [reloadProjects]);

  useEffect(() => {
    if (paletteOpen) void reloadProjects();
  }, [paletteOpen, reloadProjects]);

  // Focus composer helper
  const focusComposer = useCallback(() => {
    setFocusedTile("chat");
    const input =
      document.getElementById("chat-composer-input") ??
      document.querySelector<HTMLTextAreaElement>(".composer-input");
    input?.focus();
  }, []);

  // Switch tile focus helper with DOM focus shifting (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
  const switchTileFocus = useCallback((target?: "chat" | "tasks", focusElement = false) => {
    setFocusedTile((prev) => {
      const next = target ?? (prev === "chat" ? "tasks" : "chat");
      if (focusElement) {
        requestAnimationFrame(() => {
          // Never steal focus or clear selection if user highlighted text
          const selection = window.getSelection()?.toString() || "";
          if (selection.trim().length > 0) return;

          if (next === "chat") {
            const input =
              document.getElementById("chat-composer-input") ??
              document.querySelector<HTMLTextAreaElement>(".composer-input");
            input?.focus();
          } else {
            const taskList =
              document.getElementById("tasks-tile-list") ??
              document.querySelector<HTMLElement>(".task-sidebar-list");
            taskList?.focus();
          }
        });
      }
      return next;
    });
  }, []);

  const ensureChatSurface = useCallback(() => {
    setProjectWorkspaceId(null);
    setProjectDestination(null);
    setOperationsOpen(false);
    setLibraryOpen(false);
    workbenchReturnTask.current = null;
    setWorkbench(null);
    if (activeWorkspace === 3 || soloTile === "tasks") {
      setActiveWorkspace(2);
      setSoloTile(null);
      setTasksOpen(true);
    }
    setFocusedTile("chat");
  }, [activeWorkspace, soloTile]);

  const newChat = useCallback(() => {
    ensureChatSurface();
    resetChat();
    switchTileFocus("chat", true);
  }, [ensureChatSurface, resetChat, switchTileFocus]);

  const newPrivateChat = useCallback(async () => {
    try {
      ensureChatSurface();
      const wsId = useChatStore.getState().pendingWorkspaceId ?? "";
      const conv = await conversationCreatePrivate(wsId);
      useChatStore.getState().setPendingWorkspace(null);
      useChatStore.getState().setActive({
        id: conv.id,
        title: conv.title,
        createdAt: conv.createdAt,
        updatedAt: conv.updatedAt,
        workspaceId: conv.workspaceId,
        ephemeral: conv.ephemeral,
        messages: [],
      });
      conversationList()
        .then(setConversations)
        .catch(() => undefined);
      switchTileFocus("chat", true);
    } catch (err) {
      toast.error("Could not start private session", errorText(err));
    }
  }, [ensureChatSurface, setConversations, switchTileFocus]);

  // Canvas crossfade on workspace switch or tile solo (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §2)
  const [canvasSwitching, setCanvasSwitching] = useState(false);

  const triggerCanvasSwitch = useCallback(() => {
    setCanvasSwitching(true);
    setTimeout(() => setCanvasSwitching(false), 160);
  }, []);

  // Workspaces selection (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
  const selectWorkspace = useCallback((ws: 1 | 2 | 3) => {
    triggerCanvasSwitch();
    setActiveWorkspace(ws);
    if (ws === 1) {
      setSoloTile("chat");
      setTasksOpen(false);
      switchTileFocus("chat");
    } else if (ws === 2) {
      setSoloTile(null);
      setTasksOpen(true);
    } else if (ws === 3) {
      setSoloTile("tasks");
      setTasksOpen(true);
      switchTileFocus("tasks");
    }
  }, [switchTileFocus, triggerCanvasSwitch]);

  const cycleWorkspace = useCallback(() => {
    setActiveWorkspace((current) => {
      const next = (current === 1 ? 2 : current === 2 ? 3 : 1) as 1 | 2 | 3;
      selectWorkspace(next);
      return next;
    });
  }, [selectWorkspace]);

  const openProjectWorkspace = useCallback((project: WorkspaceEntry) => {
    triggerCanvasSwitch();
    ensureChatSurface();
    setProjectWorkspaceId(project.id);
    setProjectDestination({ tab: "overview" });
  }, [ensureChatSurface, triggerCanvasSwitch]);

  const openProjectDestination = useCallback(
    (projectId: string, tab: ProjectWorkspaceTab, findingId?: string) => {
      const project = projects.find((p) => p.id === projectId);
      if (!project) return;
      triggerCanvasSwitch();
      ensureChatSurface();
      setProjectWorkspaceId(project.id);
      setProjectDestination({ tab, findingId });
    },
    [ensureChatSurface, projects, triggerCanvasSwitch],
  );

  const openOperations = useCallback(
    (runId: string | null = null) => {
      triggerCanvasSwitch();
      ensureChatSurface();
      setOperationsOpen(true);
      setOperationsFocusRunId(runId);
      setOperationsSession((n) => n + 1);
    },
    [ensureChatSurface, triggerCanvasSwitch],
  );

  const openRunFromContext = useCallback(
    (runId: string) => {
      setDrawerTaskId(null);
      openOperations(runId);
    },
    [openOperations],
  );

  const openLibrary = useCallback(
    (tab: LibraryTab = "tools") => {
      triggerCanvasSwitch();
      ensureChatSurface();
      setLibraryInitialTab(tab);
      setLibrarySession((n) => n + 1);
      setLibraryOpen(true);
    },
    [ensureChatSurface, triggerCanvasSwitch],
  );

  const openSettings = useCallback((tab: SettingsTab = "basic") => {
    setSettingsInitialTab(tab);
    setSettingsOpen(true);
  }, []);

  const closeSettings = useCallback(() => {
    setSettingsOpen(false);
    setSettingsInitialTab("basic");
  }, []);

  const referenceInConversation = useCallback(
    (text: string) => {
      ensureChatSurface();
      useChatStore.getState().setComposerText(text);
      switchTileFocus("chat", true);
      requestAnimationFrame(() => {
        const input =
          document.getElementById("chat-composer-input") ??
          document.querySelector<HTMLTextAreaElement>(".composer-input");
        input?.focus();
      });
    },
    [ensureChatSurface, switchTileFocus],
  );

  const openWorkbenchProject = useCallback(
    (
      projectId: string,
      projectName: string,
      req: { section: "files" | "output" | "artifacts"; origin: WorkbenchOrigin },
      returnDrawerTaskId?: string,
    ) => {
      taskWorkbenchReq.current += 1;
      workbenchSeq.current += 1;
      workbenchReturnTask.current = returnDrawerTaskId ?? null;
      setWorkbench({
        projectId,
        projectName,
        section: req.section,
        origin: req.origin,
        nonce: workbenchSeq.current,
      });
      setFocusedTile("chat");
    },
    [],
  );

  const closeWorkbench = useCallback(() => {
    const restoreTaskId = workbenchReturnTask.current;
    workbenchReturnTask.current = null;
    setWorkbench(null);
    if (restoreTaskId) setDrawerTaskId(restoreTaskId);
  }, []);

  const openWorkbenchForTask = useCallback(
    async (taskId: string, artifactId?: string) => {
      const req = ++taskWorkbenchReq.current;
      let task: TaskDTO | null = useTaskStore.getState().tasks[taskId] ?? null;
      if (!task) task = await taskGet(taskId).catch(() => null);
      if (req !== taskWorkbenchReq.current) return;
      if (!task) {
        toast.error("Workbench unavailable", "Task not found.");
        return;
      }
      let projectId = task.projectId ?? "";
      if (!projectId && task.conversationId) {
        const conv = useChatStore
          .getState()
          .conversations.find((c) => c.id === task.conversationId);
        if (conv?.workspaceId) projectId = conv.workspaceId;
        if (!projectId) {
          const fresh = await conversationGet(task.conversationId).catch(() => null);
          if (req !== taskWorkbenchReq.current) return;
          if (fresh?.workspaceId) projectId = fresh.workspaceId;
        }
      }
      if (!projectId && task.runId) {
        const run = await runGet(task.runId).catch(() => null);
        if (req !== taskWorkbenchReq.current) return;
        if (run?.projectId) projectId = run.projectId;
      }
      if (!projectId) {
        toast.error("Workbench unavailable", "This task is not linked to a registered project.");
        return;
      }
      let project = projects.find((p) => p.id === projectId) ?? null;
      if (!project) {
        const list = await workspaceList().catch(() => [] as WorkspaceEntry[]);
        if (req !== taskWorkbenchReq.current) return;
        setProjects(list);
        project = list.find((p) => p.id === projectId) ?? null;
      }
      if (!project) {
        toast.error("Workbench unavailable", "Project is no longer registered.");
        return;
      }
      setDrawerTaskId(null);
      openWorkbenchProject(
        project.id,
        project.name,
        {
          section: artifactId ? "artifacts" : "output",
          origin: {
            kind: artifactId ? "artifact" : "task",
            label: artifactId
              ? `Artifact ${artifactId} · Task ${taskId}`
              : `Task ${taskId} · ${task.tool}`,
            taskId,
            artifactId,
            runId: task.runId,
          },
        },
        taskId,
      );
    },
    [openWorkbenchProject, projects],
  );

  const handleOpenConversation = useCallback(
    async (id: string) => {
      ensureChatSurface();
      await openConversation(id);
    },
    [ensureChatSurface, openConversation],
  );

  const newChatInProject = useCallback(
    (projectId: string) => {
      setPendingWorkspace(projectId);
      ensureChatSurface();
      resetChat();
      switchTileFocus("chat", true);
    },
    [ensureChatSurface, resetChat, setPendingWorkspace, switchTileFocus],
  );

  const goHome = useCallback(() => {
    setPendingWorkspace(null);
    ensureChatSurface();
    resetChat();
    requestAnimationFrame(() => {
      const input =
        document.getElementById("chat-composer-input") ??
        document.querySelector<HTMLTextAreaElement>(".composer-input");
      input?.focus();
    });
  }, [ensureChatSurface, resetChat, setPendingWorkspace]);

  const openProjectsDestination = useCallback(() => {
    if (projects.length === 0) {
      setCreateProjectOpen(true);
      return;
    }
    const currentWsId = activeConvId
      ? conversations.find((c) => c.id === activeConvId)?.workspaceId
      : pendingWorkspaceId;
    const preferred =
      (currentWsId && projects.find((p) => p.id === currentWsId)) || projects[0];
    openProjectWorkspace(preferred);
  }, [activeConvId, conversations, openProjectWorkspace, pendingWorkspaceId, projects]);

  const handleProjectCreated = useCallback(
    (entry: WorkspaceEntry) => {
      setProjects((prev) => (prev.some((p) => p.id === entry.id) ? prev : [...prev, entry]));
      void reloadProjects();
      openProjectWorkspace(entry);
    },
    [openProjectWorkspace, reloadProjects],
  );

  const toggleSolo = useCallback((tile: "chat" | "tasks") => {
    triggerCanvasSwitch();
    setSoloTile((prev) => {
      if (prev === tile) return null;
      switchTileFocus(tile);
      return tile;
    });
  }, [switchTileFocus, triggerCanvasSwitch]);

  const toggleTasks = useCallback(() => {
    setTasksOpen((prev) => {
      const next = !prev;
      if (next && soloTile === "chat") {
        setSoloTile(null);
      }
      return next;
    });
  }, [soloTile]);

  // Global Keyboard Shortcuts (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const activeEl = document.activeElement;
      const isInput =
        activeEl instanceof HTMLInputElement ||
        activeEl instanceof HTMLTextAreaElement ||
        activeEl?.getAttribute("contenteditable") === "true";

      // Which-key hints bar on Ctrl held
      if ((e.key === "Control" || e.key === "Meta") && !isInput) {
        setWhichKeyVisible(true);
      }

      // Escape: Hierarchical dismissal
      if (e.key === "Escape") {
        if (paletteOpen) {
          e.preventDefault();
          setPaletteOpen(false);
          return;
        }
        if (approvalsOpen) {
          e.preventDefault();
          setApprovalsOpen(false);
          return;
        }
        if (shortcutsOpen) {
          e.preventDefault();
          setShortcutsOpen(false);
          return;
        }
        if (attackOpen) {
          e.preventDefault();
          setAttackOpen(false);
          return;
        }
        if (drawerTaskId) {
          e.preventDefault();
          setDrawerTaskId(null);
          return;
        }
        if (settingsOpen) {
          e.preventDefault();
          closeSettings();
          return;
        }
        if (workbench) {
          e.preventDefault();
          closeWorkbench();
          return;
        }
        if (sidebarOpen && !sidebarPinned) {
          e.preventDefault();
          setSidebarOpen(false);
          return;
        }
        // Dismiss typing focus before touching the canvas arrangement, so
        // Escape in the composer never jumps workspaces.
        if (isInput) {
          (activeEl as HTMLElement)?.blur();
          return;
        }
        // Canvas unwind: fixed solo workspaces (1/3) step back to the split,
        // transient solos collapse — Escape must never land as a no-op.
        if (activeWorkspace === 1 || activeWorkspace === 3) {
          e.preventDefault();
          selectWorkspace(2);
          return;
        }
        if (soloTile) {
          e.preventDefault();
          setSoloTile(null);
          return;
        }
      }

      const ctrlOrMeta = e.ctrlKey || e.metaKey;

      // Ctrl/Cmd + '+' / '-' / '0': zoom UI 50%–200%, seperti browser.
      // '=' dan '_' ikut ditangani karena layout US mengirim karakter
      // bergeser itu untuk Ctrl+Shift+= dan Ctrl+Shift+-. Berlaku juga saat
      // fokus di input: mengubah ukuran teks tidak boleh menuntut klik dulu.
      if (ctrlOrMeta && (e.key === "+" || e.key === "=" || e.key === "-" || e.key === "_" || e.key === "0")) {
        e.preventDefault();
        if (e.key === "0") {
          settings.setFontScale(FONT_SCALE_DEFAULT);
        } else {
          // Baca skala yang sedang terpasang, bukan dari closure: menahan
          // tombol mengirim keydown lebih cepat daripada React me-render
          // ulang, dan nilai basi akan membuat sebagian langkah hilang.
          const attr = document.documentElement.getAttribute("data-font-scale");
          const current = Number(attr);
          const up = e.key === "+" || e.key === "=";
          settings.setFontScale(
            stepFontScale(Number.isFinite(current) ? current : FONT_SCALE_DEFAULT, up ? 1 : -1),
          );
        }
        return;
      }

      // Ctrl/Cmd + P or K: Command palette (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && (e.key.toLowerCase() === "p" || e.key.toLowerCase() === "k")) {
        e.preventDefault();
        setPaletteOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + 1..3: Workspaces (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && !e.shiftKey && (e.key === "1" || e.key === "2" || e.key === "3")) {
        e.preventDefault();
        const ws = Number(e.key) as 1 | 2 | 3;
        selectWorkspace(ws);
        return;
      }

      // Ctrl/Cmd + ; or ': Move focus between tiles (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && (e.key === ";" || e.key === "'")) {
        e.preventDefault();
        switchTileFocus(undefined, true);
        return;
      }

      // Ctrl/Cmd + \: Solo / un-solo focused tile (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && !e.shiftKey && (e.key === "\\" || e.code === "Backslash")) {
        e.preventDefault();
        setSoloTile((prev) => (prev ? null : focusedTile));
        return;
      }

      // Ctrl/Cmd + G: Approvals inbox (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && !e.shiftKey && e.key.toLowerCase() === "g") {
        e.preventDefault();
        setApprovalsOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + I: Jump to composer from any tile (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && !e.shiftKey && e.key.toLowerCase() === "i") {
        e.preventDefault();
        focusComposer();
        return;
      }

      // Ctrl/Cmd + Shift + N: New private (ephemeral) conversation
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "n") {
        e.preventDefault();
        void newPrivateChat();
        return;
      }

      // Ctrl/Cmd + N: New conversation
      if (ctrlOrMeta && !e.shiftKey && e.key.toLowerCase() === "n") {
        e.preventDefault();
        newChat();
        return;
      }

      // Ctrl/Cmd + Shift + T: Toggle task tile
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "t") {
        e.preventDefault();
        toggleTasks();
        return;
      }

      // Ctrl/Cmd + B or Ctrl/Cmd + Shift + S: Toggle navigation sidebar
      if (
        (ctrlOrMeta && !e.shiftKey && e.key.toLowerCase() === "b") ||
        (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "s")
      ) {
        e.preventDefault();
        toggleSidebar();
        return;
      }

      // Ctrl/Cmd + / or ? (when not typing): Toggle shortcuts cheatsheet
      if ((ctrlOrMeta && e.key === "/") || (!isInput && e.key === "?")) {
        e.preventDefault();
        setShortcutsOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + Shift + A: ATT&CK coverage matrix
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "a") {
        e.preventDefault();
        setAttackOpen((prev) => !prev);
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

    const onKeyUp = (e: KeyboardEvent) => {
      if (e.key === "Control" || e.key === "Meta") {
        setWhichKeyVisible(false);
      }
    };

    const onBlur = () => {
      setWhichKeyVisible(false);
    };

    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
    };
  }, [
    activeWorkspace,
    approvalsOpen,
    attackOpen,
    drawerTaskId,
    focusComposer,
    focusedTile,
    newChat,
    newPrivateChat,
    paletteOpen,
    selectWorkspace,
    settingsOpen,
    closeSettings,
    closeWorkbench,
    workbench,
    shortcutsOpen,
    sidebarOpen,
    sidebarPinned,
    settings.setFontScale,
    soloTile,
    switchTileFocus,
    toggleSidebar,
    toggleTasks,
  ]);

  // Melanjutkan giliran yang berhenti karena iteration cap.
  //
  // beginTurn dipanggil SINKRON di klik: backend baru mengirim
  // chat:turn_start setelah menyusun konteks (dan kadang menjalankan
  // kompaksi), dan selama itu UI tanpa indikator apa pun terlihat
  // seperti membeku — lalu jawabannya muncul sekaligus.
  const continueCappedTurn = useCallback(() => {
    const convId = useChatStore.getState().activeConvId;
    if (!convId) return;
    useChatStore.getState().beginTurn(convId);
    chatContinue(convId).catch((err) => {
      useChatStore.getState().cancelPendingTurn();
      useChatStore.getState().setChatError(String(err));
    });
  }, []);

  // Export laporan percakapan dengan umpan balik yang terlihat.
  //
  // Dialog "Save as" Wails mengembalikan string kosong kalau user
  // membatalkan — itu bukan kegagalan dan tidak perlu pesan. Selain itu
  // hasilnya selalu diberitahukan: tanpa ini export yang berhasil dan yang
  // gagal tampak identik, karena di build terpaket console tidak terlihat.
  const exportConversationReport = useCallback((convId: string) => {
    conversationExportReport(convId)
      .then((path) => {
        if (path) {
          toast.success("Conversation report exported", path);
        }
      })
      .catch((err: unknown) => {
        toast.error("Could not export conversation report", errorText(err));
      });
  }, []);

  // Perintah palette
  const paletteCommands = useMemo<Command[]>(() => {
    const cancelActiveTask = () => {
      const currentTasks = useTaskStore.getState().tasks;
      const active = Object.values(currentTasks).find(
        (t) => t.status === "running" || t.status === "queued",
      );
      if (active) void taskCancel(active.id).catch(() => undefined);
    };

    const actions: Command[] = [
      { id: "home", label: "Home / Command Center", section: "Actions", run: goHome },
      { id: "operations", label: "Operations workspace", section: "Actions", run: () => openOperations(null) },
      { id: "create-project", label: "Create project", section: "Actions", run: () => setCreateProjectOpen(true) },
      { id: "new-chat", label: "New chat", hint: modKeyLabel("N"), section: "Actions", run: newChat },
      {
        id: "new-private-chat",
        label: "New private session",
        hint: `${modKeyLabel("Shift+N")}`,
        section: "Actions",
        run: () => void newPrivateChat(),
      },
      { id: "focus-composer", label: "Focus composer prompt", hint: "Ctrl+I", section: "Actions", run: focusComposer },
      { id: "ws-1", label: "Workspace 1: Chat Solo", hint: "Ctrl+1", section: "Actions", run: () => selectWorkspace(1) },
      { id: "ws-2", label: "Workspace 2: Split View", hint: "Ctrl+2", section: "Actions", run: () => selectWorkspace(2) },
      { id: "ws-3", label: "Workspace 3: Tasks Solo", hint: "Ctrl+3", section: "Actions", run: () => selectWorkspace(3) },
      { id: "toggle-tile-focus", label: "Move focus between tiles", hint: "Ctrl+;", section: "Actions", run: () => switchTileFocus(undefined, true) },
      { id: "solo-tile", label: "Solo / restore focused tile", hint: "Ctrl+\\", section: "Actions", run: () => toggleSolo(focusedTile) },
      { id: "approval-inbox", label: "Security gate approvals inbox", hint: "Ctrl+G", section: "Actions", run: () => setApprovalsOpen(true) },
      { id: "toggle-tasks", label: "Toggle tasks panel", hint: "Ctrl+Shift+T", section: "Actions", run: toggleTasks },
      { id: "toggle-sidebar", label: "Toggle navigation sidebar", hint: "Ctrl+B", section: "Actions", run: toggleSidebar },
      { id: "open-settings", label: "Open settings", section: "Actions", run: () => openSettings() },
      { id: "shortcuts", label: "Keyboard shortcuts & cheatsheet", hint: "Ctrl+/", section: "Actions", run: () => setShortcutsOpen(true) },
      { id: "attack-matrix", label: "ATT&CK coverage matrix", hint: "Ctrl+Shift+A", section: "Actions", run: () => setAttackOpen(true) },
      {
        id: "export-report",
        label: "Export conversation report (HTML)",
        section: "Actions",
        run: () => {
          const convId = useChatStore.getState().activeConvId;
          if (!convId) return;
          const conv = conversations.find((c) => c.id === convId);
          if (conv?.ephemeral) {
            toast.error("Export unavailable", "Private sessions are discarded on close and cannot be exported.");
            return;
          }
          exportConversationReport(convId);
        },
      },
      { id: "cancel-task", label: "Cancel active task", hint: "Ctrl+Shift+C", section: "Actions", run: cancelActiveTask },
    ];

    const convCommands: Command[] = conversations
      .slice()
      .sort((a, b) => b.updatedAt - a.updatedAt)
      .slice(0, 20)
      .map((c) => ({
        id: `conv-${c.id}`,
        label: c.title || "Untitled chat",
        sublabel: c.id,
        section: "Conversations" as const,
        run: () => {
          switchTileFocus("chat");
          void openConversation(c.id);
        },
      }));

    const projectCommands: Command[] = projects.flatMap((ws) => [
      {
        id: `project-${ws.id}`,
        label: ws.name,
        sublabel: ws.path,
        hint: "Open workspace",
        section: "Projects" as const,
        run: () => openProjectWorkspace(ws),
      },
      {
        id: `project-new-chat-${ws.id}`,
        label: `New chat in ${ws.name}`,
        sublabel: ws.path,
        section: "Projects" as const,
        run: () => newChatInProject(ws.id),
      },
    ]);

    const taskCommands: Command[] = Object.values(tasks)
      .sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0))
      .slice(0, 30)
      .map((t) => {
        let sub = "";
        if (typeof t.params?.["command"] === "string") sub = t.params["command"];
        else if (Array.isArray(t.params?.["targets"]))
          sub = `${t.params["targets"].length} targets: ${t.params["targets"].slice(0, 3).join(", ")}`;
        else if (typeof t.params?.["targets"] === "string") sub = t.params["targets"];
        else if (typeof t.params?.["domain"] === "string") sub = t.params["domain"];
        else sub = t.id;

        return {
          id: `task-${t.id}`,
          label: toolDisplayName(t.tool),
          sublabel: sub,
          badge: statusLabel(t.status),
          badgeClass: statusPillClass(t.status),
          section: "Tasks" as const,
          run: () => {
            setDrawerTaskId(t.id);
          },
        };
      });

    return [...actions, ...convCommands, ...projectCommands, ...taskCommands];
  }, [
    conversations,
    exportConversationReport,
    focusComposer,
    focusedTile,
    goHome,
    newChat,
    newChatInProject,
    openOperations,
    newPrivateChat,
    openConversation,
    openProjectWorkspace,
    projects,
    selectWorkspace,
    setPendingWorkspace,
    switchTileFocus,
    tasks,
    toggleSidebar,
    toggleSolo,
    toggleTasks,
  ]);

  // Kirim ulang pesan user terakhir
  const resendLast = useCallback(async (text: string) => {
    const convId = await ensureConversationRef.current?.();
    if (!convId) return;
    // Sama seperti Continue: indikator giliran muncul seketika, bukan
    // menunggu token pertama dari provider. Retry creates a new Run linked
    // to the previous Run via backend trigger + parent_run_id.
    useChatStore.getState().beginTurn(convId);
    try {
      await chatRetry(convId, text, []);
    } catch (err) {
      useChatStore.getState().cancelPendingTurn();
      useChatStore.getState().setChatError(String(err));
    }
  }, []);

  const ensureConversationRef = useRef<(() => Promise<string | null>) | null>(null);
  const chatSendRef = useRef<((convId: string, text: string, ids: string[]) => Promise<void>) | null>(null);

  const ensureConversation = useCallback(async (): Promise<string | null> => {
    const active = useChatStore.getState().activeConvId;
    if (active) return active;
    try {
      const wsId = useChatStore.getState().pendingWorkspaceId ?? "";
      const conv = await conversationCreate(wsId);
      useChatStore.getState().setPendingWorkspace(null);
      // Percakapan baru pasti kosong: aktifkan secara lokal SEKETIKA agar
      // bubble user tidak menunggu dua round-trip DB lagi (list + detail).
      useChatStore.getState().setActive({
        id: conv.id,
        title: conv.title,
        createdAt: conv.createdAt,
        updatedAt: conv.updatedAt,
        workspaceId: conv.workspaceId,
        messages: [],
      });
      conversationList()
        .then(setConversations)
        .catch(() => undefined);
      return conv.id;
    } catch {
      return null;
    }
  }, [setConversations]);

  const recovered = useTaskStore((s) => s.recovered);
  const dismissRecovered = useTaskStore((s) => s.dismissRecovered);

  const activeConv = useMemo(() => {
    if (!activeConvId) return null;
    return conversations.find((c) => c.id === activeConvId) ?? null;
  }, [conversations, activeConvId]);

  const activeConvTitle = activeConv?.title || (activeConvId ? "Chat" : "Agent1337");
  const projectWorkspace = useMemo(
    () => (projectWorkspaceId ? projects.find((p) => p.id === projectWorkspaceId) ?? null : null),
    [projects, projectWorkspaceId],
  );
  const tileTitle = libraryOpen
    ? "Library"
    : operationsOpen
      ? "Operations"
      : projectWorkspace
        ? projectWorkspace.name
        : activeConvTitle;

  const isChatSolo = soloTile === "chat" || activeWorkspace === 1 || (!tasksOpen && activeWorkspace !== 3);
  const isTasksSolo = soloTile === "tasks" || activeWorkspace === 3;

  const conversationTileActions = (
    <>
      <button
        type="button"
        className="tile-action-btn"
        onClick={() => {
          if (!activeConvId || activeConv?.ephemeral) return;
          exportConversationReport(activeConvId);
        }}
        disabled={!activeConvId || !!activeConv?.ephemeral}
        title={
          activeConv?.ephemeral
            ? "Export is unavailable for private sessions (state is discarded on close)"
            : "Export conversation report (HTML)"
        }
        aria-label="Export conversation report"
      >
        <FileTextIcon size={14} />
      </button>
      <button
        type="button"
        className={`tile-action-btn ${tasksOpen ? "is-active" : ""}`}
        onClick={toggleTasks}
        title={tasksOpen ? "Hide tasks (Ctrl+Shift+T)" : "Show tasks (Ctrl+Shift+T)"}
        aria-label="Toggle tasks"
      >
        <PanelRightIcon size={14} />
      </button>
    </>
  );

  const chatTileActions =
    projectWorkspace || operationsOpen || libraryOpen ? undefined : conversationTileActions;

  const chatTileContent = libraryOpen ? (
    <LibraryWorkspace
      key={librarySession}
      projects={projects}
      initialTab={libraryInitialTab}
      onOpenRun={(runId) => {
        setLibraryOpen(false);
        openOperations(runId);
      }}
      onOpenProjects={openProjectsDestination}
      onOpenSettingsTab={(tab) => openSettings(tab)}
      onUseInConversation={referenceInConversation}
    />
  ) : operationsOpen ? (
    <OperationsWorkspace
      key={operationsSession}
      focusRunId={operationsFocusRunId}
      onFocusRun={setOperationsFocusRunId}
      onOpenTask={setDrawerTaskId}
      onOpenConversation={(id) => void handleOpenConversation(id)}
      onOpenProject={(projectId) => {
        const project = projects.find((p) => p.id === projectId);
        if (project) openProjectWorkspace(project);
      }}
      onOpenProjectTab={(projectId, tab) => openProjectDestination(projectId, tab)}
      onOpenWorkbench={(projectId, runId) => {
        const p = projects.find((x) => x.id === projectId);
        openWorkbenchProject(projectId, p?.name ?? projectId, {
          section: "output",
          origin: { kind: "run", label: `Run ${runId}`, runId },
        });
      }}
    />
  ) : projectWorkspace ? (
    <ProjectWorkspace
      key={`${projectWorkspace.id}:${projectDestination?.tab ?? "overview"}:${projectDestination?.findingId ?? ""}:${projectDestination?.assetId ?? projectDestination?.assetValue ?? ""}`}
      project={projectWorkspace}
      onBack={goHome}
      onOpenConversation={(id) => void handleOpenConversation(id)}
      onNewChatInProject={newChatInProject}
      onOpenTask={setDrawerTaskId}
      initialTab={projectDestination?.tab ?? "overview"}
      initialFindingId={projectDestination?.findingId ?? null}
      initialAssetFocus={
        projectDestination?.assetId || projectDestination?.assetValue
          ? { id: projectDestination.assetId, value: projectDestination.assetValue }
          : null
      }
      onOpenWorkbench={(req) => openWorkbenchProject(projectWorkspace.id, projectWorkspace.name, req)}
    />
  ) : (
    <>
      {recovered && recovered.length > 0 && (
        <div className="banner banner--warn" role="alert" style={{ margin: "var(--space-2)" }}>
          {recovered.length} task(s) interrupted by a previous crash — artifacts are kept.{" "}
          <button className="btn btn--ghost" onClick={dismissRecovered}>
            Dismiss
          </button>
        </div>
      )}
      <PlaybookStepper onOpenTask={setDrawerTaskId} />
      {activeConv?.ephemeral && (
        <div className="private-session-banner" role="status" aria-label="Private session active">
          <EyeOffIcon size={13} />
          <span>
            <strong>Private session</strong> — not saved; history, artifacts, traffic, and browser
            profile are discarded on close.
          </span>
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
            onClick={() => {
              setTasksOpen(true);
              switchTileFocus("tasks");
            }}
          >
            View tree ↗
          </button>
        </div>
      )}
      <ChatArea
        busy={false}
        onRetry={resendLast}
        onContinue={continueCappedTurn}
        showThinking={settings.showThinking}
        homeProjects={projects}
        onOpenProject={openProjectWorkspace}
        onCreateProject={() => setCreateProjectOpen(true)}
        onOpenSettings={() => openSettings()}
        onOpenConversation={(id) => void handleOpenConversation(id)}
        onOpenTask={setDrawerTaskId}
      />
      <Composer
        disabled={false}
        onEnsureConversation={ensureConversation}
        onOpenSettings={() => openSettings()}
      />
    </>
  );

  const tasksTileActions = (
    <button
      type="button"
      className="tile-action-btn"
      onClick={() => {
        setTasksOpen(false);
        if (activeWorkspace === 3) selectWorkspace(1);
      }}
      title="Close tasks tile"
      aria-label="Close tasks tile"
    >
      <XIcon size={13} />
    </button>
  );

  const chatTileBadge =
    !projectWorkspace && !operationsOpen && !libraryOpen && (activeConv?.ephemeral || chatStreaming) ? (
      <>
        {activeConv?.ephemeral && (
          <span className="pill pill--warn tile-private-badge" title="Private session — discarded on close">
            <EyeOffIcon size={10} /> private
          </span>
        )}
        {chatStreaming && (
          <span className="tile-live-badge">
            <span className="tile-live-dot" />
            LIVE
          </span>
        )}
      </>
    ) : undefined;

  const renderTiles = () => {
    if (isTasksSolo) {
      return (
        <Tile
          id="tasks"
          title="Tasks & Agents"
          badge={
            runningTasksCount + activeAgentsCount > 0 ? (
              <span className="pill pill--info mono">
                {runningTasksCount + activeAgentsCount} running
              </span>
            ) : undefined
          }
          focused={focusedTile === "tasks"}
          onFocus={() => switchTileFocus("tasks", false)}
          soloed={soloTile === "tasks"}
          onToggleSolo={() => toggleSolo("tasks")}
          actions={tasksTileActions}
        >
          <TaskSidebar embedded onOpenTask={setDrawerTaskId} onOpenProjectDestination={openProjectDestination} onOpenRun={openRunFromContext} />
        </Tile>
      );
    }

    if (isChatSolo) {
      return (
        <Tile
          id="chat"
          title={tileTitle}
          icon={<Agent1337Logo size={16} className="logo-mark" />}
          badge={chatTileBadge}
          focused={focusedTile === "chat"}
          onFocus={() => switchTileFocus("chat", false)}
          soloed={soloTile === "chat"}
          onToggleSolo={() => toggleSolo("chat")}
          actions={chatTileActions}
          className={chatStreaming ? "compositor-tile--streaming" : ""}
        >
          {chatTileContent}
        </Tile>
      );
    }

    // Split layout (Workspace 2 default) with react-resizable-panels
    const splitOrientation = isNarrow ? "vertical" : "horizontal";

    return (
      <Group
        key={splitOrientation}
        orientation={splitOrientation}
        className={`compositor-split-group ${
          isNarrow ? "compositor-split-group--vertical" : "compositor-split-group--horizontal"
        }`}
        defaultLayout={isNarrow ? { chat: 60, tasks: 40 } : { chat: 65, tasks: 35 }}
      >
        <Panel id="chat" minSize={isNarrow ? "30%" : "30%"} defaultSize={isNarrow ? "60%" : "65%"}>
          <Tile
            id="chat"
            title={tileTitle}
            icon={<Agent1337Logo size={16} className="logo-mark" />}
            badge={chatTileBadge}
            focused={focusedTile === "chat"}
            onFocus={() => switchTileFocus("chat", false)}
            soloed={false}
            onToggleSolo={() => toggleSolo("chat")}
            actions={chatTileActions}
            className={chatStreaming ? "compositor-tile--streaming" : ""}
          >
            {chatTileContent}
          </Tile>
        </Panel>
        <Separator className={`compositor-gutter ${isNarrow ? "compositor-gutter--vertical" : ""}`}>
          <div className="compositor-gutter-handle" />
        </Separator>
        <Panel id="tasks" minSize={isNarrow ? "25%" : "25%"} defaultSize={isNarrow ? "40%" : "35%"}>
          <Tile
            id="tasks"
            title="Tasks & Agents"
            badge={
              runningTasksCount + activeAgentsCount > 0 ? (
                <span className="pill pill--info mono">
                  {runningTasksCount + activeAgentsCount} running
                </span>
              ) : undefined
            }
            focused={focusedTile === "tasks"}
            onFocus={() => switchTileFocus("tasks", false)}
            soloed={false}
            onToggleSolo={() => toggleSolo("tasks")}
            actions={tasksTileActions}
          >
            <TaskSidebar embedded onOpenTask={setDrawerTaskId} onOpenProjectDestination={openProjectDestination} onOpenRun={openRunFromContext} />
          </Tile>
        </Panel>
      </Group>
    );
  };

  return (
    <div className="compositor-root" data-theme={settings.theme}>
      <div className="compositor-body">
        <NavigationRail
          onNewChat={newChat}
          drawerOpen={sidebarOpen}
          onToggleDrawer={() => setSidebarOpen((v) => !v)}
          tasksOpen={tasksOpen && !isChatSolo}
          onToggleTasks={toggleTasks}
          pendingApprovalsCount={pendingGates.length}
          onOpenApprovals={() => setApprovalsOpen(true)}
          runningTasksCount={runningTasksCount + activeAgentsCount}
          activeWorkspace={activeWorkspace}
          onSelectWorkspace={selectWorkspace}
          theme={settings.theme}
          onToggleTheme={() =>
            settings.setTheme(settings.theme === "dark" ? "light" : "dark")
          }
          onOpenShortcuts={() => setShortcutsOpen(true)}
          onOpenSettings={() => openSettings()}
          activeView={
            libraryOpen
              ? "library"
              : operationsOpen
                ? "operations"
                : projectWorkspace
                  ? "project"
                  : !activeConvId
                    ? "home"
                    : "workbench"
          }
          onOpenHome={goHome}
          onOpenProjects={openProjectsDestination}
          onOpenOperations={() => openOperations(null)}
          onOpenLibrary={() => openLibrary("tools")}
        />

        <Sidebar
          open={sidebarOpen}
          isClosing={sidebarClosing}
          pinned={effectiveSidebarPinned}
          width={sidebarWidth}
          onResizeWidth={handleResizeSidebarWidth}
          onTogglePin={toggleSidebarPin}
          onClose={toggleSidebar}
          onNewChat={newChat}
          onOpenTask={setDrawerTaskId}
          onCreateProject={() => setCreateProjectOpen(true)}
          onOpenProjectWorkspace={openProjectWorkspace}
          onOpenProjectDestination={openProjectDestination}
          onOpenConversation={(id) => void handleOpenConversation(id)}
          devPanel={
            <Suspense fallback={null}>
              <DevPanel onSubmitted={(taskId) => taskId && setDrawerTaskId(taskId)} />
            </Suspense>
          }
        />

        <main
          className={`compositor-canvas ${canvasSwitching ? "compositor-canvas--switching" : ""} ${
            workbench ? "compositor-canvas--workbench-open" : ""
          }`}
        >
          {renderTiles()}
          {workbench && (
            <WorkbenchPanel
              request={workbench}
              onClose={closeWorkbench}
              onOpenTask={(taskId) => setDrawerTaskId(taskId)}
              onOpenRun={(runId) => {
                workbenchReturnTask.current = null;
                setWorkbench(null);
                openOperations(runId);
              }}
              onOpenFinding={(findingId) => {
                const pid = workbench.projectId;
                workbenchReturnTask.current = null;
                setWorkbench(null);
                openProjectDestination(pid, "findings", findingId);
              }}
              onOpenProjectTab={(tab) => {
                const pid = workbench.projectId;
                workbenchReturnTask.current = null;
                setWorkbench(null);
                openProjectDestination(pid, tab);
              }}
            />
          )}
        </main>
      </div>

      <StatusBar
        activeWorkspace={activeWorkspace}
        onCycleWorkspace={cycleWorkspace}
        workspacePath={workspace?.path ?? null}
        workspaceDbSize={workspace?.dbSizeBytes}
        focusedTile={focusedTile}
        soloTile={soloTile}
        providerStatus={providerStatus}
        providerConfigured={providerConfigured}
        pendingApprovalsCount={pendingGates.length}
        onOpenApprovals={() => setApprovalsOpen(true)}
        runningTasksCount={runningTasksCount + activeAgentsCount}
        onToggleTasks={toggleTasks}
        onOpenPalette={() => setPaletteOpen(true)}
        autonomyMode={autonomyMode}
        bugHuntingStatus={bugHuntingStatus}
      />

      <WhichKeyBar visible={whichKeyVisible} />

      <ApprovalInboxModal
        open={approvalsOpen}
        onClose={() => setApprovalsOpen(false)}
        pendingTasks={pendingGates}
        onApprove={handleApprove}
        onDeny={handleDeny}
        onApproveAll={handleApproveAll}
        onDenyAll={handleDenyAll}
        onOpenDetails={(id) => {
          setApprovalsOpen(false);
          setDrawerTaskId(id);
        }}
      />

      {drawerTaskId && (
        <Suspense fallback={<div className="drawer-skeleton" aria-hidden="true" />}>
          <TaskDetailDrawer
            taskId={drawerTaskId}
            onClose={() => setDrawerTaskId(null)}
            onOpenRun={openRunFromContext}
            onOpenWorkbench={(taskId, artifactId) => void openWorkbenchForTask(taskId, artifactId)}
          />
        </Suspense>
      )}

      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        commands={paletteCommands}
      />

      <ContextMenu
        onOpenTask={setDrawerTaskId}
        onOpenPalette={() => setPaletteOpen(true)}
      />

      {/* Dirender hanya saat dibuka: lazy + conditional membuat chunk
          Settings (termasuk MCPPanel/PlaybooksPanel) tidak pernah diunduh
          untuk user yang tidak membuka Settings. */}
      {settingsOpen && (
        <Suspense fallback={null}>
          <SettingsPage
            open={settingsOpen}
            theme={settings.theme}
            nativeBypass={settings.nativeBypass}
            showThinking={settings.showThinking}
            smartAgent={settings.smartAgent}
            initialTab={settingsInitialTab}
            onClose={closeSettings}
            onToggleTheme={() =>
              settings.setTheme(settings.theme === "dark" ? "light" : "dark")
            }
            onToggleNativeBypass={() => settings.setNativeBypass(!settings.nativeBypass)}
            onToggleShowThinking={() => settings.setShowThinking(!settings.showThinking)}
            onToggleSmartAgent={() => settings.setSmartAgent(!settings.smartAgent)}
          />
        </Suspense>
      )}

      <ShortcutsModal open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} />

      {/* Sama seperti Settings: dirender kondisional supaya chunk-nya tidak
          pernah diunduh oleh user yang tidak membuka matriks. */}
      {attackOpen && (
        <Suspense fallback={null}>
          <AttackMatrix
            open={attackOpen}
            onClose={() => setAttackOpen(false)}
            tasks={convTasks}
            onOpenTask={setDrawerTaskId}
          />
        </Suspense>
      )}

      <CreateProjectModal
        open={createProjectOpen}
        onClose={() => setCreateProjectOpen(false)}
        onCreated={handleProjectCreated}
      />

      <ToastHost />
    </div>
  );
}
