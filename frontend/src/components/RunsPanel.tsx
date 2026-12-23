import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  runDetail,
  runSearch,
  workspaceList,
  type AgentRun,
  type RunDetailView,
  type RunEvent,
  type RunStatus,
  type RunSummary,
  type WorkspaceEntry,
} from "../lib/wails";
import { useRunStore } from "../stores/runStore";
import { errorText } from "../stores/toastStore";
import { statusLabel, statusPillClass, toolDisplayName } from "./TaskCard";
import {
  AlertTriangleIcon,
  ChevronDownIcon,
  ClockIcon,
  FolderIcon,
  ListIcon,
  RotateCcwIcon,
  SearchIcon,
  TerminalIcon,
  UsersIcon,
} from "./icons";

export type RunProjectDestination = "assets" | "findings" | "reports";

export interface RunsPanelProps {
  /** Fixed project scope (Project Workspace). Empty = global Operations. */
  projectId?: string;
  focusRunId?: string | null;
  onFocusRun?: (runId: string | null) => void;
  onOpenTask?: (taskId: string) => void;
  onOpenConversation?: (convId: string) => void;
  onOpenProject?: (projectId: string) => void;
  onOpenProjectTab?: (projectId: string, tab: RunProjectDestination) => void;
  onOpenWorkbench?: (projectId: string, runId: string) => void;
}

const RUN_STATUSES: RunStatus[] = [
  "planning",
  "executing",
  "waiting_approval",
  "pausing",
  "paused",
  "canceling",
  "completed",
  "capped",
  "failed",
  "canceled",
];

const RUN_TRIGGERS = [
  "user_message",
  "playbook",
  "gate_resume",
  "continuation",
  "retry",
];

const TERMINAL_RUN_STATUSES = new Set<string>(["completed", "capped", "failed", "canceled"]);
const EMPTY_EVENTS: RunEvent[] = [];

export function runStatusLabel(status?: string): string {
  switch (status) {
    case "planning":
      return "Planning";
    case "executing":
      return "Executing";
    case "waiting_approval":
      return "Waiting approval";
    case "pausing":
      return "Pausing";
    case "paused":
      return "Paused";
    case "canceling":
      return "Canceling";
    case "completed":
      return "Completed";
    case "capped":
      return "Capped";
    case "failed":
      return "Failed";
    case "canceled":
      return "Canceled";
    default:
      return status || "Unknown";
  }
}

export function runStatusPillClass(status?: string): string {
  switch (status) {
    case "executing":
    case "planning":
      return "pill pill--info";
    case "waiting_approval":
    case "pausing":
    case "paused":
    case "canceling":
    case "capped":
      return "pill pill--warn";
    case "completed":
      return "pill pill--ok";
    case "failed":
      return "pill pill--error";
    case "canceled":
      return "pill pill--muted";
    default:
      return "pill pill--muted";
  }
}

export function runTriggerLabel(trigger?: string): string {
  switch (trigger) {
    case "user_message":
      return "User message";
    case "playbook":
      return "Playbook";
    case "gate_resume":
      return "Gate resume";
    case "continuation":
      return "Continuation";
    case "retry":
      return "Retry";
    default:
      return trigger || "—";
  }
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

function fmtTime(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function fmtDuration(run: AgentRun): string {
  const start = run.startedAt ?? run.createdAt;
  const end = run.finishedAt ?? Math.floor(Date.now() / 1000);
  if (!start || end < start) return "—";
  const secs = end - start;
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m ${secs % 60}s`;
  const hours = Math.floor(mins / 60);
  return `${hours}h ${mins % 60}m`;
}

function mergeEvents(base: RunEvent[], live: RunEvent[]): RunEvent[] {
  const map = new Map<number, RunEvent>();
  for (const e of base) map.set(e.id, e);
  for (const e of live) map.set(e.id, e);
  return [...map.values()].sort((a, b) => a.id - b.id);
}

export function RunsPanel({
  projectId = "",
  focusRunId = null,
  onFocusRun,
  onOpenTask,
  onOpenConversation,
  onOpenProject,
  onOpenProjectTab,
  onOpenWorkbench,
}: RunsPanelProps) {
  const [runs, setRuns] = useState<RunSummary[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [triggerFilter, setTriggerFilter] = useState("");
  const [projectFilter, setProjectFilter] = useState("");
  const [projects, setProjects] = useState<WorkspaceEntry[]>([]);
  const [selectedRunId, setSelectedRunId] = useState<string | null>(focusRunId);
  const [detailData, setDetailData] = useState<RunDetailView | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState("");
  const [refreshTick, setRefreshTick] = useState(0);

  const updateRevision = useRunStore((s) => s.updateRevision);
  const liveEvents = useRunStore((s) =>
    selectedRunId ? s.eventsByRun[selectedRunId] ?? EMPTY_EVENTS : EMPTY_EVENTS,
  );
  const liveEventCount = liveEvents.length;

  const listReqRef = useRef(0);
  const detailReqRef = useRef(0);
  const projectScopeRef = useRef(projectId);
  projectScopeRef.current = projectId;

  useEffect(() => {
    const t = window.setTimeout(() => setDebouncedQuery(query.trim()), 200);
    return () => window.clearTimeout(t);
  }, [query]);

  useEffect(() => {
    let alive = true;
    if (projectId) {
      setProjects([]);
      return;
    }
    workspaceList()
      .then((list) => {
        if (alive) setProjects(list);
      })
      .catch(() => {
        if (alive) setProjects([]);
      });
    return () => {
      alive = false;
    };
  }, [projectId]);

  // Switching project scope resets filters and selection.
  useEffect(() => {
    listReqRef.current++;
    detailReqRef.current++;
    setRuns(null);
    setError("");
    setLoading(true);
    setQuery("");
    setDebouncedQuery("");
    setStatusFilter("");
    setTriggerFilter("");
    setProjectFilter("");
    setSelectedRunId(focusRunId ?? null);
    setDetailData(null);
    setDetailError("");
    setDetailLoading(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId]);

  useEffect(() => {
    if (focusRunId) setSelectedRunId(focusRunId);
  }, [focusRunId]);

  const loadRuns = useCallback(async () => {
    const req = ++listReqRef.current;
    const pid = projectId;
    setLoading(true);
    setError("");
    try {
      const list = await runSearch({
        projectId: pid || projectFilter,
        status: statusFilter as RunStatus | "",
        trigger: triggerFilter,
        query: debouncedQuery,
        limit: 200,
      });
      if (projectScopeRef.current !== pid || listReqRef.current !== req) return;
      setRuns(list);
    } catch (err) {
      if (projectScopeRef.current !== pid || listReqRef.current !== req) return;
      setError(errorText(err));
      setRuns(null);
    } finally {
      if (projectScopeRef.current === pid && listReqRef.current === req) setLoading(false);
    }
  }, [projectId, projectFilter, statusFilter, triggerFilter, debouncedQuery]);

  useEffect(() => {
    void loadRuns();
  }, [loadRuns, updateRevision, refreshTick]);

  const loadDetail = useCallback(async () => {
    if (!selectedRunId) {
      detailReqRef.current++;
      setDetailData(null);
      setDetailError("");
      setDetailLoading(false);
      return;
    }
    const req = ++detailReqRef.current;
    const pid = projectId;
    const id = selectedRunId;
    setDetailLoading(true);
    setDetailError("");
    try {
      const next = await runDetail(pid, id);
      if (projectScopeRef.current !== pid || detailReqRef.current !== req) return;
      if (!next) {
        setDetailData(null);
        setDetailError("Run details are unavailable.");
        return;
      }
      setDetailData(next);
    } catch (err) {
      if (projectScopeRef.current !== pid || detailReqRef.current !== req) return;
      setDetailData(null);
      setDetailError(errorText(err));
    } finally {
      if (projectScopeRef.current === pid && detailReqRef.current === req) {
        setDetailLoading(false);
      }
    }
  }, [projectId, selectedRunId]);

  useEffect(() => {
    void loadDetail();
  }, [loadDetail, updateRevision, liveEventCount, refreshTick]);

  // Keep a sensible selection when the inventory changes.
  useEffect(() => {
    if (!runs || runs.length === 0) {
      if (selectedRunId) {
        setSelectedRunId(null);
        onFocusRun?.(null);
      }
      return;
    }
    if (selectedRunId && runs.some((r) => r.id === selectedRunId)) return;
    const next = runs[0].id;
    setSelectedRunId(next);
    onFocusRun?.(next);
  }, [runs, selectedRunId, onFocusRun]);

  const selectRun = (id: string) => {
    setSelectedRunId(id);
    onFocusRun?.(id);
  };

  // Only render details belonging to the currently selected Run; while a new
  // selection is loading, never show the previous Run's metadata/tasks.
  const detail = detailData && detailData.run.id === selectedRunId ? detailData : null;
  const timeline = useMemo(
    () => mergeEvents(detail?.events ?? [], liveEvents),
    [detail?.events, liveEvents],
  );

  const selectedSummary = runs?.find((r) => r.id === selectedRunId);
  const detailRun = detail?.run ?? selectedSummary ?? null;
  const runProjectId = detailRun?.projectId ?? projectId;
  const projectName = detail?.projectName ?? selectedSummary?.projectName ?? "";
  const conversationTitle = detail?.conversationTitle ?? selectedSummary?.conversationTitle ?? "";
  const terminalWithActivity =
    detailRun && TERMINAL_RUN_STATUSES.has(detailRun.status) &&
    ((detail?.activeTaskCount ?? 0) > 0 || (detail?.activeAgentCount ?? 0) > 0);

  return (
    <div className="runs-workspace pp-runs">
      <div className="runs-inventory" aria-label="Runs inventory">
        <div className="runs-toolbar">
          <div className="runs-search">
            <SearchIcon size={13} />
            <input
              className="input"
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search runs, projects, chats, playbooks…"
              aria-label="Search runs"
            />
          </div>
          <div className="runs-filters">
            <span className="pp-select-control">
              <select
                value={statusFilter}
                onChange={(e) => setStatusFilter(e.target.value)}
                aria-label="Filter runs by status"
              >
                <option value="">All statuses</option>
                {RUN_STATUSES.map((s) => (
                  <option key={s} value={s}>
                    {runStatusLabel(s)}
                  </option>
                ))}
              </select>
              <ChevronDownIcon size={12} />
            </span>
            <span className="pp-select-control">
              <select
                value={triggerFilter}
                onChange={(e) => setTriggerFilter(e.target.value)}
                aria-label="Filter runs by trigger"
              >
                <option value="">All triggers</option>
                {RUN_TRIGGERS.map((t) => (
                  <option key={t} value={t}>
                    {runTriggerLabel(t)}
                  </option>
                ))}
              </select>
              <ChevronDownIcon size={12} />
            </span>
            {!projectId && (
              <span className="pp-select-control">
                <select
                  value={projectFilter}
                  onChange={(e) => setProjectFilter(e.target.value)}
                  aria-label="Filter runs by project"
                >
                  <option value="">All projects</option>
                  {projects.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </select>
                <ChevronDownIcon size={12} />
              </span>
            )}
            <button
              type="button"
              className="icon-btn"
              onClick={() => setRefreshTick((v) => v + 1)}
              title="Refresh runs"
              aria-label="Refresh runs"
            >
              <RotateCcwIcon size={13} />
            </button>
          </div>
        </div>

        {loading && <p className="runs-muted" role="status">Loading runs…</p>}
        {error && (
          <div className="project-inline-error project-inline-error--action" role="alert">
            <span className="project-inline-error-text">
              <AlertTriangleIcon size={13} /> Could not load runs. <span className="project-error-detail">{error}</span>
            </span>
            <button type="button" className="btn btn--ghost btn--sm" onClick={() => setRefreshTick((v) => v + 1)}>
              Retry
            </button>
          </div>
        )}

        {!loading && !error && runs && runs.length === 0 && (
          <div className="runs-empty">
            <span className="runs-empty-icon" aria-hidden="true">
              <ListIcon size={18} />
            </span>
            <strong>{debouncedQuery || statusFilter || triggerFilter || projectFilter ? "No matching runs" : "No runs recorded yet"}</strong>
            <p>
              {debouncedQuery || statusFilter || triggerFilter || projectFilter
                ? "Adjust the search or filters to inspect other execution attempts."
                : "Runs appear when a chat message, continuation, retry, gate resume, or Playbook actually starts executing."}
            </p>
          </div>
        )}

        {runs && runs.length > 0 && (
          <ul className="runs-list" role="listbox" aria-label="Runs">
            {runs.map((r) => {
              const active = r.id === selectedRunId;
              return (
                <li key={r.id}>
                  <button
                    type="button"
                    role="option"
                    aria-selected={active}
                    className={`runs-row ${active ? "is-selected" : ""} ${r.status === "executing" ? "is-live" : ""}`}
                    onClick={() => selectRun(r.id)}
                  >
                    <span className="runs-row-top">
                      <span className={runStatusPillClass(r.status)}>
                        <span className="pill-dot" />
                        {runStatusLabel(r.status)}
                      </span>
                      {r.pendingGateCount > 0 && (
                        <span className="pill pill--warn mono">⚠ {r.pendingGateCount} gate{r.pendingGateCount === 1 ? "" : "s"}</span>
                      )}
                      <span className="runs-row-trigger mono">{runTriggerLabel(r.trigger)}</span>
                    </span>
                    <span className="runs-row-id mono">{r.id}</span>
                    <span className="runs-row-context">
                      {r.projectName || (r.projectId ? r.projectId : "General workspace")}
                      {r.conversationTitle ? ` · ${r.conversationTitle}` : r.conversationId ? " · Conversation" : " · No conversation"}
                    </span>
                    <span className="runs-row-meta mono">
                      <span>{fmtDate(r.createdAt)}</span>
                      <span>{fmtDuration(r)}</span>
                      {(r.activeTaskCount > 0 || r.taskCount > 0) && (
                        <span>{r.activeTaskCount > 0 ? `${r.activeTaskCount} active / ` : ""}{r.taskCount} task{r.taskCount === 1 ? "" : "s"}</span>
                      )}
                      {r.errorKind && <span className="runs-row-error">{r.errorKind}</span>}
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </div>

      <div className="runs-detail" aria-label="Run details">
        {!selectedRunId && (
          <div className="runs-empty runs-empty--detail">
            <span className="runs-empty-icon" aria-hidden="true">
              <TerminalIcon size={18} />
            </span>
            <strong>Select a run</strong>
            <p>Inspect its lifecycle timeline, tasks, agents, gates, parent, and continuation runs.</p>
          </div>
        )}

        {selectedRunId && detailLoading && !detail && (
          <p className="runs-muted" role="status">Loading run details…</p>
        )}
        {selectedRunId && detailError && !detail && (
          <div className="project-inline-error project-inline-error--action" role="alert">
            <span className="project-inline-error-text">
              <AlertTriangleIcon size={13} /> {detailError}
            </span>
            <button type="button" className="btn btn--ghost btn--sm" onClick={() => setRefreshTick((v) => v + 1)}>
              Retry
            </button>
          </div>
        )}

        {detailRun && (
          <div className="run-detail-body">
            <header className="run-detail-head">
              <div className="run-detail-title-row">
                <span className={runStatusPillClass(detailRun.status)}>
                  <span className="pill-dot" />
                  {runStatusLabel(detailRun.status)}
                </span>
                <span className="pill pill--muted mono">{runTriggerLabel(detailRun.trigger)}</span>
                {detailRun.pendingGateCount > 0 && (
                  <span className="pill pill--warn mono">{detailRun.pendingGateCount} pending gate{detailRun.pendingGateCount === 1 ? "" : "s"}</span>
                )}
                {detailRun.errorKind && (
                  <span className="pill pill--error mono">{detailRun.errorKind}</span>
                )}
              </div>
              <h3 className="run-detail-id mono">{detailRun.id}</h3>
              <p className="run-detail-sub">
                {projectName || (detailRun.projectId ? detailRun.projectId : "General workspace")}
                {conversationTitle
                  ? ` · ${conversationTitle}`
                  : detailRun.conversationId
                    ? ` · ${detailRun.conversationId}`
                    : " · No conversation"}
              </p>
            </header>

            {terminalWithActivity && detail && (
              <div className="runs-warning" role="status">
                <AlertTriangleIcon size={14} />
                <span>
                  This run is {runStatusLabel(detailRun.status).toLowerCase()} while{" "}
                  {detail.activeTaskCount > 0 && `${detail.activeTaskCount} task${detail.activeTaskCount === 1 ? "" : "s"}`}
                  {detail.activeTaskCount > 0 && detail.activeAgentCount > 0 && " and "}
                  {detail.activeAgentCount > 0 && `${detail.activeAgentCount} agent${detail.activeAgentCount === 1 ? "" : "s"}`}{" "}
                  are still active. Their real status is preserved; they were not canceled.
                </span>
              </div>
            )}

            <div className="run-meta-grid">
              <div><span className="run-meta-label">Created</span><span className="mono">{fmtDate(detailRun.createdAt)}</span></div>
              <div><span className="run-meta-label">Started</span><span className="mono">{detailRun.startedAt ? fmtDate(detailRun.startedAt) : "—"}</span></div>
              <div><span className="run-meta-label">Finished</span><span className="mono">{detailRun.finishedAt ? fmtDate(detailRun.finishedAt) : "—"}</span></div>
              <div><span className="run-meta-label">Duration</span><span className="mono"><ClockIcon size={11} /> {fmtDuration(detailRun)}</span></div>
              {detailRun.playbookId && (
                <div><span className="run-meta-label">Playbook</span><span className="mono">{detailRun.playbookId}</span></div>
              )}
              {detailRun.resumedTaskId && (
                <div>
                  <span className="run-meta-label">Resumed task</span>
                  {onOpenTask ? (
                    <button type="button" className="run-link-btn mono" onClick={() => onOpenTask(detailRun.resumedTaskId!)}>
                      {detailRun.resumedTaskId}
                    </button>
                  ) : (
                    <span className="mono">{detailRun.resumedTaskId}</span>
                  )}
                </div>
              )}
              {detailRun.outcomeJson && detailRun.outcomeJson !== "{}" && (
                <div className="run-meta-wide">
                  <span className="run-meta-label">Outcome</span>
                  <code className="run-outcome mono">{detailRun.outcomeJson}</code>
                </div>
              )}
            </div>

            <div className="run-context-links">
              {runProjectId && onOpenProject && (
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenProject(runProjectId)}>
                  <FolderIcon size={12} /> Open project
                </button>
              )}
              {runProjectId && onOpenWorkbench && (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  title="Open contextual Workbench for this Run's project output"
                  onClick={() => onOpenWorkbench(runProjectId, detailRun.id)}
                >
                  Workbench
                </button>
              )}
              {runProjectId && onOpenProjectTab && (
                <>
                  <button type="button" className="btn btn--ghost btn--sm" title="Open project assets" onClick={() => onOpenProjectTab(runProjectId, "assets")}>Assets</button>
                  <button type="button" className="btn btn--ghost btn--sm" title="Open project findings and evidence" onClick={() => onOpenProjectTab(runProjectId, "findings")}>Findings</button>
                  <button type="button" className="btn btn--ghost btn--sm" title="Open project reports" onClick={() => onOpenProjectTab(runProjectId, "reports")}>Reports</button>
                </>
              )}
              {detailRun.conversationId && onOpenConversation && (
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenConversation(detailRun.conversationId!)}>
                  Open conversation
                </button>
              )}
              {detail?.parent && (
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => selectRun(detail.parent!.id)}>
                  ← Parent run {detail.parent.id.slice(0, 12)}
                </button>
              )}
            </div>

            {detail && detail.children.length > 0 && (
              <section className="run-section" aria-label="Continuation runs">
                <div className="run-section-head">
                  <span className="section-label">Continuation</span>
                  <span className="mono runs-muted">{detail.children.length}</span>
                </div>
                <div className="run-chip-row">
                  {detail.children.map((c) => (
                    <button key={c.id} type="button" className="run-chip mono" onClick={() => selectRun(c.id)}>
                      {runTriggerLabel(c.trigger)} · {c.status} · {c.id.slice(0, 12)}
                    </button>
                  ))}
                </div>
              </section>
            )}

            <section className="run-section" aria-label="Run tasks">
              <div className="run-section-head">
                <span className="section-label"><TerminalIcon size={12} /> Tasks</span>
                <span className="mono runs-muted">{detail?.taskCount ?? detail?.tasks.length ?? 0}</span>
              </div>
              {detail && detail.tasks.length > 0 ? (
                <ul className="run-entity-list">
                  {detail.tasks.map((t) => (
                    <li key={t.id}>
                      <div className="run-entity-row">
                        <span className="run-entity-main">
                          <span className="run-entity-title">{toolDisplayName(t.tool)}</span>
                          <span className="run-entity-id mono">{t.id}</span>
                        </span>
                        <span className={statusPillClass(t.status)}>{statusLabel(t.status)}</span>
                        {t.gateDecision && (
                          <span className={`pill ${t.gateDecision === "approved" ? "pill--ok" : "pill--error"}`}>
                            gate {t.gateDecision}
                          </span>
                        )}
                        {t.status === "pending_confirmation" && !t.gateDecision && (
                          <span className="pill pill--warn">Needs approval</span>
                        )}
                        {onOpenTask && (
                          <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenTask(t.id)}>
                            Open task
                          </button>
                        )}
                      </div>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="runs-muted">No deterministic tasks were linked to this run.</p>
              )}
            </section>

            <section className="run-section" aria-label="Run agents">
              <div className="run-section-head">
                <span className="section-label"><UsersIcon size={12} /> Agents</span>
                <span className="mono runs-muted">{detail?.agentCount ?? detail?.agents.length ?? 0}</span>
              </div>
              {detail && detail.agents.length > 0 ? (
                <ul className="run-entity-list">
                  {detail.agents.map((a) => (
                    <li key={a.id}>
                      <div className="run-entity-row run-entity-row--agent">
                        <span className="run-entity-main">
                          <span className="run-entity-title">{a.role}</span>
                          <span className="run-entity-id mono">{a.id}</span>
                          <span className="run-entity-objective">{a.objective}</span>
                        </span>
                        <span className={`pill ${a.status === "running" || a.status === "waiting" ? "pill--info" : a.status === "failed" ? "pill--error" : a.status === "done" ? "pill--ok" : "pill--muted"}`}>
                          {a.status}
                        </span>
                        <span className="run-entity-meta mono">{fmtDate(a.createdAt)}</span>
                      </div>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="runs-muted">No agents recorded for this run.</p>
              )}
            </section>

            <section className="run-section" aria-label="Run gates">
              <div className="run-section-head">
                <span className="section-label">Gates</span>
                <span className="mono runs-muted">{detail?.gates.length ?? 0}</span>
              </div>
              {detail && detail.gates.length > 0 ? (
                <ul className="run-gate-list">
                  {detail.gates.map((g) => (
                    <li key={g.taskId} className="run-gate-row">
                      <div className="run-gate-top">
                        <span className="run-entity-title">{toolDisplayName(g.tool)}</span>
                        <span className={`pill ${g.level === "high" ? "pill--danger" : "pill--warn"}`}>{g.level || "gate"}</span>
                        <span className={statusPillClass(g.status)}>{statusLabel(g.status)}</span>
                        {g.decision && (
                          <span className={`pill ${g.decision === "approved" ? "pill--ok" : "pill--error"}`}>{g.decision}</span>
                        )}
                      </div>
                      {g.reason && <span className="run-gate-reason">{g.reason}</span>}
                      {g.subject && <span className="run-gate-subject mono">{g.subject}</span>}
                      <div className="run-gate-actions">
                        {onOpenTask && (
                          <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenTask(g.taskId)}>
                            Open task
                          </button>
                        )}
                      </div>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="runs-muted">No confirmation gates were recorded for this run.</p>
              )}
            </section>

            <section className="run-section" aria-label="Run timeline">
              <div className="run-section-head">
                <span className="section-label">Timeline</span>
                <span className="mono runs-muted">{timeline.length}</span>
              </div>
              {timeline.length === 0 ? (
                <p className="runs-muted">No runtime events recorded yet.</p>
              ) : (
                <ol className="run-timeline">
                  {timeline.map((e) => (
                    <li key={e.id} className="run-timeline-row">
                      <span className="run-timeline-time mono">{fmtTime(e.createdAt)}</span>
                      <span className="run-timeline-dot" aria-hidden="true" />
                      <span className="run-timeline-label">
                        {e.label}
                        {e.taskId && onOpenTask && (
                          <button type="button" className="run-inline-link mono" onClick={() => onOpenTask(e.taskId!)}>
                            task {e.taskId.slice(0, 10)}
                          </button>
                        )}
                        {e.agentId && <span className="run-inline-ref mono">agent {e.agentId.slice(0, 10)}</span>}
                      </span>
                      <span className="run-timeline-kind mono">{e.kind}</span>
                    </li>
                  ))}
                </ol>
              )}
            </section>
          </div>
        )}
      </div>
    </div>
  );
}
