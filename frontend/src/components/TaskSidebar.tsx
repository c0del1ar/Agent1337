import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ChevronRightIcon,
  CompassIcon,
  GlobeIcon,
  PlugIcon,
  RadioIcon,
  ShieldIcon,
  XIcon,
} from "./icons";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { AgentTree } from "./AgentTree";
import { EngagementTile } from "./EngagementTile";
import { SurfaceAssetsList } from "./SurfaceAssetsList";
import { statusLabel, toolDisplayName } from "./TaskCard";
import { ElapsedTimer } from "./ElapsedTimer";
import {
  findingsList,
  taskApprove,
  taskCancel,
  taskDeny,
  taskGet,
  type Finding,
  type TaskDTO,
} from "../lib/wails";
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

type TaskTone = "ok" | "info" | "warn" | "error" | "muted";

function taskStatusTone(status?: TaskDTO["status"] | string): TaskTone {
  switch (status) {
    case "completed":
      return "ok";
    case "running":
    case "queued":
      return "info";
    case "pending_confirmation":
    case "canceling":
    case "paused":
    case "completed_with_errors":
      return "warn";
    case "failed":
      return "error";
    default:
      return "muted";
  }
}

/** Compact one-line target/input summary for the execution row. */
function taskInputSummary(t: TaskDTO): string {
  const p = t.params ?? {};
  const text = (v: unknown): string => {
    if (typeof v === "string") return v.trim();
    if (typeof v === "number") return String(v);
    if (Array.isArray(v)) {
      const items = v
        .filter((x): x is string | number => typeof x === "string" || typeof x === "number")
        .map(String);
      if (items.length === 0) return "";
      return items.length <= 2 ? items.join(", ") : `${items[0]} +${items.length - 1} more`;
    }
    return "";
  };
  for (const key of [
    "target",
    "url",
    "domain",
    "host",
    "asset",
    "command",
    "objective",
    "path",
    "query",
    "name",
    "targets",
  ]) {
    const value = text(p[key]);
    if (!value) continue;
    const extras: string[] = [];
    if (key !== "ports" && (typeof p["ports"] === "string" || typeof p["ports"] === "number")) {
      extras.push(`ports ${String(p["ports"])}`);
    }
    if (key !== "method" && typeof p["method"] === "string") extras.push(p["method"]);
    return extras.length > 0 ? `${value} (${extras.join(", ")})` : value;
  }
  return "";
}

function taskDisplayStatus(t: TaskDTO): string {
  if (t.status === "pending_confirmation" && t.gateDecision === "approved") return "Approved";
  if (t.status === "pending_confirmation" && t.gateDecision === "denied") return "Denied";
  return statusLabel(t.status);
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
  const [gateBusy, setGateBusy] = useState<{ taskId: string; decision: "approved" | "denied" } | null>(null);
  const [gateError, setGateError] = useState<{
    taskId: string;
    decision: "approved" | "denied";
    message: string;
  } | null>(null);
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

  const decideGate = useCallback(
    async (task: TaskDTO, decision: "approved" | "denied") => {
      if (gateBusy) return;
      const prevTask = useTaskStore.getState().tasks[task.id];
      setGateBusy({ taskId: task.id, decision });
      setGateError(null);
      useTaskStore.getState().applyGateDecision({
        taskId: task.id,
        decision,
        reason: decision === "denied" ? "denied_by_user" : undefined,
      });
      try {
        if (decision === "approved") {
          await taskApprove(task.id);
        } else {
          await taskDeny(task.id, "denied_by_user");
        }
      } catch (err) {
        if (prevTask) {
          useTaskStore.getState().applyCreated(prevTask);
        } else {
          const fresh = await taskGet(task.id).catch(() => null);
          if (fresh) useTaskStore.getState().applyCreated(fresh);
        }
        const detail = String(err).replace(/^Error:\s*/, "");
        setGateError({
          taskId: task.id,
          decision,
          message: `Could not ${decision === "approved" ? "approve" : "deny"} ${toolDisplayName(task.tool)} — ${detail || "the backend did not respond"}.`,
        });
      } finally {
        setGateBusy(null);
      }
    },
    [gateBusy],
  );

  const body = (
    <div className="task-sidebar-body pp-task-panel" style={embedded ? { height: "100%" } : undefined}>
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
                      <span className={`pp-task-status pp-task-status--${f.severity === "critical" || f.severity === "high" ? "warn" : "muted"}`}>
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
              <div className="workspace-context-card pp-context-block" aria-label="Active workspace posture">
                <span className="workspace-context-title">Workspace Context</span>
                <div className="workspace-context-row">
                  <span className="pp-context-label">Scope Policy</span>
                  {bugHunting.guardActive ? (
                    <span className="pp-context-value pp-context-value--ok">
                      <span className="pp-status-node pp-status-node--ok" aria-hidden="true" />
                      Enforced
                    </span>
                  ) : bugHunting.enabled ? (
                    <span className="pp-context-value pp-context-value--warn">
                      <span className="pp-status-node pp-status-node--warn" aria-hidden="true" />
                      Needs scope
                    </span>
                  ) : (
                    <span className="pp-context-value pp-context-value--muted">
                      <span className="pp-status-node pp-status-node--muted" aria-hidden="true" />
                      Neutral
                    </span>
                  )}
                </div>
                <div className="workspace-context-row">
                  <span className="pp-context-label">Model provider</span>
                  <span className="workspace-context-val">{providerView.label}</span>
                </div>
                <div className="workspace-context-row">
                  <span className="pp-context-label">Local Ledger</span>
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
                        className="task-sidebar-quick-btn pp-quick-launch"
                        onClick={() => {
                          useChatStore.getState().setComposerText(q.prompt);
                          const input =
                            document.getElementById("chat-composer-input") ??
                            document.querySelector<HTMLTextAreaElement>(".composer-input");
                          input?.focus();
                        }}
                        title={`Insert "${q.title}" prompt`}
                      >
                        <Icon size={13} className="accent-icon pp-quick-icon" />
                        <span className="pp-quick-label">{q.title}</span>
                        <ChevronRightIcon size={12} className="pp-quick-chevron" aria-hidden="true" />
                      </button>
                    );
                  })}
                </div>
              </div>
            </div>
          ) : (
            <>
              <div className="pp-task-list-head">
                <span className="section-label">Execution tasks</span>
                <span className="pp-task-list-count mono">{chatTasks.length}</span>
              </div>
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
                  const summary = taskInputSummary(t);
                  const pendingGate = t.status === "pending_confirmation" && !t.gateDecision;
                  const tone = taskStatusTone(t.status);
                  const busyDecision = gateBusy?.taskId === t.id ? gateBusy.decision : null;
                  const rowError = gateError?.taskId === t.id ? gateError : null;

                  if (pendingGate) {
                    return (
                      <li key={t.id} className="task-sidebar-item">
                        <div
                          className={`task-sidebar-card pp-task-row pp-task-row--gate ${
                            isSelected ? "is-keyboard-cursor" : ""
                          }`}
                          onClick={() => {
                            setSelectedIndex(idx);
                            onOpenTask(t.id);
                          }}
                          onMouseEnter={() => setSelectedIndex(idx)}
                          role="option"
                          aria-selected={isSelected}
                          tabIndex={isSelected ? 0 : -1}
                          aria-label={`Approval required for ${toolDisplayName(t.tool)}`}
                        >
                          <div className="pp-task-gate-head">
                            <span className="pp-status-node pp-status-node--warn" aria-hidden="true" />
                            <span className="task-sidebar-tool-name">{toolDisplayName(t.tool)}</span>
                            <span className="pp-task-gate-level mono">{t.gateLevel || "high"} risk</span>
                            <span className="pp-task-status pp-task-status--warn">Needs approval</span>
                          </div>
                          {(t.gateSubject || summary) && (
                            <div className="pp-task-gate-subject mono" title={t.gateSubject || summary}>
                              {t.gateSubject || summary}
                            </div>
                          )}
                          <div className="pp-task-gate-reason">
                            {t.gateReason || "This tool needs your approval before it can run."}
                          </div>
                          <div className="pp-task-gate-consequence">
                            Allow runs {toolDisplayName(t.tool)}; Deny cancels it. Nothing has run yet —
                            the agent resumes automatically after your decision.
                          </div>
                          {rowError && (
                            <div className="pp-task-gate-error" role="alert">
                              <span>{rowError.message}</span>
                              <button
                                type="button"
                                className="pp-task-gate-retry"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  void decideGate(t, rowError.decision);
                                }}
                              >
                                Retry
                              </button>
                            </div>
                          )}
                          <div className="pp-task-gate-actions">
                            <button
                              type="button"
                              className="btn btn--primary pp-task-gate-btn"
                              disabled={gateBusy !== null}
                              onClick={(e) => {
                                e.stopPropagation();
                                void decideGate(t, "approved");
                              }}
                            >
                              {busyDecision === "approved" ? "Approving…" : "Allow"}
                            </button>
                            <button
                              type="button"
                              className="btn btn--danger pp-task-gate-btn"
                              disabled={gateBusy !== null}
                              onClick={(e) => {
                                e.stopPropagation();
                                void decideGate(t, "denied");
                              }}
                            >
                              {busyDecision === "denied" ? "Denying…" : "Deny"}
                            </button>
                            <span className="pp-task-gate-spacer" />
                            <button
                              type="button"
                              className="pp-task-details-btn"
                              onClick={(e) => {
                                e.stopPropagation();
                                onOpenTask(t.id);
                              }}
                            >
                              Details ↗
                            </button>
                          </div>
                        </div>
                      </li>
                    );
                  }

                  return (
                    <li key={t.id} className="task-sidebar-item">
                      <div
                        className={`task-sidebar-card pp-task-row ${
                          isSelected ? "is-keyboard-cursor" : ""
                        }`}
                        onClick={() => {
                          setSelectedIndex(idx);
                          onOpenTask(t.id);
                        }}
                        onMouseEnter={() => setSelectedIndex(idx)}
                        role="option"
                        aria-selected={isSelected}
                        tabIndex={isSelected ? 0 : -1}
                      >
                        <div className="pp-task-row-main">
                          <span
                            className={`pp-status-node pp-status-node--${tone}`}
                            aria-hidden="true"
                          />
                          <span className="task-sidebar-tool-name">{toolDisplayName(t.tool)}</span>
                          {summary && (
                            <span className="pp-task-row-summary mono" title={summary}>
                              {summary}
                            </span>
                          )}
                        </div>
                        <div className="pp-task-row-meta">
                          <span className={`pp-task-status pp-task-status--${tone}`}>
                            {taskDisplayStatus(t)}
                          </span>
                          {progress && (
                            <span className="task-sidebar-metric mono">{progress}</span>
                          )}
                          <ElapsedTimer
                            startedAt={t.startedAt}
                            finishedAt={t.finishedAt}
                            createdAt={t.createdAt}
                            active={isRunning}
                            compact
                            className="pp-task-duration"
                          />
                          <span className="task-sidebar-id mono">{t.id.slice(0, 8)}…</span>
                          <span className="pp-task-meta-spacer" />
                          {isRunning && (
                            <button
                              type="button"
                              className="pp-task-cancel-btn"
                              onClick={(e) => {
                                e.stopPropagation();
                                taskCancel(t.id).catch(() => undefined);
                              }}
                              title="Cancel this task (or press 'c')"
                            >
                              Cancel
                            </button>
                          )}
                          <button
                            type="button"
                            className="pp-task-details-btn"
                            onClick={(e) => {
                              e.stopPropagation();
                              onOpenTask(t.id);
                            }}
                            title="Open task details"
                            aria-label={`Open ${toolDisplayName(t.tool)} details`}
                          >
                            Details ↗
                          </button>
                        </div>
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
