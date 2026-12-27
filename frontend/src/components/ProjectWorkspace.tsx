import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { errorText, toast } from "../stores/toastStore";
import {
  authorizedScopeStatus,
  onEvent,
  projectCompareReports,
  projectExportReport,
  projectExportStix,
  projectReportOpen,
  projectReports,
  scopeEvaluate,
  type AuthorizedScopeStatus,
  type ReportComparison,
  type ReportListItem,
  type ScopeEvaluateResult,
  type WorkspaceEntry,
} from "../lib/wails";
import {
  BUG_HUNTING_CHANGED_EVENT,
} from "../lib/bugHuntingStatus";
import { PROJECT_REPORTS_CHANGED_EVENT } from "../lib/projectEvents";
import {
  scopeStatusView,
  scopeTargetView,
} from "../lib/scopeStatus";
import { statusLabel, statusPillClass, toolDisplayName } from "./TaskCard";
import { ProjectAssetsPanel, type AssetFocus } from "./ProjectAssetsPanel";
import { ProjectFindingsPanel } from "./ProjectFindingsPanel";
import { RunsPanel } from "./RunsPanel";
import type { WorkbenchOrigin } from "./WorkbenchPanel";
import {
  AlertTriangleIcon,
  ArrowLeftIcon,
  ChevronRightIcon,
  DownloadIcon,
  FileTextIcon,
  FolderIcon,
  PlusIcon,
  ShareIcon,
  ShieldIcon,
} from "./icons";

const ScopePanel = lazy(() =>
  import("./ScopePanel").then((m) => ({ default: m.ScopePanel })),
);
const ReportCompareModal = lazy(() =>
  import("./ReportCompareModal").then((m) => ({ default: m.ReportCompareModal })),
);

export type ProjectWorkspaceTab = "overview" | "chats" | "runs" | "assets" | "findings" | "reports";

export interface ProjectWorkspaceProps {
  project: WorkspaceEntry;
  onBack: () => void;
  onOpenConversation: (id: string) => void;
  onNewChatInProject: (projectId: string) => void;
  onOpenTask?: (taskId: string) => void;
  initialTab?: ProjectWorkspaceTab;
  initialFindingId?: string | null;
  initialAssetFocus?: AssetFocus | null;
  onOpenWorkbench?: (req: {
    section: "files" | "output" | "artifacts";
    origin: WorkbenchOrigin;
  }) => void;
}

function fmtDate(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString(undefined, {
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

/**
 * Project workspace: Overview, Chats, Runs, Assets, Findings, and Reports
 * all read real project-scoped backend data. Runs reuses the shared
 * Operations inventory/detail component.
 */
export function ProjectWorkspace({
  project,
  onBack,
  onOpenConversation,
  onNewChatInProject,
  onOpenTask,
  initialTab,
  initialFindingId,
  initialAssetFocus,
  onOpenWorkbench,
}: ProjectWorkspaceProps) {
  const [tab, setTab] = useState<ProjectWorkspaceTab>(initialTab ?? "overview");
  const [findingFocus, setFindingFocus] = useState<string | null>(initialFindingId ?? null);
  const [assetFocus, setAssetFocus] = useState<AssetFocus | null>(initialAssetFocus ?? null);
  const conversations = useChatStore((s) => s.conversations);
  const tasks = useTaskStore((s) => s.tasks);

  const [scope, setScope] = useState<AuthorizedScopeStatus | null>(null);
  const [scopeLoading, setScopeLoading] = useState(true);
  const [scopeError, setScopeError] = useState("");
  const [scopePanelOpen, setScopePanelOpen] = useState(false);

  const [target, setTarget] = useState("");
  const [targetResult, setTargetResult] = useState<ScopeEvaluateResult | null>(null);
  const [targetError, setTargetError] = useState("");
  const [checkingTarget, setCheckingTarget] = useState(false);

  const [reports, setReports] = useState<ReportListItem[] | null>(null);
  const [reportsLoading, setReportsLoading] = useState(false);
  const [reportsError, setReportsError] = useState("");
  const [exporting, setExporting] = useState(false);
  const [exportingStix, setExportingStix] = useState(false);
  const [selectedReports, setSelectedReports] = useState<string[]>([]);
  const [compareOpen, setCompareOpen] = useState(false);
  const [comparison, setComparison] = useState<ReportComparison | null>(null);
  const [compareLoading, setCompareLoading] = useState(false);
  const [compareError, setCompareError] = useState("");

  // Request guards: switching projects must never let an old project's
  // async response populate the newly selected project's scope/reports.
  const projectIdRef = useRef(project.id);
  projectIdRef.current = project.id;
  const scopeReqRef = useRef(0);
  const reportReqRef = useRef(0);
  const targetReqRef = useRef(0);
  const compareReqRef = useRef(0);
  const exportReqRef = useRef(0);
  const exportStixReqRef = useRef(0);
  useEffect(() => {
    return () => {
      // Invalidate any in-flight responses if this component unmounts.
      projectIdRef.current = "";
      scopeReqRef.current++;
      reportReqRef.current++;
      targetReqRef.current++;
      compareReqRef.current++;
      exportReqRef.current++;
      exportStixReqRef.current++;
    };
  }, []);

  const loadReports = useCallback(async () => {
    const pid = project.id;
    const req = ++reportReqRef.current;
    setReportsLoading(true);
    setReportsError("");
    try {
      const list = await projectReports(pid);
      if (projectIdRef.current !== pid || reportReqRef.current !== req) return;
      setReports(list);
    } catch (err) {
      if (projectIdRef.current !== pid || reportReqRef.current !== req) return;
      setReports(null);
      setReportsError(errorText(err));
    } finally {
      if (projectIdRef.current === pid && reportReqRef.current === req) {
        setReportsLoading(false);
      }
    }
  }, [project.id]);

  const refreshScope = useCallback(() => {
    const pid = project.id;
    const req = ++scopeReqRef.current;
    setScopeLoading(true);
    setScopeError("");
    authorizedScopeStatus(pid)
      .then((next) => {
        if (projectIdRef.current !== pid || scopeReqRef.current !== req) return;
        setScope(next);
      })
      .catch((err) => {
        if (projectIdRef.current !== pid || scopeReqRef.current !== req) return;
        setScope(null);
        setScopeError(errorText(err));
      })
      .finally(() => {
        if (projectIdRef.current === pid && scopeReqRef.current === req) {
          setScopeLoading(false);
        }
      });
  }, [project.id]);

  useEffect(() => {
    // Invalidate all in-flight work from the previous project before
    // starting loads for the newly selected project.
    scopeReqRef.current++;
    reportReqRef.current++;
    targetReqRef.current++;
    compareReqRef.current++;
    exportReqRef.current++;
    exportStixReqRef.current++;
    setTab(initialTab ?? "overview");
    setFindingFocus(initialFindingId ?? null);
    setAssetFocus(initialAssetFocus ?? null);
    setScope(null);
    setScopeLoading(true);
    setScopeError("");
    setScopePanelOpen(false);
    setTarget("");
    setTargetResult(null);
    setTargetError("");
    setCheckingTarget(false);
    setReports(null);
    setReportsError("");
    setReportsLoading(false);
    setExporting(false);
    setExportingStix(false);
    setSelectedReports([]);
    setCompareOpen(false);
    setComparison(null);
    setCompareLoading(false);
    setCompareError("");
    refreshScope();
    void loadReports();
  }, [project.id, refreshScope, loadReports]);

  useEffect(() => {
    const onReportsChanged = (e: Event) => {
      const pid = (e as CustomEvent<{ projectId?: string }>).detail?.projectId;
      if (!pid || pid === project.id) void loadReports();
    };
    window.addEventListener(PROJECT_REPORTS_CHANGED_EVENT, onReportsChanged);
    return () => window.removeEventListener(PROJECT_REPORTS_CHANGED_EVENT, onReportsChanged);
  }, [project.id, loadReports]);

  useEffect(() => {
    const onChange = () => {
      targetReqRef.current++;
      setCheckingTarget(false);
      setTargetError("");
      refreshScope();
      setTargetResult(null);
    };
    window.addEventListener(BUG_HUNTING_CHANGED_EVENT, onChange);
    const offDelta = onEvent("programs:delta", onChange);
    return () => {
      window.removeEventListener(BUG_HUNTING_CHANGED_EVENT, onChange);
      offDelta();
    };
  }, [refreshScope]);

  const projectConvs = useMemo(
    () =>
      conversations
        .filter((c) => c.workspaceId === project.id)
        .slice()
        .sort((a, b) => b.updatedAt - a.updatedAt),
    [conversations, project.id],
  );
  const convIds = useMemo(() => new Set(projectConvs.map((c) => c.id)), [projectConvs]);
  const projectTasks = useMemo(
    () =>
      Object.values(tasks)
        .filter((t) =>
          t.projectId
            ? t.projectId === project.id
            : Boolean(t.conversationId && convIds.has(t.conversationId)),
        )
        .slice()
        .sort((a, b) => (b.createdAt ?? 0) - (a.createdAt ?? 0)),
    [tasks, convIds, project.id],
  );
  const activeTasks = projectTasks.filter((t) =>
    ["running", "queued", "pending_confirmation", "canceling", "paused"].includes(t.status),
  );
  const completedCount = projectTasks.filter(
    (t) => t.status === "completed" || t.status === "completed_with_errors",
  ).length;
  const recentTasks = projectTasks.slice(0, 4);

  const statusView = scopeStatusView(scope);
  const scopeDisplayLabel = scope
    ? statusView.label
    : scopeError
      ? "Scope status unavailable"
      : "Checking scope…";
  const scopeDisplayTone = scope
    ? statusView.tone
    : scopeError
      ? "warn"
      : "muted";

  const checkTarget = async () => {
    const trimmed = target.trim();
    if (!trimmed) {
      targetReqRef.current++;
      setTargetResult(null);
      setCheckingTarget(false);
      setTargetError("Enter an Assessment Target to check against Authorized Scope.");
      return;
    }
    const pid = project.id;
    const req = ++targetReqRef.current;
    setCheckingTarget(true);
    setTargetError("");
    try {
      const res = await scopeEvaluate(pid, [trimmed]);
      if (projectIdRef.current !== pid || targetReqRef.current !== req) return;
      setTargetResult(res);
    } catch (err) {
      if (projectIdRef.current !== pid || targetReqRef.current !== req) return;
      setTargetResult(null);
      setTargetError(errorText(err));
    } finally {
      if (projectIdRef.current === pid && targetReqRef.current === req) {
        setCheckingTarget(false);
      }
    }
  };

  const exportHtml = async () => {
    const pid = project.id;
    const req = ++exportReqRef.current;
    setExporting(true);
    try {
      const path = await projectExportReport(pid);
      toast.success("Project report exported", path);
      if (projectIdRef.current !== pid || exportReqRef.current !== req) return;
      await loadReports();
    } catch (err) {
      toast.error("Could not export project report", errorText(err));
    } finally {
      if (projectIdRef.current === pid && exportReqRef.current === req) setExporting(false);
    }
  };

  const exportStix = async () => {
    const pid = project.id;
    const req = ++exportStixReqRef.current;
    setExportingStix(true);
    try {
      const path = await projectExportStix(pid);
      toast.success("STIX 2.1 bundle exported", path);
    } catch (err) {
      toast.error("Could not export STIX bundle", errorText(err));
    } finally {
      if (projectIdRef.current === pid && exportStixReqRef.current === req) {
        setExportingStix(false);
      }
    }
  };

  const openReport = async (report: ReportListItem) => {
    try {
      await projectReportOpen(project.id, report.id);
    } catch (err) {
      toast.error("Could not open report", errorText(err));
    }
  };

  const toggleReportChoice = (reportId: string) => {
    setSelectedReports((cur) => {
      if (cur.includes(reportId)) return cur.filter((id) => id !== reportId);
      return [...cur, reportId].slice(-2);
    });
  };

  const compareReports = async () => {
    if (selectedReports.length !== 2 || !reports) return;
    const pid = project.id;
    const req = ++compareReqRef.current;
    const all = [...selectedReports].sort((a, b) => {
      const ta = reports.find((r) => r.id === a)?.createdAt ?? 0;
      const tb = reports.find((r) => r.id === b)?.createdAt ?? 0;
      return ta - tb;
    });
    setCompareOpen(true);
    setCompareLoading(true);
    setCompareError("");
    setComparison(null);
    try {
      const cmp = await projectCompareReports(pid, all[0], all[1]);
      if (projectIdRef.current !== pid || compareReqRef.current !== req) return;
      setComparison(cmp);
    } catch (err) {
      if (projectIdRef.current !== pid || compareReqRef.current !== req) return;
      setCompareError(errorText(err));
    } finally {
      if (projectIdRef.current === pid && compareReqRef.current === req) {
        setCompareLoading(false);
      }
    }
  };

  const tabs: { id: ProjectWorkspaceTab; label: string; count?: number }[] = [
    { id: "overview", label: "Overview" },
    { id: "chats", label: "Chats", count: projectConvs.length },
    { id: "runs", label: "Runs" },
    { id: "assets", label: "Assets" },
    { id: "findings", label: "Findings" },
    { id: "reports", label: "Reports", count: reports?.length },
  ];

  return (
    <div className="project-workspace pp-project" data-project-tab={tab}>
      <header className="project-ws-head">
        <div className="project-ws-identity">
          <button type="button" className="project-back-btn" onClick={onBack}>
            <ArrowLeftIcon size={12} />
            <span>Home</span>
          </button>
          <div className="project-ws-name-row">
            <span className="project-ws-icon" title={`Project storage: ${project.path}`}>
              <FolderIcon size={16} />
            </span>
            <div className="project-ws-name-block">
              <h2 className="project-ws-name">{project.name}</h2>
              <details className="project-ws-details">
                <summary>Project details</summary>
                <div className="project-ws-details-body">
                  <span className="project-ws-details-label">Storage path</span>
                  <code className="project-ws-details-path mono" title={project.path}>
                    {project.path}
                  </code>
                </div>
              </details>
            </div>
          </div>
        </div>
        <div className="project-ws-head-actions">
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            onClick={() => setScopePanelOpen(true)}
          >
            <ShieldIcon size={12} />
            <span>Authorized Scope</span>
          </button>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            onClick={() =>
              onOpenWorkbench?.({
                section: "files",
                origin: { kind: "project", label: `Project files · ${project.name}` },
              })
            }
            disabled={!onOpenWorkbench}
            title="Open contextual Workbench for project files, output, and artifacts"
          >
            <FolderIcon size={12} />
            <span>Workbench</span>
          </button>
          <button
            type="button"
            className="btn btn--primary btn--sm"
            onClick={() => onNewChatInProject(project.id)}
          >
            <PlusIcon size={12} />
            <span>New chat</span>
          </button>
        </div>
      </header>

      <nav className="project-ws-tabs" role="tablist" aria-label="Project workspace sections">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            aria-selected={tab === t.id}
            className={`project-ws-tab ${tab === t.id ? "is-active" : ""}`}
            onClick={() => setTab(t.id)}
          >
            <span>{t.label}</span>
            {typeof t.count === "number" && t.count > 0 && (
              <span className="project-ws-tab-count mono">{t.count}</span>
            )}
          </button>
        ))}
      </nav>

      <div className="project-ws-body" role="tabpanel">
        {tab === "overview" && (
          <div className="project-overview">
            <section className="project-panel" aria-label="Authorized Scope context">
              <div className="project-panel-head">
                <div className="project-scope-intro">
                  <div className="section-label">Authorized Scope</div>
                  <p className="project-panel-sub">
                    Authorization policy for this project. Backend evaluation is authoritative: a
                    project, chat, or discovered asset never authorizes a target by itself.
                  </p>
                </div>
                <div className="project-scope-head-side">
                  <span
                    className={`project-scope-status project-scope-status--${scopeDisplayTone}`}
                    aria-live="polite"
                  >
                    {scopeDisplayLabel}
                  </span>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => setScopePanelOpen(true)}
                  >
                    <ShieldIcon size={12} />
                    <span>Configure Authorized Scope</span>
                  </button>
                </div>
              </div>
              {scopeError && (
                <div className="project-inline-error project-inline-error--action" role="alert">
                  <span className="project-inline-error-text">
                    <AlertTriangleIcon size={13} />
                    <span>
                      Could not load Authorized Scope status.
                      <span className="project-error-detail"> {scopeError}</span>
                    </span>
                  </span>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={refreshScope}
                    disabled={scopeLoading}
                  >
                    Retry
                  </button>
                </div>
              )}
              {scope && !scopeError && (
                <p className="project-scope-detail">{statusView.detail}</p>
              )}
              <div className="project-target-check">
                <label className="project-target-label" htmlFor="project-assessment-target">
                  Assessment Target
                </label>
                <div className="project-target-row">
                  <input
                    id="project-assessment-target"
                    type="text"
                    className="input mono"
                    value={target}
                    onChange={(e) => {
                      targetReqRef.current++;
                      setCheckingTarget(false);
                      setTarget(e.target.value);
                      setTargetResult(null);
                      setTargetError("");
                    }}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        e.preventDefault();
                        void checkTarget();
                      }
                    }}
                    placeholder="host, domain, URL, or CIDR"
                  />
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => void checkTarget()}
                    disabled={checkingTarget}
                  >
                    {checkingTarget ? "Checking…" : "Check scope"}
                  </button>
                </div>
                <p className="project-target-helper">
                  Backend check only — checking a target never authorizes it or changes Authorized
                  Scope.
                </p>
                {targetError && (
                  <div className="project-inline-error" role="alert">
                    <AlertTriangleIcon size={13} /> {targetError}
                  </div>
                )}
                {targetResult && (
                  <div className="project-target-result" aria-live="polite">
                    {targetResult.targets.map((item, idx) => {
                      const view = scopeTargetView(item);
                      return (
                        <div
                          key={`${item.target}-${idx}`}
                          className={`project-target-status project-target-status--${view.tone}`}
                        >
                          <span className="mono">{item.target || "(empty)"}</span>
                          <span className="project-target-badge">{view.label}</span>
                          <span className="project-target-detail">{view.detail}</span>
                        </div>
                      );
                    })}
                  </div>
                )}
                <details className="project-scope-terms">
                  <summary>Scope terminology &amp; rules</summary>
                  <dl>
                    <div>
                      <dt>Assessment Target</dt>
                      <dd>What you intend to assess.</dd>
                    </div>
                    <div>
                      <dt>Authorized Scope</dt>
                      <dd>Targets the project is explicitly permitted to test.</dd>
                    </div>
                    <div>
                      <dt>Scope Status</dt>
                      <dd>Backend-reported definition and enforcement state.</dd>
                    </div>
                    <div>
                      <dt>Discovered Asset</dt>
                      <dd>Observed by tools; never automatically authorized.</dd>
                    </div>
                  </dl>
                  <p>Exclusions always win over inclusions.</p>
                </details>
              </div>
            </section>

            <section className="project-panel" aria-label="Project activity">
              <div className="project-panel-head">
                <div>
                  <div className="section-label">Project context</div>
                  <p className="project-panel-sub">
                    Real data from this project only. Activity belongs to this project&apos;s
                    conversations and project-linked Runs.
                  </p>
                </div>
              </div>
              <div className="project-context-facts" aria-label="Project facts">
                <span>{projectConvs.length} chat{projectConvs.length === 1 ? "" : "s"}</span>
                <span>
                  {reports
                    ? `${reports.length} report${reports.length === 1 ? "" : "s"}`
                    : reportsError
                      ? "Reports unavailable"
                      : "Reports loading…"}
                </span>
                <span>{activeTasks.length} active task{activeTasks.length === 1 ? "" : "s"}</span>
                <span>{completedCount > 0 ? `${completedCount} completed` : "No completed tasks yet"}</span>
              </div>

              {activeTasks.length > 0 && (
                <div className="project-subsection">
                  <div className="section-label">Active work</div>
                  <ul className="project-row-list">
                    {activeTasks.slice(0, 4).map((t) => (
                      <li key={t.id}>
                        <button
                          type="button"
                          className="project-ws-row"
                          onClick={() => onOpenTask?.(t.id)}
                          disabled={!onOpenTask}
                        >
                          <span className="project-row-main">{toolDisplayName(t.tool)}</span>
                          <span className={`pill ${statusPillClass(t.status)}`}>{statusLabel(t.status)}</span>
                          <ChevronRightIcon size={12} />
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              <div className="project-two-col">
                <div className="project-subsection">
                  <div className="section-label">Recent chats</div>
                  {projectConvs.length === 0 ? (
                    <div className="project-mini-empty">
                      <p>No chats in this project yet.</p>
                      <button
                        type="button"
                        className="btn btn--ghost btn--sm"
                        onClick={() => onNewChatInProject(project.id)}
                      >
                        <PlusIcon size={12} /> Start a chat
                      </button>
                    </div>
                  ) : (
                    <ul className="project-row-list">
                      {projectConvs.slice(0, 4).map((c) => (
                        <li key={c.id}>
                          <button
                            type="button"
                            className="project-ws-row"
                            onClick={() => onOpenConversation(c.id)}
                          >
                            <span className="project-row-main">{c.title || "Untitled chat"}</span>
                            <span className="project-row-meta mono">{fmtDate(c.updatedAt)}</span>
                            <ChevronRightIcon size={12} />
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
                <div className="project-subsection">
                  <div className="section-label">Recent tasks</div>
                  {recentTasks.length === 0 ? (
                    <p className="project-panel-sub">No recorded tasks for this project yet.</p>
                  ) : (
                    <ul className="project-row-list">
                      {recentTasks.map((t) => (
                        <li key={t.id}>
                          <button
                            type="button"
                            className="project-ws-row"
                            onClick={() => onOpenTask?.(t.id)}
                            disabled={!onOpenTask}
                          >
                            <span className="project-row-main">{toolDisplayName(t.tool)}</span>
                            <span className={`pill ${statusPillClass(t.status)}`}>{statusLabel(t.status)}</span>
                            <span className="project-row-meta mono">{fmtDate(t.createdAt)}</span>
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              </div>
            </section>
          </div>
        )}

        {tab === "chats" && (
          <section className="project-panel" aria-label="Project chats">
            <div className="project-panel-head">
              <div>
                <div className="section-label">Chats</div>
                <p className="project-panel-sub">
                  Conversations linked to {project.name}. Opening one returns to the chat workspace.
                </p>
              </div>
              <button
                type="button"
                className="btn btn--primary btn--sm"
                onClick={() => onNewChatInProject(project.id)}
              >
                <PlusIcon size={12} /> New chat
              </button>
            </div>
            {projectConvs.length === 0 ? (
              <div className="project-empty">
                <div className="project-empty-title">No chats in this project yet</div>
                <p>Start a conversation to attach work and results to this project.</p>
                <button
                  type="button"
                  className="btn btn--primary btn--sm"
                  onClick={() => onNewChatInProject(project.id)}
                >
                  <PlusIcon size={12} /> Start a chat
                </button>
              </div>
            ) : (
              <ul className="project-chat-list">
                {projectConvs.map((c) => (
                  <li key={c.id}>
                    <button
                      type="button"
                      className="project-chat-row"
                      onClick={() => onOpenConversation(c.id)}
                    >
                      <span className="project-chat-title">
                        {c.title || "Untitled chat"}
                        {c.ephemeral && <span className="pill pill--warn">private</span>}
                      </span>
                      <span className="project-chat-meta mono">{fmtDate(c.updatedAt)}</span>
                      <ChevronRightIcon size={13} />
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </section>
        )}

        {tab === "runs" && (
          <section className="project-panel project-runs-panel" aria-label="Project runs">
            <div className="project-panel-head">
              <div>
                <div className="section-label">Runs</div>
                <p className="project-panel-sub">
                  Execution attempts linked to {project.name}: chat turns, continuations, retries,
                  gate resumes, and Playbook runs. Backend persistence is authoritative.
                </p>
              </div>
            </div>
            <RunsPanel
              projectId={project.id}
              onOpenTask={onOpenTask}
              onOpenConversation={onOpenConversation}
              onOpenWorkbench={(_projectId, runId) =>
                onOpenWorkbench?.({
                  section: "output",
                  origin: { kind: "run", label: `Run ${runId}`, runId },
                })
              }
              onOpenProjectTab={(_projectId, destination) => {
                if (destination === "findings") setFindingFocus(null);
                if (destination === "assets") setAssetFocus(null);
                setTab(destination);
              }}
            />
          </section>
        )}

        {tab === "assets" && (
          <ProjectAssetsPanel
            project={project}
            focusAsset={assetFocus}
            onOpenFinding={(findingId) => {
              setFindingFocus(findingId);
              setAssetFocus(null);
              setTab("findings");
            }}
            onOpenTask={onOpenTask}
          />
        )}

        {tab === "findings" && (
          <ProjectFindingsPanel
            project={project}
            focusFindingId={findingFocus}
            onOpenAsset={(focus) => {
              setAssetFocus(focus);
              setFindingFocus(null);
              setTab("assets");
            }}
            onOpenTask={onOpenTask}
            onOpenWorkbench={onOpenWorkbench}
          />
        )}

        {tab === "reports" && (
          <section className="project-panel" aria-label="Project reports">
            <div className="project-panel-head">
              <div>
                <div className="section-label">Reports</div>
                <p className="project-panel-sub">
                  Reports are generated into this project&apos;s folder. Select up to two reports to
                  compare task, detection, and finding changes for this project.
                </p>
              </div>
              <div className="project-report-actions">
                <button
                  type="button"
                  className="btn btn--ghost btn--sm project-report-export"
                  onClick={() => void exportStix()}
                  disabled={exportingStix}
                  title="Export a STIX 2.1 bundle for threat-intelligence tools"
                >
                  <ShareIcon size={12} />
                  {exportingStix ? "Exporting STIX…" : "Export STIX 2.1"}
                </button>
                <button
                  type="button"
                  className="btn btn--primary btn--sm project-report-export"
                  onClick={() => void exportHtml()}
                  disabled={exporting}
                  title="Export the project report as an HTML file"
                >
                  <DownloadIcon size={12} />
                  {exporting ? "Exporting…" : "Export report (HTML)"}
                </button>
              </div>
            </div>

            {reportsLoading && reports === null && (
              <p className="project-panel-sub" role="status">
                Loading report history…
              </p>
            )}
            {reportsError && (
              <div className="project-inline-error project-inline-error--action" role="alert">
                <span className="project-inline-error-text">
                  <AlertTriangleIcon size={13} />
                  <span>
                    Could not load report history.
                    <span className="project-error-detail"> {reportsError}</span>
                  </span>
                </span>
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={() => void loadReports()}
                  disabled={reportsLoading}
                >
                  Retry
                </button>
              </div>
            )}
            {!reportsError && reports && reports.length === 0 && (
              <div className="project-empty project-empty--reports">
                <span className="project-empty-icon" aria-hidden="true">
                  <FileTextIcon size={18} />
                </span>
                <div className="project-empty-copy">
                  <div className="project-empty-title">No reports yet</div>
                  <p>
                    Export a report to capture task coverage, detections, and findings for this
                    project. Reports stay in the project folder and can be opened or compared here.
                  </p>
                </div>
                <button
                  type="button"
                  className="btn btn--primary btn--sm"
                  onClick={() => void exportHtml()}
                  disabled={exporting}
                >
                  <DownloadIcon size={12} /> {exporting ? "Exporting…" : "Export first report"}
                </button>
              </div>
            )}
            {reports && reports.length > 0 && (
              <>
                <div className="project-reports-toolbar">
                  <span className="project-panel-sub">
                    {reports.length} report{reports.length === 1 ? "" : "s"} · newest first
                  </span>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => void compareReports()}
                    disabled={selectedReports.length !== 2 || compareLoading}
                  >
                    {compareLoading ? "Comparing…" : `Compare (${selectedReports.length}/2)`}
                  </button>
                </div>
                <div className="project-report-list-head" aria-hidden="true">
                  <span />
                  <span>Report</span>
                  <span>Actions</span>
                </div>
                <ul className="project-report-list">
                  {reports.map((r) => {
                    const selected = selectedReports.includes(r.id);
                    return (
                      <li
                        key={r.id}
                        className={`project-report-card project-report-row ${selected ? "is-selected" : ""}`}
                      >
                        <label className="project-report-select" title="Select for comparison">
                          <input
                            type="checkbox"
                            checked={selected}
                            onChange={() => toggleReportChoice(r.id)}
                            aria-label={`Select report ${r.file} for comparison`}
                          />
                        </label>
                        <div className="project-report-info">
                          <div className="project-report-title-row">
                            <span className="project-report-date">{fmtDate(r.createdAt)}</span>
                            <span className="project-report-file mono" title={r.path}>
                              {r.file}
                            </span>
                            <span className="pill">{r.taskCount} task{r.taskCount === 1 ? "" : "s"}</span>
                          </div>
                          <div className="project-report-path mono" title={r.path}>
                            {r.path}
                          </div>
                        </div>
                        <div className="project-report-row-actions">
                          <button
                            type="button"
                            className="btn btn--ghost btn--sm"
                            onClick={() => void openReport(r)}
                            aria-label={`Open report ${r.file}`}
                          >
                            Open report
                          </button>
                          {onOpenWorkbench && (
                            <button
                              type="button"
                              className="btn btn--ghost btn--sm"
                              onClick={() =>
                                onOpenWorkbench({
                                  section: "artifacts",
                                  origin: {
                                    kind: "report",
                                    label: `Report ${r.file}`,
                                    reportId: r.id,
                                  },
                                })
                              }
                              aria-label={`Open Workbench for report ${r.file}`}
                            >
                              Workbench
                            </button>
                          )}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              </>
            )}
          </section>
        )}
      </div>

      {scopePanelOpen && (
        <Suspense fallback={null}>
          <ScopePanel
            open
            project={project}
            onClose={() => {
              setScopePanelOpen(false);
              refreshScope();
            }}
          />
        </Suspense>
      )}

      {compareOpen && (
        <Suspense fallback={null}>
          <ReportCompareModal
            open
            projectName={project.name}
            comparison={comparison}
            loading={compareLoading}
            error={compareError}
            onClose={() => {
              setCompareOpen(false);
              setComparison(null);
              setCompareError("");
            }}
          />
        </Suspense>
      )}
    </div>
  );
}
