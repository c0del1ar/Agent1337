import { useCallback, useEffect, useMemo, useState } from "react";
import { agentListRecent, type AgentInfo } from "../lib/wails";
import { useRunStore } from "../stores/runStore";
import { errorText } from "../stores/toastStore";
import { AlertTriangleIcon, ChevronDownIcon, RotateCcwIcon, SearchIcon } from "./icons";

export interface OperationsAgentsProps {
  onOpenRun?: (runId: string) => void;
  onOpenConversation?: (convId: string) => void;
}

function fmtDate(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString(undefined, { month: "short", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

function agentPill(status: string): string {
  switch (status) {
    case "running":
    case "waiting":
    case "idle":
      return "pill pill--info";
    case "done":
      return "pill pill--ok";
    case "failed":
      return "pill pill--error";
    case "canceled":
      return "pill pill--muted";
    default:
      return "pill pill--muted";
  }
}

export function OperationsAgents({ onOpenRun, onOpenConversation }: OperationsAgentsProps) {
  const [agents, setAgents] = useState<AgentInfo[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [refreshTick, setRefreshTick] = useState(0);
  const agentRevision = useRunStore((s) => s.agentRevision);

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const list = await agentListRecent(200);
      setAgents(list);
    } catch (err) {
      setError(errorText(err));
      setAgents(null);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load, agentRevision, refreshTick]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (agents ?? []).filter((a) => {
      if (statusFilter && a.status !== statusFilter) return false;
      if (!q) return true;
      return (
        a.id.toLowerCase().includes(q) ||
        a.objective.toLowerCase().includes(q) ||
        a.role.toLowerCase().includes(q) ||
        (a.runId ?? "").toLowerCase().includes(q) ||
        (a.conversationId ?? "").toLowerCase().includes(q)
      );
    });
  }, [agents, query, statusFilter]);

  return (
    <div className="ops-panel pp-ops-agents">
      <div className="ops-panel-head">
        <div>
          <div className="section-label">Agents</div>
          <p className="project-panel-sub">
            Persisted orchestrator and worker rows from the existing multi-agent runtime. Objectives
            and statuses are shown as recorded; link back to their owning Run.
          </p>
        </div>
        <span className="mono ops-count">{filtered.length}{agents && filtered.length !== agents.length ? ` of ${agents.length}` : ""}</span>
      </div>

      <div className="runs-toolbar">
        <div className="runs-search">
          <SearchIcon size={13} />
          <input
            className="input"
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search agents, goals, Run IDs…"
            aria-label="Search agents"
          />
        </div>
        <div className="runs-filters">
          <span className="pp-select-control">
            <select
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
              aria-label="Filter agents by status"
            >
              <option value="">All statuses</option>
              <option value="running">Running</option>
              <option value="waiting">Waiting</option>
              <option value="idle">Idle</option>
              <option value="done">Done</option>
              <option value="failed">Failed</option>
              <option value="canceled">Canceled</option>
            </select>
            <ChevronDownIcon size={12} />
          </span>
          <button type="button" className="icon-btn" onClick={() => setRefreshTick((v) => v + 1)} title="Refresh agents" aria-label="Refresh agents">
            <RotateCcwIcon size={13} />
          </button>
        </div>
      </div>

      {loading && <p className="runs-muted" role="status">Loading agents…</p>}
      {error && (
        <div className="project-inline-error project-inline-error--action" role="alert">
          <span className="project-inline-error-text">
            <AlertTriangleIcon size={13} /> Could not load agents. <span className="project-error-detail">{error}</span>
          </span>
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => setRefreshTick((v) => v + 1)}>
            Retry
          </button>
        </div>
      )}

      {!loading && !error && agents && filtered.length === 0 && (
        <div className="runs-empty">
          <strong>{agents.length === 0 ? "No agents recorded yet" : "No matching agents"}</strong>
          <p>
            {agents.length === 0
              ? "Orchestrator and helper agent rows appear once a Run begins executing."
              : "Adjust the search or status filter to inspect other persisted agents."}
          </p>
        </div>
      )}

      {filtered.length > 0 && (
        <ul className="ops-list">
          {filtered.map((a) => (
            <li key={a.id} className="ops-row pp-agent-row">
              <div className="ops-row-main">
                <div className="ops-row-top">
                  <span className={`pp-status-node pp-status-node--${a.status === "running" || a.status === "waiting" ? "info" : a.status === "done" ? "ok" : a.status === "failed" ? "error" : a.status === "idle" ? "warn" : "muted"}`} aria-hidden="true" />
                  <span className="run-entity-title">{a.role || "agent"}</span>
                  <span className={agentPill(a.status)}>
                    <span className="pill-dot" />
                    {a.status}
                  </span>
                  <span className="mono ops-id">{a.id}</span>
                </div>
                <p className="agent-objective-line">{a.objective}</p>
                <div className="ops-row-meta mono">
                  {a.runId && <span>Run {a.runId}</span>}
                  {a.conversationId && <span>· Chat {a.conversationId}</span>}
                  {a.parentId && <span>· Parent {a.parentId.slice(0, 10)}</span>}
                  <span>· {fmtDate(a.createdAt)}</span>
                  {a.finishedAt && <span>→ {fmtDate(a.finishedAt)}</span>}
                </div>
                {a.failReason && <div className="ops-row-error">Failure: {a.failReason}</div>}
                {a.result && (
                  <details className="ops-agent-result">
                    <summary>Result preview</summary>
                    <pre className="mono">{a.result}</pre>
                  </details>
                )}
              </div>
              <div className="ops-row-side">
                {a.runId && onOpenRun && (
                  <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenRun(a.runId!)}>
                    Open run
                  </button>
                )}
                {a.conversationId && onOpenConversation && (
                  <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenConversation(a.conversationId)}>
                    Open chat
                  </button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
