import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { CompassIcon, GlobeIcon, PlugIcon, RadioIcon, ShieldIcon, XIcon } from "./icons";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { AgentTree } from "./AgentTree";
import { EngagementTile } from "./EngagementTile";
import { SurfaceAssetsList } from "./SurfaceAssetsList";
import { statusLabel, statusPillClass, toolDisplayName, trafficDotClass, TaskTrafficLights } from "./TaskCard";
import { findingsList, taskCancel, type Finding, type TaskDTO } from "../lib/wails";
import { useBugHuntingStatus } from "../lib/bugHuntingStatus";
import { providerStatusView } from "../lib/providerStatus";

export interface TaskSidebarProps {
  onClose?: () => void;
  onOpenTask: (id: string) => void;
  embedded?: boolean;
  /** Contextual shortcut into the full Project Workspace destination. */
  onOpenProjectDestination?: (
    projectId: string,
    tab: "assets" | "findings",
    findingId?: string,
  ) => void;
  onOpenRun?: (runId: string) => void;
}

const QUICK_SCANS = [
  {
    icon: RadioIcon,
    title: "Discover Hosts",
    prompt: "Discover live hosts in the 127.0.0.1/32 subnet using TCP ping",
  },
  {
    icon: PlugIcon,
    title: "Port Scan",
    prompt: "Check open TCP ports on my targets",
  },
  {
    icon: GlobeIcon,
    title: "Workspace Scope",
    prompt: "Show me the workspace info and the active scan scope",
  },
  {
    icon: CompassIcon,
    title: "Subdomain Enum",
    prompt: "Enumerate subdomains for a domain",
  },
];

function taskProgressText(t: TaskDTO): string {
  const running = t.status === "running" || t.status === "queued";
  if (running && t.total && t.total > 0) {
    return `${t.done ?? 0}/${t.total}`;
  }
  if (t.counters) {
    for (const key of ["open", "live", "found", "pages", "errors"]) {
      if (t.counters[key] !== undefined && t.counters[key] > 0) {
        return `${t.counters[key]} ${key}`;
      }
    }
  }
  if (t.status === "completed_with_errors") {
    const errCount = t.counters?.["errors"] ?? t.counters?.["error"];
    if (errCount && errCount > 0) return `${errCount} errs`;
  }
  return "";
}

export function TaskSidebar({
  onClose,
  onOpenTask,
  embedded = false,
  onOpenProjectDestination,
  onOpenRun,
}: TaskSidebarProps) {
  const activeConvId = useChatStore((s) => s.activeConvId);
  const conversations = useChatStore((s) => s.conversations);
  const workspaceId = useMemo(
    () => (activeConvId ? conversations.find((c) => c.id === activeConvId)?.workspaceId ?? "" : ""),
    [activeConvId, conversations],
  );
  const bugHunting = useBugHuntingStatus(workspaceId);
  const providerStatus = useChatStore((s) => s.providerStatus);
  const providerConfigured = useChatStore((s) => s.providerConfigured);
  const providerView = providerStatusView(providerStatus, providerConfigured);
  const taskOrder = useTaskStore((s) => s.order);
  const tasks = useTaskStore((s) => s.tasks);

  const [selectedIndex, setSelectedIndex] = useState<number>(0);
  const [activeTab, setActiveTab] = useState<"tasks" | "surface" | "findings">("tasks");
  const [panelFindings, setPanelFindings] = useState<Finding[] | null>(null);
  const [panelFindingsError, setPanelFindingsError] = useState(false);
  const listRef = useRef<HTMLUListElement>(null);

  useEffect(() => {
    let alive = true;
    if (activeTab !== "findings" || !workspaceId) {
      setPanelFindings(null);
      setPanelFindingsError(false);
      return;
    }
    setPanelFindingsError(false);
    findingsList(workspaceId)
      .then((list) => {
        if (alive) setPanelFindings(list);
      })
      .catch(() => {
        if (alive) {
          setPanelFindings([]);
          setPanelFindingsError(true);
        }
      });
    return () => {
      alive = false;
    };
  }, [activeTab, workspaceId]);

  // Strictly display only tasks belonging to the current conversation
  const chatTasks = useMemo(() => {
    if (!activeConvId) return [];
    return taskOrder
      .map((id) => tasks[id])
      .filter((t) => t && t.conversationId === activeConvId);
  }, [tasks, taskOrder, activeConvId]);

  const runningCount = useMemo(() => {
    return chatTasks.filter((t) => t.status === "running" || t.status === "queued").length;
  }, [chatTasks]);

  // Keep selection clamped within bounds
  useEffect(() => {
    if (chatTasks.length === 0) {
      setSelectedIndex(0);
    } else if (selectedIndex >= chatTasks.length) {
      setSelectedIndex(chatTasks.length - 1);
    }
  }, [chatTasks.length, selectedIndex]);

  // Keep active item in view
  useEffect(() => {
    if (selectedIndex >= 0 && selectedIndex < chatTasks.length) {
      const el = listRef.current?.children[selectedIndex] as HTMLElement | undefined;
      if (typeof el?.scrollIntoView === "function") {
        el.scrollIntoView({ block: "nearest" });
      }
    }
  }, [selectedIndex, chatTasks.length]);

  const handleListKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
      if (chatTasks.length === 0) return;

      if (e.key === "ArrowDown") {
        e.preventDefault();
        setSelectedIndex((i) => Math.min(i + 1, chatTasks.length - 1));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setSelectedIndex((i) => Math.max(i - 1, 0));
      } else if (e.key === "Home") {
        e.preventDefault();
        setSelectedIndex(0);
      } else if (e.key === "End") {
        e.preventDefault();
        setSelectedIndex(chatTasks.length - 1);
      } else if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        const sel = chatTasks[selectedIndex];
        if (sel) onOpenTask(sel.id);
      } else if (e.key.toLowerCase() === "c") {
        const sel = chatTasks[selectedIndex];
        if (sel && (sel.status === "running" || sel.status === "queued")) {
          e.preventDefault();
          taskCancel(sel.id).catch(() => undefined);
        }
      }
    },
    [chatTasks, onOpenTask, selectedIndex]
  );

  const body = (
    <div className="task-sidebar-body" style={embedded ? { height: "100%", padding: "var(--space-3)" } : undefined}>
      {chatTasks.length > 0 && (
        <div className="task-sidebar-tabs" role="tablist" aria-label="Investigation panels">
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "tasks"}
            className={`task-sidebar-tab ${activeTab === "tasks" ? "is-active" : ""}`}
            onClick={() => setActiveTab("tasks")}
          >
            Tasks <span className="task-sidebar-tab-count mono">{chatTasks.length}</span>
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "surface"}
            className={`task-sidebar-tab ${activeTab === "surface" ? "is-active" : ""}`}
            onClick={() => setActiveTab("surface")}
          >
            Surface
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "findings"}
            className={`task-sidebar-tab ${activeTab === "findings" ? "is-active" : ""}`}
            onClick={() => setActiveTab("findings")}
          >
            Findings
          </button>
        </div>
      )}

      {activeTab === "surface" && chatTasks.length > 0 ? (
        <div className="task-sidebar-surface-panel">
          <EngagementTile conversationId={activeConvId} />
          <SurfaceAssetsList />
          {workspaceId && onOpenProjectDestination && (
            <button
              type="button"
              className="btn btn--ghost btn--sm task-sidebar-project-link"
              onClick={() => onOpenProjectDestination(workspaceId, "assets")}
            >
              Open Assets in Project Workspace
            </button>
          )}
        </div>
      ) : activeTab === "findings" && chatTasks.length > 0 ? (
        <div className="task-sidebar-findings-panel">
          <EngagementTile conversationId={activeConvId} />
          <div className="task-sidebar-findings-preview">
            <div className="surface-assets-head">
              <span className="surface-assets-title">Findings</span>
              <span className="mono surface-assets-count">{panelFindings?.length ?? 0}</span>
            </div>
            {panelFindings === null && <p className="surface-assets-empty">Loading findings…</p>}
            {panelFindingsError && (
              <p className="surface-assets-empty">Findings unavailable — open the Project Workspace to retry.</p>
            )}
            {panelFindings !== null && !panelFindingsError && panelFindings.length === 0 && (
              <p className="surface-assets-empty">No findings for this project yet.</p>
            )}
            {panelFindings !== null && panelFindings.length > 0 && (
              <ul className="task-sidebar-finding-preview-list">
                {panelFindings.slice(0, 4).map((f) => (
                  <li key={f.id}>
                    <button
                      type="button"
                      className="task-sidebar-finding-preview-row"
                      onClick={() =>
                        workspaceId &&
                        onOpenProjectDestination?.(workspaceId, "findings", f.id)
                      }
                    >
                      <span className={`pill ${f.severity === "critical" || f.severity === "high" ? "pill--warn" : "pill--muted"}`}>
                        {f.severity}
                      </span>
                      <span className="task-sidebar-finding-preview-title">{f.title}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
            {workspaceId && onOpenProjectDestination && (
              <button
                type="button"
                className="btn btn--ghost btn--sm task-sidebar-project-link"
                onClick={() => onOpenProjectDestination(workspaceId, "findings")}
              >
                Open Findings in Project Workspace
              </button>
            )}
          </div>
        </div>
      ) : (
        <>
          <EngagementTile conversationId={activeConvId} />
          <AgentTree onOpenRun={onOpenRun} />

          {chatTasks.length === 0 ? (
            <div className="task-sidebar-empty">
              <div className="workspace-context-card" aria-label="Active workspace posture">
                <span className="workspace-context-title">Workspace Context</span>
                <div className="workspace-context-row">
                  <span className="text-secondary">Scope Policy</span>
                  {bugHunting.guardActive ? (
                    <span className="pill pill--success mono" style={{ fontSize: "10px" }}>
                      Enforced
                    </span>
                  ) : bugHunting.enabled ? (
                    <span className="pill pill--warn mono" style={{ fontSize: "10px" }}>
                      Needs scope
                    </span>
                  ) : (
                    <span className="pill pill--muted mono" style={{ fontSize: "10px" }}>
                      Neutral
                    </span>
                  )}
                </div>
                <div className="workspace-context-row">
                  <span className="text-secondary">Gateway</span>
                  <span className="workspace-context-val">{providerView.label}</span>
                </div>
                <div className="workspace-context-row">
                  <span className="text-secondary">Local Ledger</span>
                  <span className="workspace-context-val">SQLite Ready</span>
                </div>
              </div>

              <div className="task-sidebar-quick-actions">
                <span className="task-sidebar-quick-title">Quick Scans</span>
                <div className="task-sidebar-quick-grid">
                  {QUICK_SCANS.map((q) => {
                    const Icon = q.icon;
                    return (
                      <button
                        key={q.title}
                        type="button"
                        className="task-sidebar-quick-btn"
                        onClick={() => {
                          useChatStore.getState().setComposerText(q.prompt);
                          const input =
                            document.getElementById("chat-composer-input") ??
                            document.querySelector<HTMLTextAreaElement>(".composer-input");
                          input?.focus();
                        }}
                        title={`Insert "${q.title}" prompt`}
                      >
                        <Icon size={13} className="accent-icon" />
                        <span>{q.title}</span>
                      </button>
                    );
                  })}
                </div>
              </div>
            </div>
          ) : (
        <>
          <ul
            id="tasks-tile-list"
            className="task-sidebar-list"
            ref={listRef}
            tabIndex={0}
            onKeyDown={handleListKeyDown}
            role="listbox"
            aria-label="Tasks list"
          >
            {chatTasks.map((t, idx) => {
              const progress = taskProgressText(t);
              const isRunning = t.status === "running" || t.status === "queued";
              const isSelected = idx === selectedIndex;

              return (
                <li key={t.id} className="task-sidebar-item">
                  <div
                    className={`task-sidebar-card mini-window-card ${isSelected ? "is-keyboard-cursor" : ""}`}
                    onClick={() => {
                      setSelectedIndex(idx);
                      onOpenTask(t.id);
                    }}
                    onMouseEnter={() => setSelectedIndex(idx)}
                    role="option"
                    aria-selected={isSelected}
                    tabIndex={isSelected ? 0 : -1}
                  >
                    <div className="task-sidebar-card-top" style={{ alignItems: "center" }}>
                      <TaskTrafficLights status={t.status} />
                      <span className="task-sidebar-tool-name">{toolDisplayName(t.tool)}</span>
                      <span className={statusPillClass(t.status)}>
                        {statusLabel(t.status)}
                      </span>
                    </div>

                    <div className="task-sidebar-card-meta">
                      {progress && (
                        <span className="task-sidebar-metric mono">{progress}</span>
                      )}
                      <span className="task-sidebar-id mono">{t.id.slice(0, 8)}…</span>
                    </div>

                    {isRunning && (
                      <div className="task-sidebar-card-actions">
                        <button
                          type="button"
                          className="btn btn--danger zcode-btn-sm"
                          onClick={(e) => {
                            e.stopPropagation();
                            taskCancel(t.id).catch(() => undefined);
                          }}
                          title="Cancel this task (or press 'c')"
                        >
                          Cancel
                        </button>
                      </div>
                    )}
                  </div>
                </li>
              );
            })}
          </ul>
          <div className="task-sidebar-keys-hint" aria-hidden="true">
            <span><kbd className="mono">↑</kbd><kbd className="mono">↓</kbd> navigate</span>
            <span><kbd className="mono">Enter</kbd> details</span>
            <span><kbd className="mono">c</kbd> cancel</span>
          </div>
        </>
      )}
        </>
      )}
    </div>
  );

  if (embedded) {
    return body;
  }

  return (
    <aside className="task-sidebar" aria-label="Conversation tasks activity">
      <div className="task-sidebar-head">
        <div className="task-sidebar-title-row">
          <div className="task-sidebar-title">
            <span>Tasks</span>
            {runningCount > 0 && (
              <span className="pill pill--info task-running-pill mono">
                {runningCount} running
              </span>
            )}
          </div>
          {onClose && (
            <button
              type="button"
              className="icon-btn task-sidebar-close"
              onClick={onClose}
              title="Close tasks panel"
              aria-label="Close tasks panel"
            >
              <XIcon size={16} />
            </button>
          )}
        </div>
      </div>
      {body}
    </aside>
  );
}
