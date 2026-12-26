import { useMemo, useState } from "react";
import { PauseIcon, PlugIcon, PlayIcon, XIcon } from "./icons";
import { taskCancel, taskPause, taskResume, type TaskDTO } from "../lib/wails";
import { useTaskStore } from "../stores/taskStore";
import {
  decideTaskGate,
  isGateDecisionFailure,
  isGateDecisionPending,
  type GateDecision,
} from "../app/security/gateDecisionCoordinator";
import { ElapsedTimer } from "./ElapsedTimer";

export function statusPillClass(status: TaskDTO["status"]): string {
  switch (status) {
    case "pending_confirmation":
      // Sengaja warn, bukan info: satu-satunya status yang butuh tindakan
      // user sebelum ada satu baris pun yang dieksekusi.
      return "pill pill--warn";
    case "running":
    case "queued":
      return "pill pill--info";
    case "canceling":
      return "pill pill--warn";
    case "paused":
      return "pill pill--warn";
    case "completed":
      return "pill pill--ok";
    case "completed_with_errors":
      return "pill pill--warn";
    case "failed":
      return "pill pill--error";
    case "canceled":
      return "pill pill--muted";
  }
}

export function statusLabel(status?: TaskDTO["status"] | string): string {
  if (!status) return "";
  switch (status) {
    case "pending_confirmation":
      return "Needs approval";
    case "queued":
      return "Queued";
    case "running":
      return "Running";
    case "canceling":
      return "Canceling";
    case "paused":
      return "Paused";
    case "completed":
      return "Completed";
    case "completed_with_errors":
      return "Done (errors)";
    case "failed":
      return "Failed";
    case "canceled":
      return "Canceled";
    default:
      return String(status);
  }
}

export function trafficDotClass(status?: TaskDTO["status"] | string): string {
  switch (status) {
    case "completed":
      return "traffic-dot--ok";
    case "running":
    case "queued":
      return "traffic-dot--info";
    case "pending_confirmation":
    case "canceling":
    case "paused":
    case "completed_with_errors":
      return "traffic-dot--warn";
    case "failed":
      return "traffic-dot--err";
    default:
      return "";
  }
}

export function TaskTrafficLights({ status }: { status?: TaskDTO["status"] | string }) {
  const isErr = status === "failed" || status === "canceled";
  const isWarn =
    status === "pending_confirmation" ||
    status === "canceling" ||
    status === "paused" ||
    status === "completed_with_errors";
  const isOk = status === "completed";
  const isRun = status === "running" || status === "queued";

  return (
    <div className={`traffic-lights traffic-lights--${status || "idle"}`} aria-hidden="true">
      <span
        className={`traffic-dot traffic-dot--red ${isErr ? "is-active traffic-dot--err" : ""}`}
        title={isErr ? `Status: ${status}` : "Cancel/Error"}
      />
      <span
        className={`traffic-dot traffic-dot--amber ${isWarn ? "is-active traffic-dot--warn" : ""}`}
        title={isWarn ? `Status: ${status}` : "Pause/Warning"}
      />
      <span
        className={`traffic-dot traffic-dot--green ${
          isRun
            ? "is-active is-pulsing traffic-dot--info"
            : isOk
            ? "is-active traffic-dot--ok"
            : ""
        }`}
        title={isRun ? "Running" : isOk ? "Completed" : "Active"}
      />
    </div>
  );
}

export interface TaskCardProps {
  task: TaskDTO;
  activity: { seq: number; level: string; msg: string }[];
  onDetails: (taskId: string) => void;
}

function titleCaseWords(s: string): string {
  return s
    .split("_")
    .filter(Boolean)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(" ");
}

/**
 * Tool display name: discover_hosts → Discover Hosts.
 * MCP (mcp_<server>__<tool>) jangan dipecah underscore mentah — itu yang
 * dulu menghasilkan "Mcp Burp Burp Scan". Server cukup disebut bila nama
 * tool-nya tidak sudah mengandung nama server.
 */
export function toolDisplayName(tool?: string | null): string {
  if (!tool || typeof tool !== "string") return "Task";
  if (tool.startsWith("mcp_")) {
    const sep = tool.indexOf("__");
    // "mcp__x" → sep=3, server kosong; sep<3/-1 bukan format mcp_server__tool.
    if (sep >= 3) {
      const server = tool.slice(4, sep);
      const mcpTool = tool.slice(sep + 2);
      const prettyTool = titleCaseWords(mcpTool);
      if (!prettyTool) return "Task";
      if (server && !mcpTool.toLowerCase().startsWith(server.toLowerCase())) {
        return `${titleCaseWords(server)} · ${prettyTool}`;
      }
      return prettyTool;
    }
  }
  return titleCaseWords(tool) || "Task";
}

function paramSummary(task: TaskDTO): string {
  const p = task.params ?? {};
  const parts: string[] = [];
  const targets = p["targets"];
  if (Array.isArray(targets)) parts.push(`${targets.length} targets`);
  else if (typeof targets === "string") parts.push(String(targets));
  for (const key of ["method", "ports", "domain", "probe_port", "concurrency", "max_depth", "max_pages"]) {
    const v = p[key];
    if (v !== undefined && v !== "" && key !== "targets") {
      const label = key === "concurrency" ? "conc" : key === "max_depth" ? "depth" : key === "max_pages" ? "max pages" : key;
      parts.push(`${label} ${String(v)}`);
    }
  }
  if (p["screenshot"] === true) parts.push("screenshot");
  return parts.join(" · ");
}

function counterRow(task: TaskDTO): { label: string; cls: string; n: number }[] {
  const c = task.counters ?? {};
  const out: { label: string; cls: string; n: number }[] = [];
  for (const key of ["live", "open", "found", "responded", "grabbed", "pages", "screenshots", "links_total"]) {
    if (c[key] !== undefined) {
      out.push({ label: key.replace("_", " "), cls: "ok", n: c[key] });
    }
  }
  for (const key of ["no_response", "closed"]) {
    if (c[key] !== undefined) {
      out.push({ label: key.replace("_", " "), cls: "muted", n: c[key] });
    }
  }
  if (c["errors"] !== undefined) {
    out.push({ label: "errors", cls: "err", n: c["errors"] });
  }
  return out;
}

export function TaskCard({ task, activity, onDetails }: TaskCardProps) {
  const [gateBusy, setGateBusy] = useState<GateDecision | null>(null);
  const [gateError, setGateError] = useState<string | null>(null);
  const active = task.status === "running" || task.status === "canceling" || task.status === "queued";
  // pending_confirmation sengaja TIDAK `active`: task ini belum berjalan,
  // jadi menampilkan spinner "working…" akan berbohong tentang state.
  const awaiting = task.status === "pending_confirmation" && !task.gateDecision;
  const paused = task.status === "paused";
  const pct = task.total && task.total > 0 ? Math.round(((task.done ?? 0) / task.total) * 100) : null;
  const counters = counterRow(task);

  const onCancel = () => {
    taskCancel(task.id).catch(() => undefined);
  };

  const onTogglePause = () => {
    const call = paused ? taskResume : taskPause;
    call(task.id).catch(() => undefined);
  };

  const decideGate = async (decision: GateDecision) => {
    if (gateBusy || isGateDecisionPending(task.id)) return;
    setGateBusy(decision);
    setGateError(null);
    try {
      const outcome = await decideTaskGate(task.id, decision);
      if (isGateDecisionFailure(outcome)) {
        setGateError(
          `Could not ${decision === "approved" ? "approve" : "deny"} ${toolDisplayName(task.tool)} — ${outcome.error || "the backend did not respond"}.`,
        );
      }
    } finally {
      setGateBusy(null);
    }
  };

  const onApprove = () => void decideGate("approved");
  const onDeny = () => void decideGate("denied");

  return (
    <div className={`task-card mini-window-card ${active ? "task-card--active is-active-card" : ""}`} data-testid={`task-${task.id}`}>
      <div className="task-card-head mini-window-titlebar">
        <div style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
          <TaskTrafficLights status={task.status} />
          <span className="task-card-title">
            <PlugIcon size={14} />
            {toolDisplayName(task.tool)}
            {detectionBadge(task)}
          </span>
        </div>
        <div className="task-card-head-meta">
          <ElapsedTimer
            startedAt={task.startedAt}
            finishedAt={task.finishedAt}
            createdAt={task.createdAt}
            active={active}
          />
          <span className={statusPillClass(task.status)}>
            <span className="pill-dot" />
            {statusLabel(task.status)}
            {task.status === "completed_with_errors" && task.counters?.["errors"]
              ? ` (${task.counters["errors"]} error${task.counters["errors"] > 1 ? "s" : ""})`
              : ""}
            {task.status === "failed" && task.failReason ? ` (${task.failReason})` : ""}
          </span>
        </div>
      </div>

      {task.tool === "shell_run" ? (
        <div className="task-card-params mono">
          {String(task.params?.["command"] ?? "—")}
        </div>
      ) : (
        <div className="task-card-params mono">{paramSummary(task) || "—"}</div>
      )}

      {awaiting && (
        <div className="task-gate" role="alertdialog" aria-label="Confirmation required">
          <div className="task-gate-head">
            <span className="pill pill--warn">high risk</span>
            <span className="task-gate-reason">{task.gateReason || "—"}</span>
          </div>
          <div className="task-gate-body">
            This command will run with your user&apos;s permissions once you approve it.
            It is <strong>not</strong> sandboxed and is recorded in the audit log.
          </div>
          <div className="task-gate-actions">
            <button
              className="btn btn--primary"
              onClick={onApprove}
              disabled={gateBusy !== null}
              data-testid={`approve-${task.id}`}
              aria-label="Run anyway unconfined"
            >
              {gateBusy === "approved" ? "Approving…" : "Run anyway (unconfined)"}
            </button>
            <button
              className="btn btn--danger"
              onClick={onDeny}
              disabled={gateBusy !== null}
              data-testid={`deny-${task.id}`}
              aria-label="Deny and cancel task"
            >
              {gateBusy === "denied" ? "Denying…" : "Deny & Cancel task"}
            </button>
          </div>
          {gateError && (
            <div className="task-gate-error text-error text-xs" role="alert">
              {gateError}
            </div>
          )}
        </div>
      )}

      {task.gateDecision && (
        <div className="task-gate-resolved" role="status">
          <span className={task.gateDecision === "approved" ? "pill pill--ok" : "pill pill--error"}>
            {task.gateDecision === "approved" ? "✓ Gate approved by user" : "✗ Gate denied by user"}
          </span>
          {task.gateDecision === "denied" && task.failReason && (
            <span className="text-muted text-xs mono">({task.failReason})</span>
          )}
        </div>
      )}
      {gateError && !awaiting && (
        <div className="task-gate-error text-error text-xs" role="alert">
          {gateError}
        </div>
      )}

      {pct !== null ? (
        <div className="task-card-progress">
          <div className="progress-track">
            <div className="progress-fill" style={{ width: `${pct}%` }} />
          </div>
          <span className="mono progress-nums">
            {task.done} / {task.total}
          </span>
        </div>
      ) : (
        active && (
          <div className="task-card-progress">
            <div className="progress-track progress-track--indeterminate">
              <div className="progress-fill" />
            </div>
            <span className="progress-nums">working…</span>
          </div>
        )
      )}

      {counters.length > 0 && (
        <div className="task-card-counters">
          {counters.map((c) => (
            <span key={c.label} className={`counter counter--${c.cls}`}>
              {c.n.toLocaleString()} {c.label}
            </span>
          ))}
        </div>
      )}

      {activity.length > 0 && (
        <div className="task-card-activity">
          {activity.map((l) => (
            <div key={l.seq} className={`task-card-log mono task-log--${l.level}`}>
              {l.msg}
            </div>
          ))}
        </div>
      )}

      <div className="task-card-actions">
        <button className="btn btn--ghost" onClick={() => onDetails(task.id)}>
          Details
        </button>
        {(task.status === "running" || paused) && (
          <button className="btn btn--ghost" onClick={onTogglePause}>
            {paused ? <PlayIcon size={12} /> : <PauseIcon size={12} />}
            {paused ? "Resume" : "Pause"}
          </button>
        )}
        {(active || paused) && (
          <button
            className="btn btn--danger"
            onClick={onCancel}
            disabled={task.status === "canceling"}
          >
            <XIcon size={12} />
            {task.status === "canceling" ? "Canceling…" : "Cancel"}
          </button>
        )}
        {awaiting && (
          <span className="task-gate-hint">
            Nothing has run yet. Approval expires automatically.
          </span>
        )}
      </div>
    </div>
  );
}

function detectionBadge(task: TaskDTO) {
  switch (task.detection) {
    case "detected":
      return <span className="pill pill--ok" title={`rule: ${task.detectionRule || "—"}`}>✓ detected</span>;
    case "not_detected":
      return <span className="pill pill--error">✗ not detected</span>;
    case "unknown":
      return <span className="pill pill--muted">? unknown</span>;
    default:
      return null;
  }
}

export function TaskCardsArea({ onDetails }: { onDetails: (id: string) => void }) {
  // PENTING (zustand v5): selector harus referensi stabil — turunkan
  // array di useMemo, bukan di dalam selector (getSnapshot loop).
  const order = useTaskStore((s) => s.order);
  const tasksMap = useTaskStore((s) => s.tasks);
  const activity = useTaskStore((s) => s.activity);
  const tasks = useMemo(
    () => order.map((id) => tasksMap[id]).filter(Boolean),
    [order, tasksMap],
  );
  if (tasks.length === 0) return null;
  return (
    <div className="task-cards-area">
      {tasks.map((t) => (
        <TaskCard key={t.id} task={t} activity={activity[t.id] ?? []} onDetails={onDetails} />
      ))}
    </div>
  );
}
