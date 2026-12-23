/**
 * AgentTree — Interactive Multi-Agent DAG & Delegation Inspector (PLAN/11 §4):
 * Orchestrator → Sub-workers hierarchy, live status, token/elapsed indicators,
 * expandable results/failure inspection, and per-worker subtree cancellation.
 */

import { useCallback, useEffect, useMemo, useState } from "react";
import { agentCancel, type AgentInfo, type AgentStatus } from "../lib/wails";
import { useDocumentVisible } from "../lib/visibility";
import { useAgentStore } from "../stores/agentStore";

const STATUS_CLASS: Record<AgentStatus, string> = {
  idle: "agent-dot--idle",
  running: "agent-dot--running",
  waiting: "agent-dot--waiting",
  done: "agent-dot--done",
  failed: "agent-dot--failed",
  canceled: "agent-dot--canceled",
};

const STATUS_LABEL: Record<AgentStatus, string> = {
  idle: "Idle",
  running: "Running",
  waiting: "Waiting",
  done: "Done",
  failed: "Failed",
  canceled: "Canceled",
};

function elapsed(a: AgentInfo, now: number): string {
  const end = a.finishedAt ?? now;
  const secs = Math.max(0, Math.floor(end - a.createdAt));
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m${secs % 60 ? ` ${secs % 60}s` : ""}`;
  return `${Math.floor(mins / 60)}h${mins % 60}m`;
}

function terminal(a: AgentInfo): boolean {
  return a.status === "done" || a.status === "failed" || a.status === "canceled";
}

interface AgentNodeProps {
  agent: AgentInfo;
  depth: number;
  now: number;
  isLastChild?: boolean;
  onOpenRun?: (runId: string) => void;
}

function AgentCard({ agent, depth, now, isLastChild = false, onOpenRun }: AgentNodeProps) {
  const agents = useAgentStore((s) => s.agents);
  const [expanded, setExpanded] = useState(false);
  const [cancelError, setCancelError] = useState<string | null>(null);
  const [canceling, setCanceling] = useState(false);
  const [copied, setCopied] = useState(false);

  const isTerminal = terminal(agent);
  const isOrchestrator = agent.role === "orchestrator";

  // Find child workers
  const children = useMemo(
    () =>
      Object.values(agents)
        .filter((a) => a.parentId === agent.id)
        .sort((a, b) => a.createdAt - b.createdAt),
    [agents, agent.id]
  );

  const onCancel = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      setCancelError(null);
      setCanceling(true);
      agentCancel(agent.id)
        .catch((err) => setCancelError(String(err).replace(/^Error:\s*/, "")))
        .finally(() => setCanceling(false));
    },
    [agent.id]
  );

  const copyObjective = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      navigator.clipboard?.writeText(agent.objective).then(() => {
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
      });
    },
    [agent.objective]
  );

  return (
    <div className={`agent-dag-item ${depth > 0 ? "agent-dag-child" : ""}`}>
      <div
        className={`agent-card ${isTerminal ? "agent-card--terminal" : "agent-card--active"} ${
          expanded ? "is-expanded" : ""
        }`}
        style={{ marginLeft: depth > 0 ? depth * 16 : 0 }}
        onClick={() => setExpanded((v) => !v)}
        role="button"
        tabIndex={0}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            setExpanded((v) => !v);
          }
        }}
        aria-expanded={expanded}
        aria-label={`Agent ${agent.role || "worker"} ${agent.id}`}
      >
        <div className="agent-card-row">
          {/* Hierarchy Connector Guide */}
          {depth > 0 && <span className="agent-branch-connector" aria-hidden="true">└─</span>}

          {/* Status Indicator Dot */}
          <span
            className={`agent-dot ${STATUS_CLASS[agent.status]}`}
            aria-label={STATUS_LABEL[agent.status]}
          />

          {/* Role Badge */}
          <span
            className={`agent-role-badge ${
              isOrchestrator ? "agent-role-badge--orchestrator" : "agent-role-badge--worker"
            } mono`}
          >
            {isOrchestrator ? "⚡ Orchestrator" : `🤖 ${agent.role || "Worker"}`}
          </span>

          {/* Agent Short ID */}
          <span className="agent-short-id mono">#{agent.id.slice(0, 6)}</span>

          {/* Objective Preview */}
          <span className="agent-objective-text" title={agent.objective}>
            {agent.objective}
          </span>

          {/* Elapsed Runtime & Status Badge */}
          <span className="agent-elapsed mono" title={`Started at ${new Date(agent.createdAt * 1000).toLocaleTimeString()}`}>
            {elapsed(agent, now)}
          </span>

          <span className={`agent-status-pill agent-status-pill--${agent.status}`}>
            {STATUS_LABEL[agent.status]}
          </span>

          {/* Cancel button if running */}
          {!isTerminal && (
            <button
              type="button"
              className="agent-cancel-btn"
              onClick={onCancel}
              disabled={canceling}
              title="Cancel this agent and its delegated sub-workers"
              aria-label={`Cancel agent ${agent.id}`}
            >
              {canceling ? "…" : "✕"}
            </button>
          )}

          <span className="agent-caret" aria-hidden="true">
            {expanded ? "▾" : "▸"}
          </span>
        </div>

        {/* Expandable Inspection Drawer */}
        {expanded && (
          <div className="agent-card-detail" onClick={(e) => e.stopPropagation()}>
            <div className="agent-detail-section">
              <span className="agent-detail-label">Full Objective</span>
              <div className="agent-detail-text">
                {agent.objective}
                <button
                  type="button"
                  className="agent-detail-copy-btn"
                  onClick={copyObjective}
                  title="Copy objective"
                >
                  {copied ? "Copied!" : "Copy"}
                </button>
              </div>
            </div>

            {agent.result && (
              <div className="agent-detail-section">
                <span className="agent-detail-label">Execution Result</span>
                <pre className="agent-detail-pre mono">{agent.result}</pre>
              </div>
            )}

            {agent.failReason && (
              <div className="agent-detail-section">
                <span className="agent-detail-label text-error">Failure Reason</span>
                <div className="agent-detail-error">{agent.failReason}</div>
              </div>
            )}

            <div className="agent-detail-footer mono">
              <span>ID: {agent.id}</span>
              {agent.runId && <span>Run: {agent.runId.slice(0, 14)}</span>}
              {agent.parentId && <span>Parent: #{agent.parentId.slice(0, 6)}</span>}
              {children.length > 0 && <span>Sub-workers: {children.length}</span>}
              {agent.runId && onOpenRun && (
                <button
                  type="button"
                  className="agent-detail-copy-btn"
                  onClick={(e) => {
                    e.stopPropagation();
                    onOpenRun(agent.runId!);
                  }}
                  title="Open this agent's Run in Operations"
                >
                  Open run
                </button>
              )}
            </div>
          </div>
        )}

        {cancelError && <div className="agent-row-error">{cancelError}</div>}
      </div>

      {/* Render delegated child agents recursively */}
      {children.length > 0 && (
        <div className="agent-children-list">
          {children.map((child, idx) => (
            <AgentCard
              key={child.id}
              agent={child}
              depth={depth + 1}
              now={now}
              isLastChild={idx === children.length - 1}
              onOpenRun={onOpenRun}
            />
          ))}
        </div>
      )}
    </div>
  );
}

export function AgentTree({ onOpenRun }: { onOpenRun?: (runId: string) => void } = {}) {
  const agents = useAgentStore((s) => s.agents);
  const order = useAgentStore((s) => s.order);
  const [now, setNow] = useState(() => Math.floor(Date.now() / 1000));
  const [collapsed, setCollapsed] = useState(false);
  const visible = useDocumentVisible();

  // 1 Hz ticker for elapsed timers — hanya saat jendela terlihat: ticker
  // yang tidak ada yang lihat hanya membangunkan main thread.
  useEffect(() => {
    if (!visible) return;
    setNow(Math.floor(Date.now() / 1000));
    const t = setInterval(() => setNow(Math.floor(Date.now() / 1000)), 1000);
    return () => clearInterval(t);
  }, [visible]);

  const list = order.map((id) => agents[id]).filter(Boolean);
  if (list.length === 0) return null;

  const activeCount = list.filter((a) => !terminal(a)).length;
  const roots = list.filter((a) => !a.parentId);

  return (
    <section className="agent-tree pp-agent-graph" aria-label="Agent delegation hierarchy">
      <div className="agent-tree-header" onClick={() => setCollapsed((c) => !c)} role="button" tabIndex={0}>
        <div className="agent-tree-title-group">
          <span className="agent-tree-title">Multi-Agent DAG</span>
          <span className="agent-tree-count mono">
            {activeCount > 0 ? (
              <span className="agent-tree-count-active">
                <span className="agent-pulse-dot" />
                {activeCount} active
              </span>
            ) : (
              `${list.length} completed`
            )}
          </span>
        </div>

        <span className="agent-tree-caret mono">{collapsed ? "▸" : "▾"}</span>
      </div>

      {!collapsed && (
        <div className="agent-tree-body">
          {roots.map((root, idx) => (
            <AgentCard
              key={root.id}
              agent={root}
              depth={0}
              now={now}
              isLastChild={idx === roots.length - 1}
              onOpenRun={onOpenRun}
            />
          ))}
        </div>
      )}
    </section>
  );
}
