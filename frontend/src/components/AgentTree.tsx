/**
 * AgentTree — panel pohon multi-agent (PLAN/11 §4): orchestrator → worker,
 * status live per agen, tombol cancel per node (cancel-tree).
 * Data dari agentStore (event agent:update + hydrate AgentList).
 */

import { useEffect, useMemo, useState } from "react";
import { agentCancel, type AgentInfo, type AgentStatus } from "../lib/wails";
import { useAgentStore } from "../stores/agentStore";

const STATUS_CLASS: Record<AgentStatus, string> = {
  idle: "agent-dot--idle",
  running: "agent-dot--running",
  waiting: "agent-dot--running",
  done: "agent-dot--done",
  failed: "agent-dot--failed",
  canceled: "agent-dot--canceled",
};

const STATUS_LABEL: Record<AgentStatus, string> = {
  idle: "idle",
  running: "running",
  waiting: "waiting",
  done: "done",
  failed: "failed",
  canceled: "canceled",
};

function elapsed(a: AgentInfo, now: number): string {
  const end = a.finishedAt ?? now;
  const secs = Math.max(0, Math.floor(end - a.createdAt));
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m${secs % 60 ? ` ${secs % 60}s` : ""}`;
  return `${Math.floor(mins / 60)}h${mins % 60}m`;
}

function AgentRow({
  agent,
  depth,
  now,
  children,
}: {
  agent: AgentInfo;
  depth: number;
  now: number;
  children?: React.ReactNode;
}) {
  const [cancelError, setCancelError] = useState<string | null>(null);
  const terminal = agent.status === "done" || agent.status === "failed" || agent.status === "canceled";
  const isOrchestrator = agent.role === "orchestrator";

  const onCancel = () => {
    setCancelError(null);
    agentCancel(agent.id).catch((err) => setCancelError(String(err)));
  };

  return (
    <div>
      <div
        className={`agent-row${terminal ? " agent-row--terminal" : ""}`}
        style={{ marginLeft: depth * 18 }}
        title={`${agent.objective}${agent.failReason ? `\n\n${agent.failReason}` : ""}`}
      >
        <span className={`agent-dot ${STATUS_CLASS[agent.status]}`} aria-label={STATUS_LABEL[agent.status]} />
        <span className="agent-role mono">{isOrchestrator ? "orchestrator" : agent.role || "worker"}</span>
        <span className="agent-objective">{agent.objective}</span>
        <span className="agent-meta mono">
          {terminal ? elapsed(agent, now) : `${elapsed(agent, now)} · ${STATUS_LABEL[agent.status]}`}
        </span>
        {!terminal && (
          <button
            className="agent-cancel"
            onClick={onCancel}
            title="Cancel this agent and its whole subtree"
            aria-label={`Cancel agent ${agent.id}`}
          >
            ✕
          </button>
        )}
      </div>
      {cancelError && <div className="agent-row-error">{cancelError}</div>}
      {children}
    </div>
  );
}

function TreeNode({ agent, depth, now }: { agent: AgentInfo; depth: number; now: number }) {
  const agents = useAgentStore((s) => s.agents);
  const kids = useMemo(
    () =>
      Object.values(agents)
        .filter((a) => a.parentId === agent.id)
        .sort((a, b) => a.createdAt - b.createdAt),
    [agents, agent.id],
  );
  return (
    <AgentRow agent={agent} depth={depth} now={now}>
      {kids.map((k) => (
        <TreeNode key={k.id} agent={k} depth={depth + 1} now={now} />
      ))}
    </AgentRow>
  );
}

export function AgentTree() {
  const agents = useAgentStore((s) => s.agents);
  const order = useAgentStore((s) => s.order);
  const [now, setNow] = useState(() => Math.floor(Date.now() / 1000));
  const [collapsed, setCollapsed] = useState(false);

  // Ticker untuk elapsed worker yang masih jalan (1 Hz cukup).
  useEffect(() => {
    const t = setInterval(() => setNow(Math.floor(Date.now() / 1000)), 1000);
    return () => clearInterval(t);
  }, []);

  const list = order.map((id) => agents[id]).filter(Boolean);
  if (list.length === 0) return null;

  const active = list.filter((a) => !terminal(a)).length;
  const roots = list.filter((a) => !a.parentId);

  return (
    <section className="agent-tree" aria-label="Agent tree">
      <button className="agent-tree-header" onClick={() => setCollapsed((c) => !c)}>
        <span className="agent-tree-title">Agents</span>
        <span className="agent-tree-count mono">
          {active > 0 ? `${active} active` : `${list.length} finished`}
        </span>
        <span className="agent-tree-caret">{collapsed ? "▸" : "▾"}</span>
      </button>
      {!collapsed && (
        <div className="agent-tree-body">
          {roots.map((a) => (
            <TreeNode key={a.id} agent={a} depth={0} now={now} />
          ))}
        </div>
      )}
    </section>
  );
}

function terminal(a: AgentInfo): boolean {
  return a.status === "done" || a.status === "failed" || a.status === "canceled";
}
