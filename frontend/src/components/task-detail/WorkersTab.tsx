import { useEffect, useMemo, useState } from "react";
import { UsersIcon, XIcon } from "../icons";
import { agentCancel } from "../../lib/wails";
import { useAgentStore } from "../../stores/agentStore";
import { useDocumentVisible } from "../../lib/visibility";
import { elapsedSecs } from "./format";

// WorkersTab — multi-agent orchestrator & workers fan-out view (PLAN/06 §6).
// Concurrency made visible (X of Y finished), orchestrator as parent,
// isolated worker failures, and per-worker actions.
export function WorkersTab({ conversationId }: { conversationId?: string }) {
  const agents = useAgentStore((s) => s.agents);
  const [now, setNow] = useState(() => Math.floor(Date.now() / 1000));
  const [filter, setFilter] = useState<"all" | "active" | "finished" | "failed">("all");
  const visible = useDocumentVisible();

  useEffect(() => {
    if (!visible) return;
    setNow(Math.floor(Date.now() / 1000));
    const t = setInterval(() => setNow(Math.floor(Date.now() / 1000)), 1000);
    return () => clearInterval(t);
  }, [visible]);

  const convAgents = useMemo(() => {
    if (!conversationId) return [];
    return Object.values(agents)
      .filter((a) => a.conversationId === conversationId)
      .sort((a, b) => a.createdAt - b.createdAt);
  }, [agents, conversationId]);

  const coordinators = convAgents.filter((a) => a.role === "orchestrator" || !a.parentId);
  const coordinatorIds = new Set(coordinators.map((a) => a.id));
  const workers = convAgents.filter((a) => !coordinatorIds.has(a.id));

  const total = workers.length;
  const finished = workers.filter(
    (w) => w.status === "done" || w.status === "failed" || w.status === "canceled",
  ).length;
  const running = workers.filter(
    (w) => w.status === "running" || w.status === "waiting" || w.status === "idle",
  ).length;
  const failed = workers.filter((w) => w.status === "failed").length;

  const filteredWorkers = useMemo(() => {
    switch (filter) {
      case "active":
        return workers.filter(
          (w) => w.status === "running" || w.status === "waiting" || w.status === "idle",
        );
      case "finished":
        return workers.filter(
          (w) => w.status === "done" || w.status === "failed" || w.status === "canceled",
        );
      case "failed":
        return workers.filter((w) => w.status === "failed");
      default:
        return workers;
    }
  }, [workers, filter]);

  if (convAgents.length === 0) {
    return (
      <div className="drawer-section">
        <div className="drawer-empty-state">
          <span className="drawer-empty-icon" aria-hidden="true">
            <UsersIcon size={18} />
          </span>
          <p className="text-muted">
            <strong>No helper agents in this chat yet.</strong>
            <br />
            When the assistant splits work across multiple agents, their progress shows up here.
          </p>
        </div>
      </div>
    );
  }

  const pct = total > 0 ? Math.round((finished / total) * 100) : 0;

  const agentStatusLabel = (status: string) => {
    switch (status) {
      case "running":
        return "working";
      case "waiting":
        return "waiting";
      case "idle":
        return "ready";
      case "done":
        return "finished";
      case "failed":
        return "failed";
      case "canceled":
        return "stopped";
      default:
        return status;
    }
  };

  return (
    <div className="drawer-section drawer-workers">
      <div className="workers-concurrency-card">
        <div className="workers-concurrency-stats">
          <span className="workers-concurrency-title">
            {total === 0
              ? "No helper agents were needed"
              : `${finished} of ${total} helper${total === 1 ? "" : "s"} finished`}
          </span>
          <span className="mono text-muted text-xs">
            {total === 0
              ? "the coordinator handled this run alone"
              : `${running} working · ${failed} failed`}
          </span>
        </div>
        <div className="progress-track" style={{ marginTop: 8 }}>
          <div className="progress-fill" style={{ width: `${pct}%` }} />
        </div>
      </div>

      {coordinators.length > 0 && (
        <div className="orchestrator-card">
          <div className="orchestrator-head">
            <span className="agent-role mono">
              coordinator{coordinators.length > 1 ? `s (${coordinators.length})` : ""}
            </span>
            <span
              className={`pill ${
                coordinators.every((c) => c.status === "done")
                  ? "pill--ok"
                  : coordinators.some((c) => c.status === "failed")
                    ? "pill--error"
                    : "pill--info"
              }`}
            >
              <span className="pill-dot" />
              {coordinators.every((c) => c.status === "done")
                ? "finished"
                : coordinators.some((c) => c.status === "running")
                  ? "working"
                  : agentStatusLabel(coordinators[0].status)}
            </span>
            <span className="mono text-muted text-xs" style={{ marginLeft: "auto" }}>
              {elapsedSecs(coordinators[0].createdAt, coordinators[0].finishedAt, now)}
            </span>
          </div>
          {coordinators.map((c) => (
            <div key={c.id} className="orchestrator-obj">
              {c.objective}
            </div>
          ))}
          <p className="workers-explainer">
            The coordinator splits the job into smaller pieces and hands them to the helpers below.
          </p>
        </div>
      )}

      <div className="workers-toolbar">
        <span className="section-label">
          {total === 0
            ? "Coordinator"
            : `Helpers (${filteredWorkers.length}${filter !== "all" ? ` of ${total}` : ""})`}
        </span>
        <div className="spacer" />
        {total > 0 && (
          <div className="workers-filter-btns">
            {(["all", "active", "finished", "failed"] as const).map((mode) => (
              <button
                key={mode}
                className={`btn btn--ghost ${filter === mode ? "btn--filter-active" : ""}`}
                onClick={() => setFilter(mode)}
                style={{ fontSize: 11, padding: "2px 8px" }}
                title={
                  mode === "all"
                    ? "Show every agent"
                    : mode === "active"
                      ? "Show agents that are still working"
                      : mode === "finished"
                        ? "Show agents that already finished"
                        : "Show only agents that failed"
                }
              >
                {mode}
              </button>
            ))}
          </div>
        )}
      </div>

      <div className="workers-list">
        {filteredWorkers.map((w) => {
          const isTerminal =
            w.status === "done" || w.status === "failed" || w.status === "canceled";
          return (
            <div key={w.id} className={`worker-item worker-item--${w.status}`}>
              <div className="worker-item-head">
                <span
                  className={`dot-status dot-status--${
                    w.status === "done"
                      ? "completed"
                      : w.status === "failed"
                        ? "failed"
                        : w.status === "canceled"
                          ? "canceled"
                          : "running"
                  }`}
                />
                <span className="agent-role mono">{w.role || "worker"}</span>
                <span
                  className={`pill ${
                    w.status === "done"
                      ? "pill--ok"
                      : w.status === "failed"
                        ? "pill--error"
                        : w.status === "canceled"
                          ? "pill--muted"
                          : "pill--info"
                  }`}
                >
                  {agentStatusLabel(w.status)}
                </span>
                <span className="mono text-muted text-xs" style={{ marginLeft: "auto" }}>
                  {elapsedSecs(w.createdAt, w.finishedAt, now)}
                </span>
                {!isTerminal && (
                  <button
                    className="icon-btn"
                    onClick={() => agentCancel(w.id).catch(() => undefined)}
                    title={`Stop agent ${w.id}`}
                    aria-label={`Cancel worker ${w.id}`}
                    style={{ width: 22, height: 22 }}
                  >
                    <XIcon size={12} />
                  </button>
                )}
              </div>
              <div className="worker-item-obj">{w.objective}</div>
              {w.status === "failed" && w.failReason && (
                <div className="worker-item-error mono text-xs">{w.failReason}</div>
              )}
              {w.result && (
                <div className="worker-item-result mono text-xs">
                  <span className="text-muted">Result: </span>
                  {w.result}
                </div>
              )}
            </div>
          );
        })}
        {filteredWorkers.length === 0 && (
          <p className="text-muted" style={{ padding: "8px 0" }}>
            {total === 0
              ? "This run did not need helper agents — the coordinator completed it directly."
              : "No agents match this filter."}
          </p>
        )}
      </div>
    </div>
  );
}
