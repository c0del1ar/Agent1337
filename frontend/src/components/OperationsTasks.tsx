import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { taskList, workspaceList, type TaskDTO, type WorkspaceEntry } from "../lib/wails";
import { useChatStore } from "../stores/chatStore";
import {
  applyTaskHydration,
  beginTaskHydration,
  useTaskStore,
} from "../stores/taskStore";
import { errorText } from "../stores/toastStore";
import { statusLabel, statusPillClass, toolDisplayName } from "./TaskCard";
import { AlertTriangleIcon, ChevronDownIcon, RotateCcwIcon, SearchIcon } from "./icons";

export interface OperationsTasksProps {
  onOpenTask: (taskId: string) => void;
  onOpenRun?: (runId: string) => void;
}

const STATUS_OPTIONS: { value: string; label: string }[] = [
  { value: "", label: "All statuses" },
  { value: "active", label: "Active" },
  { value: "pending_confirmation", label: "Needs approval" },
  { value: "paused", label: "Paused" },
  { value: "completed", label: "Completed" },
  { value: "completed_with_errors", label: "Done with errors" },
  { value: "failed", label: "Failed" },
  { value: "canceled", label: "Canceled" },
];

const ACTIVE_STATUSES = new Set(["queued", "running", "canceling"]);

function fmtDate(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString(undefined, { month: "short", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

export function OperationsTasks({ onOpenTask, onOpenRun }: OperationsTasksProps) {
  const tasks = useTaskStore((s) => s.tasks);
  const order = useTaskStore((s) => s.order);
  const conversations = useChatStore((s) => s.conversations);
  const mountedRef = useRef(true);
  const refreshReqRef = useRef(0);
  const [projects, setProjects] = useState<WorkspaceEntry[]>([]);
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [projectFilter, setProjectFilter] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let alive = true;
    mountedRef.current = true;
    workspaceList()
      .then((list) => {
        if (alive) setProjects(list);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
      mountedRef.current = false;
      refreshReqRef.current += 1;
    };
  }, []);

  const convById = useMemo(() => {
    const map = new Map<string, { title: string; workspaceId?: string }>();
    for (const c of conversations) map.set(c.id, { title: c.title, workspaceId: c.workspaceId });
    return map;
  }, [conversations]);
  const projectNames = useMemo(() => {
    const map = new Map<string, string>();
    for (const p of projects) map.set(p.id, p.name);
    return map;
  }, [projects]);

  const refresh = useCallback(async () => {
    const reqId = ++refreshReqRef.current;
    const checkpoint = beginTaskHydration();
    setLoading(true);
    setError("");
    try {
      const list = await taskList();
      if (!mountedRef.current || refreshReqRef.current !== reqId) return;
      applyTaskHydration(list, checkpoint);
    } catch (err) {
      if (!mountedRef.current || refreshReqRef.current !== reqId) return;
      setError(errorText(err));
    } finally {
      if (mountedRef.current && refreshReqRef.current === reqId) {
        setLoading(false);
      }
    }
  }, []);

  const allTasks = useMemo(() => {
    const seen = new Set<string>();
    const out: TaskDTO[] = [];
    for (const id of order) {
      const t = tasks[id];
      if (t && !seen.has(id)) {
        seen.add(id);
        out.push(t);
      }
    }
    for (const t of Object.values(tasks)) {
      if (!seen.has(t.id)) out.push(t);
    }
    return out;
  }, [order, tasks]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return allTasks.filter((t) => {
      const conv = t.conversationId ? convById.get(t.conversationId) : undefined;
      const projectId = t.projectId ?? conv?.workspaceId ?? "";
      if (statusFilter === "active") {
        if (!ACTIVE_STATUSES.has(t.status)) return false;
      } else if (statusFilter && t.status !== statusFilter) {
        return false;
      }
      if (projectFilter && projectId !== projectFilter) return false;
      if (!q) return true;
      return (
        t.tool.toLowerCase().includes(q) ||
        t.id.toLowerCase().includes(q) ||
        (t.runId ?? "").toLowerCase().includes(q) ||
        (conv?.title ?? "").toLowerCase().includes(q) ||
        (projectNames.get(projectId) ?? "").toLowerCase().includes(q)
      );
    });
  }, [allTasks, convById, projectFilter, projectNames, query, statusFilter]);

  return (
    <div className="ops-panel">
      <div className="ops-panel-head">
        <div>
          <div className="section-label">Tasks</div>
          <p className="project-panel-sub">
            Recent deterministic tool invocations recorded by the task manager, including their
            Run, approval gate, and real status. Open a task for logs, results, and artifacts.
          </p>
        </div>
        <span className="mono ops-count">{filtered.length}{filtered.length !== allTasks.length ? ` of ${allTasks.length}` : ""}</span>
      </div>

      <div className="runs-toolbar">
        <div className="runs-search">
          <SearchIcon size={13} />
          <input
            className="input"
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search tasks, tools, Run IDs, chats…"
            aria-label="Search tasks"
          />
        </div>
        <div className="runs-filters">
          <span className="pp-select-control">
            <select
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
              aria-label="Filter tasks by status"
            >
              {STATUS_OPTIONS.map((o) => (
                <option key={o.value} value={o.value}>{o.label}</option>
              ))}
            </select>
            <ChevronDownIcon size={12} />
          </span>
          <span className="pp-select-control">
            <select
              value={projectFilter}
              onChange={(e) => setProjectFilter(e.target.value)}
              aria-label="Filter tasks by project"
            >
              <option value="">All projects</option>
              {projects.map((p) => (
                <option key={p.id} value={p.id}>{p.name}</option>
              ))}
            </select>
            <ChevronDownIcon size={12} />
          </span>
          <button type="button" className="icon-btn" onClick={() => void refresh()} title="Refresh tasks" aria-label="Refresh tasks">
            <RotateCcwIcon size={13} />
          </button>
        </div>
      </div>

      {loading && <p className="runs-muted" role="status">Refreshing tasks…</p>}
      {error && (
        <div className="project-inline-error" role="alert">
          <AlertTriangleIcon size={13} /> {error}
        </div>
      )}

      {filtered.length === 0 ? (
        <div className="runs-empty">
          <strong>{allTasks.length === 0 ? "No tasks recorded yet" : "No matching tasks"}</strong>
          <p>
            {allTasks.length === 0
              ? "Tasks appear when a Run invokes a deterministic tool or a Playbook step executes."
              : "Adjust the search or filters to inspect other tasks."}
          </p>
        </div>
      ) : (
        <ul className="ops-list">
          {filtered.map((t) => {
            const conv = t.conversationId ? convById.get(t.conversationId) : undefined;
            const projectId = t.projectId ?? conv?.workspaceId ?? "";
            const paramCount = t.params ? Object.keys(t.params).length : 0;
            return (
              <li key={t.id} className="ops-row">
                <div className="ops-row-main">
                  <div className="ops-row-top">
                    <span className="run-entity-title">{toolDisplayName(t.tool)}</span>
                    <span className={statusPillClass(t.status)}>
                      <span className="pill-dot" />
                      {statusLabel(t.status)}
                    </span>
                    {t.status === "pending_confirmation" && !t.gateDecision && (
                      <span className="pill pill--warn">Needs approval</span>
                    )}
                    {t.gateDecision && (
                      <span className={`pill ${t.gateDecision === "approved" ? "pill--ok" : "pill--error"}`}>
                        gate {t.gateDecision}
                      </span>
                    )}
                  </div>
                  <div className="ops-row-meta mono">
                    <span>{t.id}</span>
                    {conv?.title && <span>· {conv.title}</span>}
                    {projectId && <span>· {projectNames.get(projectId) ?? projectId}</span>}
                    {paramCount > 0 && <span>· {paramCount} param{paramCount === 1 ? "" : "s"}</span>}
                  </div>
                </div>
                <div className="ops-row-side">
                  <span className="mono ops-row-time">{fmtDate(t.createdAt)}</span>
                  <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenTask(t.id)}>
                    Open task
                  </button>
                  {t.runId && onOpenRun && (
                    <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenRun(t.runId!)}>
                      Open run
                    </button>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
