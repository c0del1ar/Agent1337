import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  AlertTriangleIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  ClockIcon,
  CopyIcon,
  DownloadIcon,
  FolderIcon,
  GlobeIcon,
  ListIcon,
  PlayIcon,
  SearchIcon,
  ShieldIcon,
  TerminalIcon,
  UsersIcon,
  XIcon,
} from "./icons";
import { statusLabel, statusPillClass, toolDisplayName } from "./TaskCard";
import { ElapsedTimer } from "./ElapsedTimer";
import { GeoMap } from "./GeoMap";
import {
  agentCancel,
  taskApprove,
  taskArtifacts,
  taskCancel,
  taskDeny,
  taskGet,
  taskLogAfter,
  taskLogTail,
  taskResults,
  taskExportReport,
  taskSetDetection,
  artifactHex,
  artifactPreview,
  devRunTool,
  workspaceOpen,
  type AgentInfo,
  type ArtifactInfo,
  type HexDump,
  type LogRow,
  type ResultRow,
  type TaskDTO,
} from "../lib/wails";
import { useAgentStore } from "../stores/agentStore";
import { appendLiveLogs, resetLiveLogs, resetLiveResults, seedLiveResults, useTaskStore } from "../stores/taskStore";
import { useDocumentVisible } from "../lib/visibility";
import { extraFacts, groupByTarget, parseExtra } from "../lib/resultExtra";
import { clusterLabel, clusterPoints, countryTallies, formatCoord, geoPoints } from "../lib/geo";
import { useFocusTrap } from "../lib/focusTrap";

/** Tool yang menulis latitude/longitude ke kolom `extra`. */
const GEO_TOOLS = new Set(["ip_geo"]);

type Tab = "overview" | "results" | "map" | "logs" | "files" | "detection" | "workers";

const LOG_TAIL = 300;

export interface TaskDetailDrawerProps {
  taskId: string;
  onClose: () => void;
}

export function TaskDetailDrawer({ taskId, onClose }: TaskDetailDrawerProps) {
  const [tab, setTab] = useState<Tab>("overview");
  const [runNote, setRunNote] = useState<string | null>(null);
  const [dbTask, setDbTask] = useState<TaskDTO | null>(null);
  const liveTask = useTaskStore((s) => s.tasks[taskId]);
  const task = liveTask ?? dbTask;
  const active = task ? ["queued", "running", "canceling"].includes(task.status) : false;

  useEffect(() => {
    let cancelled = false;
    taskGet(taskId).then((t) => {
      if (!cancelled) setDbTask(t);
    });
    return () => {
      cancelled = true;
    };
  }, [taskId]);

  const [closing, setClosing] = useState(false);
  const drawerRef = useRef<HTMLElement | null>(null);
  // Drawer punya tombol Close sendiri dan menutupi sisi kanan workspace;
  // tanpa trap, Tab dari dalam drawer berjalan ke UI yang tertutup.
  useFocusTrap(drawerRef, !closing);

  const handleClose = useCallback(() => {
    if (closing) return;
    setClosing(true);
    setTimeout(() => {
      onClose();
    }, 180);
  }, [closing, onClose]);

  // Escape menutup drawer (PLAN/05 §6).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") handleClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [handleClose]);

  // Hook ini harus dipanggil SEBELUM cabang "Loading task…" di bawah:
  // task yang belum ada di store (semua task dari riwayat) membuat render
  // pertama melewati cabang itu, dan hook yang baru muncul di render
  // berikutnya mengubah jumlah hook di tengah umur komponen.
  const agentsMap = useAgentStore((s) => s.agents);
  const convAgents = useMemo(() => {
    if (!task?.conversationId) return [];
    return Object.values(agentsMap).filter((a) => a.conversationId === task.conversationId);
  }, [agentsMap, task?.conversationId]);

  const tabsList = useMemo(() => {
    const list: [Tab, string, typeof ListIcon][] = [
      ["overview", "Overview", ListIcon],
      ["results", "Results", ListIcon],
      ["logs", "Logs", TerminalIcon],
      ["files", "Files", FolderIcon],
      ["detection", "Detection", ShieldIcon],
    ];
    if (convAgents.length > 0) {
      list.push(["workers", `Agents (${convAgents.length})`, UsersIcon]);
    }
    // Tab peta hanya muncul untuk tool yang menulis koordinat. Menampilkannya
    // di setiap task berarti tab kosong di hampir semua run; menyembunyikannya
    // untuk tool lain menghindari janji yang tidak bisa ditepati. Daftar ini
    // tidak bisa diturunkan dari hasil tanpa query tambahan, jadi tool baru
    // yang mulai menulis latitude/longitude harus ditambahkan di sini.
    if (task && GEO_TOOLS.has(task.tool)) {
      list.splice(2, 0, ["map", "Map", GlobeIcon]);
    }
    return list;
  }, [convAgents.length, task?.tool]);

  if (!task) {
    return (
      <div className={`drawer-overlay ${closing ? "is-closing" : ""}`} onClick={handleClose}>
        <aside
          ref={drawerRef}
          className={`drawer task-drawer ${closing ? "is-closing" : ""}`}
          onClick={(e) => e.stopPropagation()}
          role="dialog"
          aria-modal="true"
          aria-label="Task detail"
          tabIndex={-1}
        >
          <div className="drawer-head">
            <div className="drawer-title">
              <span className="drawer-emblem is-loading" aria-hidden="true">
                <TerminalIcon size={15} />
              </span>
              <span className="drawer-identity">
                <span className="drawer-eyebrow mono">Task telemetry</span>
                <span className="drawer-name">Loading task…</span>
              </span>
            </div>
            <button className="icon-btn" onClick={handleClose} aria-label="Close">
              <XIcon />
            </button>
          </div>
        </aside>
      </div>
    );
  }

  const statusText =
    statusLabel(task.status) +
    (task.status === "completed_with_errors" && task.counters?.["errors"]
      ? ` (${task.counters["errors"]} error${task.counters["errors"] > 1 ? "s" : ""})`
      : "") +
    (task.status === "failed" && task.failReason ? ` (${task.failReason})` : "");


  return (
    <div className={`drawer-overlay ${closing ? "is-closing" : ""}`} onClick={handleClose}>
      <aside
        ref={drawerRef}
        className={`drawer task-drawer ${closing ? "is-closing" : ""}`}
        data-status={task.status}
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label={`Task detail ${task.tool}`}
        tabIndex={-1}
      >
        <div className="drawer-head">
          <div className="drawer-title">
            <span className="drawer-emblem" aria-hidden="true">
              <TerminalIcon size={15} />
            </span>
            <span className="drawer-identity">
              <span className="drawer-eyebrow mono">
                Task · {task.id.slice(0, 8)}
              </span>
              <span className="drawer-name">{toolDisplayName(task.tool)}</span>
            </span>
            <ElapsedTimer
              startedAt={task.startedAt}
              finishedAt={task.finishedAt}
              createdAt={task.createdAt}
              active={active}
            />
            <span className={statusPillClass(task.status)} title={statusText}>
              <span className="pill-dot" />
              <span className="pill-text">{statusText}</span>
            </span>
          </div>
          <div className="drawer-actions">
            {!active && (
              <button
                className="btn btn--ghost"
                title="Run this tool again with the same parameters"
                onClick={() => {
                  devRunTool(task.tool, task.params)
                    .then((r) =>
                      setRunNote(
                        r.status === "ok"
                          ? `Re-run submitted: ${r.taskId}`
                          : `${r.status}: ${r.error ?? "rejected"}`,
                      ),
                    )
                    .catch((err) => setRunNote(String(err)));
                }}
              >
                Run again
              </button>
            )}
            {runNote && <span className="text-muted settings-note">{runNote}</span>}
            {active && (
              <button
                className="btn btn--danger"
                disabled={task.status === "canceling"}
                onClick={() => taskCancel(task.id).catch(() => undefined)}
              >
                {task.status === "canceling" ? "Canceling…" : "Cancel"}
              </button>
            )}
            <button className="icon-btn" onClick={handleClose} aria-label="Close">
              <XIcon />
            </button>
          </div>
        </div>

        <div
          className="drawer-tabs"
          role="tablist"
          aria-label="Task detail sections"
          onKeyDown={(e) => {
            // Tablist mengikuti pola ARIA: satu tab saja yang masuk urutan
            // Tab, dan panah berpindah antar tab. Tanpa ini tujuh tab
            // berarti tujuh kali Tab sebelum sampai ke isi drawer.
            const keys = ["ArrowRight", "ArrowLeft", "Home", "End"];
            if (!keys.includes(e.key)) return;
            const buttons = Array.from(
              e.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]'),
            );
            const cur = buttons.findIndex((b) => b === document.activeElement);
            if (cur === -1) return;
            e.preventDefault();
            const next =
              e.key === "Home"
                ? 0
                : e.key === "End"
                  ? buttons.length - 1
                  : (cur + (e.key === "ArrowRight" ? 1 : -1) + buttons.length) %
                    buttons.length;
            buttons[next].focus();
            setTab(tabsList[next][0]);
          }}
        >
          {tabsList.map(([id, label, Icon]) => (
            <button
              key={id}
              role="tab"
              id={`task-tab-${id}`}
              aria-selected={tab === id}
              aria-controls={`task-panel-${id}`}
              tabIndex={tab === id ? 0 : -1}
              className={`drawer-tab ${tab === id ? "drawer-tab--active" : ""}`}
              onClick={() => setTab(id)}
            >
              <Icon size={13} />
              {label}
            </button>
          ))}
        </div>

        <div
          className="drawer-body"
          role="tabpanel"
          id={`task-panel-${tab}`}
          aria-labelledby={`task-tab-${tab}`}
          tabIndex={0}
        >
          {tab === "overview" && (
            <OverviewTab
              task={task}
              onOpenTab={setTab}
              onApprove={() => {
                useTaskStore.getState().applyGateDecision({ taskId: task.id, decision: "approved" });
                taskApprove(task.id)
                  .then(() => taskGet(task.id).then((t) => t && setDbTask(t)))
                  .catch(() => undefined);
              }}
              onDeny={() => {
                useTaskStore.getState().applyGateDecision({ taskId: task.id, decision: "denied", reason: "denied_by_user" });
                taskDeny(task.id, "denied_by_user")
                  .then(() => taskGet(task.id).then((t) => t && setDbTask(t)))
                  .catch(() => undefined);
              }}
            />
          )}
          {tab === "results" && <ResultsTab taskId={taskId} active={active} />}
          {tab === "map" && <MapTab taskId={taskId} active={active} />}
          {tab === "logs" && <LogsTab taskId={taskId} active={active} />}
          {tab === "files" && <FilesTab taskId={taskId} />}
          {tab === "detection" && (
            <DetectionTab task={task} onSaved={() => taskGet(taskId).then((t) => t && setDbTask(t))} />
          )}
          {tab === "workers" && <WorkersTab conversationId={task.conversationId} />}
        </div>
      </aside>
    </div>
  );
}

function fmtTime(unix: number): string {
  if (!unix) return "—";
  return new Date(unix * 1000).toLocaleString();
}

function fmtDuration(secs: number): string {
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m ${secs % 60}s`;
  return `${Math.floor(mins / 60)}h ${mins % 60}m`;
}

function fmtStamp(unix: number): string {
  if (!unix) return "—";
  const d = new Date(unix * 1000);
  return `${d.toLocaleDateString(undefined, { month: "short", day: "numeric" })} ${d.toLocaleTimeString(
    undefined,
    { hour12: false },
  )}`;
}

/** Counter keys emitted by tools are machine names; give them human labels. */
const COUNTER_META: Record<string, { label: string; tone?: "ok" | "info" | "warn" | "error" | "muted" }> = {
  found: { label: "matches found", tone: "ok" },
  open: { label: "open ports", tone: "ok" },
  live: { label: "live hosts", tone: "ok" },
  hosts_up: { label: "hosts up", tone: "ok" },
  ports_open: { label: "open ports", tone: "ok" },
  services: { label: "services", tone: "info" },
  pages: { label: "pages crawled", tone: "info" },
  crawled: { label: "pages crawled", tone: "info" },
  account: { label: "accounts found", tone: "ok" },
  profile: { label: "profiles found", tone: "ok" },
  repo: { label: "repos found", tone: "ok" },
  resolved: { label: "resolved", tone: "ok" },
  pass: { label: "passed", tone: "ok" },
  checks: { label: "checks run", tone: "info" },
  usernames: { label: "usernames checked", tone: "info" },
  none: { label: "not found", tone: "muted" },
  not_found: { label: "not found", tone: "muted" },
  no_response: { label: "no response", tone: "muted" },
  closed: { label: "closed", tone: "muted" },
  skip: { label: "skipped", tone: "muted" },
  errors: { label: "errors", tone: "error" },
  error: { label: "errors", tone: "error" },
  fail: { label: "failed", tone: "error" },
  warn: { label: "warnings", tone: "warn" },
  warnings: { label: "warnings", tone: "warn" },
  rejected: { label: "rejected", tone: "warn" },
  unknown: { label: "unknown", tone: "warn" },
};

function counterMeta(key: string): { label: string; tone?: "ok" | "info" | "warn" | "error" | "muted" } {
  return (
    COUNTER_META[key] ?? {
      label: key.replace(/_/g, " "),
    }
  );
}

function runStatusCopy(task: TaskDTO): {
  tone: "ok" | "warn" | "error" | "info" | "muted";
  title: string;
  body: string;
} {
  switch (task.status) {
    case "pending_confirmation":
      return {
        tone: "warn",
        title: "Waiting for your approval",
        body: "This tool is paused until you decide whether it may run. Review the request below before continuing.",
      };
    case "queued":
      return {
        tone: "info",
        title: "Queued to start",
        body: "The assistant has scheduled this task. It begins as soon as a worker is free.",
      };
    case "running":
      return {
        tone: "info",
        title: "Running now",
        body: "The tool is working. Results, logs, and files update automatically as they arrive.",
      };
    case "canceling":
      return {
        tone: "warn",
        title: "Stopping…",
        body: "The task is shutting down. Partial results may still be saved.",
      };
    case "paused":
      return {
        tone: "warn",
        title: "Paused",
        body: "This task is paused. Resume it from the tasks list when you are ready.",
      };
    case "completed":
      return {
        tone: "ok",
        title: "Finished successfully",
        body: "The tool completed and saved its output. Review what it found, then check the files it produced.",
      };
    case "completed_with_errors":
      return {
        tone: "warn",
        title: "Finished with some errors",
        body: "The tool completed, but part of the run failed. The logs show which checks did not finish.",
      };
    case "failed":
      return {
        tone: "error",
        title: "Task failed",
        body: "The tool stopped before finishing. The reason and the logs below explain what went wrong.",
      };
    case "canceled":
      return {
        tone: "muted",
        title: "Canceled",
        body: "This task was stopped before it finished. No further work will run.",
      };
    default:
      return {
        tone: "info",
        title: statusLabel(task.status),
        body: "This run is in progress.",
      };
  }
}

function SummaryTabIcon({ tone }: { tone: "ok" | "warn" | "error" | "info" | "muted" }) {
  if (tone === "error" || tone === "warn") return <AlertTriangleIcon size={17} />;
  if (tone === "ok") return <CheckIcon size={17} />;
  return <PlayIcon size={17} />;
}

function OverviewTab({
  task,
  onApprove,
  onDeny,
  onOpenTab,
}: {
  task: TaskDTO;
  onApprove?: () => void;
  onDeny?: () => void;
  onOpenTab: (tab: Tab) => void;
}) {
  const [copiedId, setCopiedId] = useState(false);
  const [copiedSummary, setCopiedSummary] = useState(false);
  const [paramsCopied, setParamsCopied] = useState(false);
  const active = ["queued", "running", "canceling"].includes(task.status);
  const pct =
    typeof task.total === "number" && task.total > 0
      ? Math.round(((task.done ?? 0) / task.total) * 100)
      : null;

  const copyId = () => {
    navigator.clipboard
      ?.writeText(task.id)
      .then(() => {
        setCopiedId(true);
        setTimeout(() => setCopiedId(false), 1600);
      })
      .catch(() => undefined);
  };

  const copyParams = () => {
    navigator.clipboard
      ?.writeText(JSON.stringify(task.params ?? {}, null, 2))
      .then(() => {
        setParamsCopied(true);
        setTimeout(() => setParamsCopied(false), 1600);
      })
      .catch(() => undefined);
  };

  const copySummary = () => {
    const text = [
      `Task: ${toolDisplayName(task.tool)} (${task.id})`,
      `Status: ${statusLabel(task.status)}`,
      `Tool: ${task.tool} v${task.toolVersion}`,
      `Started: ${fmtTime(task.startedAt ?? 0)}`,
      `Finished: ${fmtTime(task.finishedAt ?? 0)}`,
      `Workspace: ${task.workdir}`,
      task.failReason ? `Reason: ${task.failReason}` : "",
    ]
      .filter(Boolean)
      .join("\n");
    navigator.clipboard?.writeText(text).then(() => {
      setCopiedSummary(true);
      setTimeout(() => setCopiedSummary(false), 1600);
    }).catch(() => undefined);
  };

  const timeline: Array<[string, number | undefined]> = [
    ["Created", task.createdAt],
    ["Started", task.startedAt],
    ["Finished", task.finishedAt],
  ];

  const statusCopy = runStatusCopy(task);
  const counters = task.counters ?? {};
  const counterKeys = useMemo(() => {
    const preferred = [
      "found",
      "open",
      "live",
      "hosts_up",
      "ports_open",
      "services",
      "pages",
      "crawled",
      "account",
      "profile",
      "repo",
      "checks",
      "usernames",
      "none",
      "errors",
    ];
    const keys = preferred.filter((k) => counters[k] !== undefined);
    for (const k of Object.keys(counters)) {
      if (!keys.includes(k)) keys.push(k);
    }
    return keys;
  }, [counters]);
  const summaryMetrics = counterKeys.slice(0, 5);
  const errorCount = counters["errors"] ?? counters["error"] ?? 0;
  const endAt = task.finishedAt ?? (active ? Math.floor(Date.now() / 1000) : undefined);
  const duration = task.startedAt && endAt ? Math.max(0, endAt - task.startedAt) : null;
  const canInspectResults = task.status !== "pending_confirmation" && task.status !== "queued";

  const nextSteps: Array<{ tab: Tab; label: string; hint: string; primary?: boolean }> = [];
  if (canInspectResults) {
    nextSteps.push({ tab: "results", label: "View results", hint: "Every row the tool recorded", primary: task.status === "completed" });
  }
  nextSteps.push({ tab: "logs", label: "Open logs", hint: "Raw output and errors", primary: task.status === "failed" || task.status === "completed_with_errors" });
  if (task.status === "completed" || task.status === "completed_with_errors" || task.status === "failed") {
    nextSteps.push({ tab: "files", label: "See files", hint: "Reports and saved artifacts" });
  }
  if (task.status === "completed" || task.status === "completed_with_errors") {
    nextSteps.push({ tab: "detection", label: "Rate detection", hint: "Did defenders notice this?" });
  }

  return (
    <div className="drawer-section">
      {(task.status === "pending_confirmation" || task.gateReason || task.gateLevel || task.gateDecision) && (
        <div className="drawer-gate-card">
          <div className="section-label">
            {task.status === "pending_confirmation" ? "Approval needed" : "Approval decision"}
          </div>
          <div className="task-gate" role="alertdialog" aria-label="Risk gate status">
            <div className="task-gate-head">
              <span className="pill pill--warn">{task.gateLevel || "high"} risk</span>
              <span className="task-gate-reason">{task.gateReason || "User approval required"}</span>
            </div>
            {task.gateSubject && (
              <div className="task-gate-subject mono text-xs" style={{ marginTop: 6 }}>
                Target/Command: {task.gateSubject}
              </div>
            )}
            {task.status === "pending_confirmation" && !task.gateDecision ? (
              <>
                <p className="drawer-help">
                  This tool wants to do something that can affect systems outside the safe sandbox.
                  Approving lets it run unconfined; denying stops the task.
                </p>
                <div className="task-gate-actions" style={{ marginTop: 10 }}>
                  <button
                    className="btn btn--primary"
                    onClick={onApprove}
                    aria-label="Run anyway unconfined"
                  >
                    Approve &amp; run
                  </button>
                  <button
                    className="btn btn--danger"
                    onClick={onDeny}
                    aria-label="Deny and cancel task"
                  >
                    Deny &amp; cancel
                  </button>
                </div>
              </>
            ) : task.gateDecision ? (
              <div className="task-gate-resolved" style={{ marginTop: 8 }}>
                <span className={task.gateDecision === "approved" ? "pill pill--ok" : "pill pill--error"}>
                  {task.gateDecision === "approved" ? "✓ Gate approved by user" : "✗ Gate denied by user"}
                </span>
                {task.gateDecision === "denied" && task.failReason && (
                  <span className="text-muted text-xs mono">({task.failReason})</span>
                )}
              </div>
            ) : null}
          </div>
        </div>
      )}

      <section className={`run-summary run-summary--${statusCopy.tone}`} aria-label="Run summary">
        <div className="run-summary-head">
          <span className="run-summary-icon" aria-hidden="true">
            <SummaryTabIcon tone={statusCopy.tone} />
          </span>
          <div className="run-summary-copy">
            <span className="run-summary-kicker mono">
              <span className={`signal-led ${active ? "is-live" : "is-idle"}`} />
              Run summary
            </span>
            <h2 className="run-summary-title">{statusCopy.title}</h2>
            <p className="run-summary-body">{statusCopy.body}</p>
          </div>
          <button
            type="button"
            className="btn btn--ghost run-summary-copy-btn"
            onClick={copySummary}
            title="Copy a plain-text summary of this run"
          >
            {copiedSummary ? <CheckIcon size={12} /> : <CopyIcon size={12} />}
            {copiedSummary ? "Copied" : "Copy summary"}
          </button>
        </div>

        {summaryMetrics.length > 0 && (
          <div className="run-summary-metrics">
            {summaryMetrics.map((key) => {
              const meta = counterMeta(key);
              const value = counters[key] ?? 0;
              const tone = value === 0 && (meta.tone === "error" || meta.tone === "warn") ? "muted" : meta.tone ?? "info";
              return (
                <span key={key} className={`run-metric run-metric--${tone}`}>
                  <span className="run-metric-value mono">{value.toLocaleString()}</span>
                  <span className="run-metric-label">{meta.label}</span>
                </span>
              );
            })}
          </div>
        )}

        {nextSteps.length > 0 && (
          <div className="run-summary-actions" role="group" aria-label="Next steps">
            {nextSteps.map((step) => (
              <button
                key={step.tab}
                type="button"
                className={`run-next ${step.primary ? "is-primary" : ""}`}
                onClick={() => onOpenTab(step.tab)}
              >
                <span className="run-next-label">{step.label}</span>
                <span className="run-next-hint">{step.hint}</span>
              </button>
            ))}
          </div>
        )}
      </section>

      {task.status === "failed" && task.failReason && (
        <div className="run-failure" role="note">
          <span className="run-failure-icon" aria-hidden="true">
            <AlertTriangleIcon size={15} />
          </span>
          <div className="run-failure-copy">
            <strong>Why it failed</strong>
            <p className="mono">{task.failReason}</p>
          </div>
          <button type="button" className="btn btn--ghost" onClick={() => onOpenTab("logs")}>
            Check logs
          </button>
        </div>
      )}

      <div className="drawer-telemetry">
        <div className="drawer-telemetry-head">
          <span className="drawer-kicker mono">
            <span className={`signal-led ${active ? "is-live" : "is-idle"}`} />
            When it ran
          </span>
          <span className="drawer-taskid mono" title={task.id}>
            #{task.id.slice(0, 12)}
          </span>
          <button
            type="button"
            className="drawer-copy-id"
            onClick={copyId}
            title="Copy task ID"
            aria-label="Copy task ID"
          >
            {copiedId ? <CheckIcon size={11} /> : <CopyIcon size={11} />}
            <span>{copiedId ? "Copied" : "ID"}</span>
          </button>
          {duration !== null && (
            <span className="drawer-duration mono" title="Time spent running">
              <ClockIcon size={11} />
              {fmtDuration(duration)}
            </span>
          )}
        </div>

        <div className="drawer-timeline">
          {timeline.map(([label, ts], i) => {
            const done = Boolean(ts);
            const current = !done && active && i === (task.startedAt ? 2 : 1);
            return (
              <div
                key={label}
                className={`drawer-timeline-node ${done ? "is-done" : ""} ${
                  current ? "is-current" : ""
                }`}
              >
                <span className="timeline-dot" />
                <span className="timeline-copy">
                  <span className="timeline-label mono">{label}</span>
                  <span className="timeline-time mono">
                    {done ? fmtStamp(ts as number) : current ? "in progress" : "—"}
                  </span>
                </span>
              </div>
            );
          })}
        </div>

        {pct !== null && (
          <div className="drawer-progress">
            <div className="drawer-progress-meta mono">
              <span>Progress</span>
              <span>
                {task.done ?? 0}/{task.total} · {pct}%
              </span>
            </div>
            <div
              className="drawer-progress-track"
              role="progressbar"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={pct}
              aria-label="Task progress"
            >
              <span style={{ transform: `scaleX(${Math.min(1, pct / 100)})` }} />
            </div>
          </div>
        )}
      </div>

      <div className="drawer-block">
        <div className="drawer-block-head">
          <span className="section-label">Run details</span>
          <span className="drawer-rule" />
        </div>
        <div className="kv">
          <span className="kv-key">Tool</span>
          <span className="kv-val mono">
            {task.tool} <span className="kv-chip mono">v{task.toolVersion}</span>
          </span>
        </div>
        <div className="kv">
          <span className="kv-key">Workspace</span>
          <span className="kv-val mono kv-path">{task.workdir || "—"}</span>
          {task.workdir && (
            <button
              type="button"
              className="kv-action"
              onClick={() => workspaceOpen(task.workdir).catch(() => undefined)}
              title="Open this folder on your computer"
              aria-label="Open workspace folder"
            >
              <FolderIcon size={11} />
              Open
            </button>
          )}
        </div>
      </div>

      <div className="drawer-block">
        <div className="drawer-block-head">
          <span className="section-label">What the tool found</span>
          <span className="drawer-rule" />
          <span className="drawer-block-meta mono">
            {Object.keys(counters).length} counter{Object.keys(counters).length === 1 ? "" : "s"}
          </span>
        </div>
        {Object.keys(counters).length > 0 ? (
          <div className="counter-grid">
            {Object.entries(counters).map(([k, v]) => {
              const meta = counterMeta(k);
              return (
                <div key={k} className={`counter-tile counter-tile--${meta.tone ?? "info"}`}>
                  <span className="counter-tile-num mono">{v.toLocaleString()}</span>
                  <span className="counter-tile-label">{meta.label}</span>
                </div>
              );
            })}
          </div>
        ) : (
          <div className="drawer-empty-line">This tool did not report any metrics</div>
        )}
        {errorCount > 0 && (
          <div className="drawer-inline-note" role="note">
            <AlertTriangleIcon size={13} />
            <span>
              {errorCount} check{errorCount === 1 ? "" : "s"} failed during this run.
            </span>
            <button type="button" onClick={() => onOpenTab("logs")}>
              See logs
            </button>
          </div>
        )}
      </div>

      <div className="drawer-block">
        <div className="drawer-block-head">
          <span className="section-label">Inputs used</span>
          <span className="drawer-rule" />
        </div>
        <p className="drawer-help">
          These are the exact settings this run used. Keep them handy if you want to repeat
          the run with one value changed.
        </p>
        <div className="drawer-code-panel">
          <div className="drawer-code-head mono">
            <span className="drawer-code-dots" aria-hidden="true">
              <i />
              <i />
              <i />
            </span>
            parameters.json
            <span className="spacer" />
            <button
              type="button"
              className="drawer-code-copy"
              onClick={copyParams}
              title="Copy parameters as JSON"
              aria-label="Copy parameters"
            >
              {paramsCopied ? <CheckIcon size={11} /> : <CopyIcon size={11} />}
              {paramsCopied ? "Copied" : "Copy"}
            </button>
          </div>
          <pre className="param-json mono">{JSON.stringify(task.params ?? {}, null, 2)}</pre>
        </div>
      </div>
    </div>
  );
}

const RESULT_PAGE = 50;

/**
 * LIVE_RESULT_MAX: jumlah baris live yang ditahan drawer saat run berjalan.
 * Sama dengan batas buffer store — keduanya harus sepakat, kalau tidak
 * seed awal akan langsung terpotong.
 */
const LIVE_RESULT_MAX = 500;

/**
 * GROUP_LIMIT: tampilan per-host tidak dipaginasi seperti tabel datar —
 * memotong per halaman akan memecah satu host jadi dua grup. Jadi mode
 * ini memuat satu blok besar dan menambahkannya bertahap lewat
 * "Load more".
 */
const GROUP_LIMIT = 500;

type SortDir = "asc" | "desc";

/** Machine state values → plain language for the filter and pills. */
const RESULT_STATE_LABELS: Record<string, string> = {
  live: "live host",
  open: "port open",
  responded: "responded",
  checked: "checked",
  no_response: "no response",
  closed: "closed",
  error: "error",
  found: "found",
  account: "account found",
  none: "not found",
  not_found: "not found",
  crawled: "crawled",
  fail: "failed",
  pass: "passed",
  warn: "warning",
  skip: "skipped",
  resolved: "resolved",
  rejected: "rejected",
  banner: "banner",
  repo: "repo found",
  profile: "profile found",
  candidate_redirect: "redirect",
  invalid: "invalid",
  unknown: "unknown",
};

function resultStateLabel(state: string): string {
  return RESULT_STATE_LABELS[state] ?? state.replace(/_/g, " ");
}

/**
 * ResultDetailRow — isi kolom `extra` untuk satu baris hasil.
 *
 * Tool menulis JSON yang berbeda-beda ke kolom ini; fakta yang dikenal
 * ditampilkan sebagai pasangan label/nilai, dan JSON mentahnya tetap
 * tersedia supaya tidak ada data yang tersembunyi dari user.
 */
function ResultDetailRow({
  row,
  parsed,
  colSpan,
  expanded,
}: {
  row: ResultRow;
  parsed: Record<string, unknown> | null;
  colSpan: number;
  expanded: boolean;
}) {
  const facts = useMemo(() => (parsed ? extraFacts(parsed) : []), [parsed]);
  const [showRaw, setShowRaw] = useState(false);

  if (!expanded) return null;

  return (
    <tr className="result-detail-row">
      <td colSpan={colSpan}>
        <div className="result-detail-body">
          {facts.length > 0 && (
            <dl className="result-facts">
              {facts.map((f) => (
                <div key={f.label} className="result-fact">
                  <dt>{f.label}</dt>
                  <dd className={`result-fact-value${f.tone ? ` is-${f.tone}` : ""}`}>{f.value}</dd>
                </div>
              ))}
            </dl>
          )}
          {parsed ? (
            <>
              <button
                type="button"
                className="result-raw-toggle"
                aria-expanded={showRaw}
                onClick={() => setShowRaw((v) => !v)}
              >
                {showRaw ? <ChevronDownIcon size={11} /> : <ChevronRightIcon size={11} />}
                {showRaw ? "Hide raw JSON" : "Show raw JSON"}
              </button>
              {showRaw && <pre className="result-raw mono">{JSON.stringify(parsed, null, 2)}</pre>}
            </>
          ) : (
            <span className="text-muted">
              {row.extra
                ? "This row's extra data is not valid JSON."
                : "This tool recorded no extra data for this row."}
            </span>
          )}
        </div>
      </td>
    </tr>
  );
}

function ResultsTab({ taskId, active }: { taskId: string; active: boolean }) {
  const [rows, setRows] = useState<ResultRow[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(0);
  const [state, setState] = useState("");
  const [search, setSearch] = useState("");
  const [sortBy, setSortBy] = useState<"target" | "port" | "state" | "dur_ms" | "seq">("seq");
  const [sortDir, setSortDir] = useState<SortDir>("asc");
  const [loaded, setLoaded] = useState(false);
  // "flat" = tabel per baris; "hosts" = pohon host → port/layanan.
  const [mode, setMode] = useState<"flat" | "hosts">("flat");
  const [groupLimit, setGroupLimit] = useState(GROUP_LIMIT);
  const [expanded, setExpanded] = useState<ReadonlySet<number>>(new Set());
  const [collapsedHosts, setCollapsedHosts] = useState<ReadonlySet<string>>(new Set());

  const load = useCallback(() => {
    // Mode per-host selalu urut target: baris satu host harus bersebelahan,
    // kalau tidak grupnya terpecah dan pohonnya berbohong.
    const query =
      mode === "hosts"
        ? { state, search, sortBy: "target" as const, sortDir: "asc" as const }
        : { state, search, sortBy, sortDir };
    const offset = mode === "hosts" ? 0 : page * RESULT_PAGE;
    const limit = mode === "hosts" ? groupLimit : RESULT_PAGE;
    taskResults(taskId, offset, limit, query)
      .then((r) => {
        setRows(r.rows);
        setTotal(r.total);
      })
      .catch(() => undefined)
      .finally(() => setLoaded(true));
  }, [taskId, page, state, search, sortBy, sortDir, mode, groupLimit]);

  useEffect(load, [load]);

  // ---- live feed ---------------------------------------------------------
  // Selama run berjalan, baris datang lewat event task:results dan
  // ditampilkan langsung. Begitu run selesai, buffer live dibuang dan DB
  // menjadi satu-satunya sumber: hitungan total dan paginasi hanya akurat
  // setelah semua baris tertulis.
  const liveRows = useTaskStore((s) => s.liveResults[taskId] ?? EMPTY_RESULTS);
  const live = active;
  // Seq ditugaskan berurutan per task mulai dari 1, jadi seq tertinggi
  // adalah jumlah baris yang sudah dipancarkan — total yang benar tanpa
  // perlu query COUNT pada setiap event.
  const liveTotal = useMemo(
    () => liveRows.reduce((max, r) => (r.seq > max ? r.seq : max), 0),
    [liveRows],
  );

  // Seed sekali saat drawer dibuka untuk task yang sudah berjalan: tanpa
  // ini, baris yang dipancarkan sebelum drawer dibuka tidak pernah muncul
  // sampai run selesai.
  const seededRef = useRef(false);
  useEffect(() => {
    if (!live) {
      seededRef.current = false;
      return;
    }
    if (seededRef.current) return;
    seededRef.current = true;
    taskResults(taskId, 0, LIVE_RESULT_MAX, { sortBy: "seq", sortDir: "desc" })
      .then((r) => seedLiveResults(taskId, r.rows))
      .catch(() => undefined);
  }, [taskId, live]);

  // Transisi running → selesai: buang buffer live, muat dari DB.
  const wasLiveRef = useRef(live);
  useEffect(() => {
    if (wasLiveRef.current && !live) {
      resetLiveResults(taskId);
      load();
    }
    wasLiveRef.current = live;
  }, [live, taskId, load]);

  // Tampilan live menyaring dan mengurutkan di klien: buffer sudah dibatasi
  // LIVE_RESULT_MAX, dan menembak query per ketikan pada run yang sedang
  // menulis justru menambah beban DB tanpa manfaat.
  const displayed = useMemo(() => {
    if (!live) return rows;
    const q = search.trim().toLowerCase();
    const filtered = liveRows.filter((r) => {
      if (state && r.state !== state) return false;
      if (!q) return true;
      return (
        r.target.toLowerCase().includes(q) ||
        (r.detail ?? "").toLowerCase().includes(q)
      );
    });
    const dir = sortDir === "desc" ? -1 : 1;
    const key = (r: ResultRow) =>
      sortBy === "target"
        ? r.target
        : sortBy === "port"
          ? r.port ?? 0
          : sortBy === "state"
            ? r.state
            : sortBy === "dur_ms"
              ? r.durMs ?? 0
              : r.seq;
    return [...filtered].sort((a, b) => {
      const ka = key(a);
      const kb = key(b);
      if (ka === kb) return a.seq - b.seq;
      return (ka < kb ? -1 : 1) * dir;
    });
  }, [live, rows, liveRows, state, search, sortBy, sortDir]);

  // Ganti mode/filter = kembali ke halaman pertama supaya offset lama
  // tidak menunjuk ke baris yang sudah tidak ada.
  const resetView = () => {
    setPage(0);
    setExpanded(new Set());
    setCollapsedHosts(new Set());
  };

  const pages = Math.max(1, Math.ceil(total / RESULT_PAGE));
  const filtering = Boolean(state || search.trim());
  // Saat live, semua angka dan baris berasal dari buffer; sesudah selesai
  // dari halaman DB. Satu variabel supaya kedua jalur tidak bercampur.
  const shownTotal = live ? liveTotal : total;
  const groups = useMemo(() => groupByTarget(displayed), [displayed]);
  // Parse sekali per halaman: baris dipakai dua kali (cek tombol buka +
  // isi panel), dan JSON.parse di setiap render untuk 500 baris terasa.
  const extraBySeq = useMemo(() => {
    const map = new Map<number, Record<string, unknown>>();
    for (const r of displayed) {
      const parsed = parseExtra(r.extra);
      if (parsed) map.set(r.seq, parsed);
    }
    return map;
  }, [displayed]);
  const COLS = 6;

  const toggleRow = (seq: number) =>
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(seq)) next.delete(seq);
      else next.add(seq);
      return next;
    });

  const toggleHost = (host: string) =>
    setCollapsedHosts((prev) => {
      const next = new Set(prev);
      if (next.has(host)) next.delete(host);
      else next.add(host);
      return next;
    });

  const sortable = mode === "flat";
  const columns = [
    ["target", "Target", "What was scanned or checked"],
    ["port", "Port", "Network port, when the tool reports one"],
    ["state", "Outcome", "The result for this row"],
    ["seq", "Detail", "What the tool observed"],
    ["dur_ms", "Time", "How long this row took, in milliseconds"],
  ] as const;

  return (
    <div className="drawer-section drawer-section--results">
      <div className="drawer-panel">
        <div className="drawer-panel-head">
          <span className="section-label">What this run found</span>
          {live && (
            <span className="results-live mono" title="Rows appear as the tool records them">
              <span className="signal-led is-live" />
              live
            </span>
          )}
          <span className="drawer-rule" />
          <span className="drawer-block-meta mono">
            {shownTotal.toLocaleString()} {shownTotal === 1 ? "row" : "rows"}
            {mode === "hosts" && groups.length > 0 ? ` · ${groups.length} hosts` : ""}
            {live && liveRows.length < liveTotal ? ` · showing latest ${liveRows.length}` : ""}
          </span>
        </div>
        <div className="results-toolbar">
          <div className="drawer-search">
            <SearchIcon size={12} className="drawer-search-icon" />
            <input
              className="input mono"
              placeholder="search a host, domain, or URL…"
              value={search}
              onChange={(e) => {
                resetView();
                setSearch(e.target.value);
              }}
              aria-label="Search results"
            />
          </div>
          <select
            className="select"
            value={state}
            onChange={(e) => {
              resetView();
              setState(e.target.value);
            }}
            aria-label="Filter state"
            title="Show only rows with this outcome"
          >
            <option value="">Any result</option>
            <optgroup label="Found something">
              <option value="found">found</option>
              <option value="account">account found</option>
              <option value="profile">profile found</option>
              <option value="repo">repo found</option>
              <option value="open">port open</option>
              <option value="live">live host</option>
              <option value="responded">responded</option>
              <option value="pass">passed</option>
            </optgroup>
            <optgroup label="Nothing found">
              <option value="none">not found</option>
              <option value="not_found">not found (alt)</option>
              <option value="no_response">no response</option>
              <option value="closed">closed</option>
              <option value="skip">skipped</option>
              <option value="invalid">invalid</option>
            </optgroup>
            <optgroup label="Problems">
              <option value="error">error</option>
              <option value="fail">failed</option>
              <option value="warn">warning</option>
              <option value="rejected">rejected</option>
            </optgroup>
          </select>
          <div className="results-mode" role="group" aria-label="Result layout">
            <button
              type="button"
              className={`btn btn--ghost${mode === "flat" ? " is-selected" : ""}`}
              aria-pressed={mode === "flat"}
              onClick={() => {
                resetView();
                setMode("flat");
              }}
              title="One row per result"
            >
              Rows
            </button>
            <button
              type="button"
              className={`btn btn--ghost${mode === "hosts" ? " is-selected" : ""}`}
              aria-pressed={mode === "hosts"}
              onClick={() => {
                resetView();
                setMode("hosts");
              }}
              title="Group results under their host"
            >
              By host
            </button>
          </div>
          {live ? (
            // Paginasi tidak berlaku selama run berjalan: offset halaman
            // akan menunjuk ke baris yang bergeser setiap flush, dan
            // "load more" pada data yang masih tumbuh tidak stabil.
            <>
              <span className="text-muted drawer-page-meta mono">
                streaming · newest {liveRows.length}
              </span>
              <div className="spacer" />
            </>
          ) : mode === "flat" ? (
            <>
              <span className="text-muted drawer-page-meta mono">
                page {page + 1} of {pages}
              </span>
              <div className="spacer" />
              <div className="drawer-pager">
                <button className="btn btn--ghost" disabled={page === 0} onClick={() => setPage(page - 1)}>
                  ‹ Prev
                </button>
                <button
                  className="btn btn--ghost"
                  disabled={page + 1 >= pages}
                  onClick={() => setPage(page + 1)}
                >
                  Next ›
                </button>
              </div>
            </>
          ) : (
            <>
              <span className="text-muted drawer-page-meta mono">
                grouped by host
              </span>
              <div className="spacer" />
              {rows.length < total && (
                <button
                  type="button"
                  className="btn btn--ghost"
                  onClick={() => setGroupLimit((n) => n + GROUP_LIMIT)}
                >
                  Load more
                </button>
              )}            </>
          )}
        </div>
        <div className="result-table-wrap">
          <table className="result-table mono">
            <thead>
              <tr>
                <th className="result-expand-col" aria-label="Details" />
                {columns.map(([key, label, hint]) => (
                  <th
                    key={key}
                    className={sortable ? "th-sort" : undefined}
                    title={sortable ? hint : undefined}
                    onClick={
                      sortable
                        ? () => {
                            if (sortBy === key) setSortDir(sortDir === "asc" ? "desc" : "asc");
                            else {
                              setSortBy(key as typeof sortBy);
                              setSortDir("asc");
                            }
                            setPage(0);
                          }
                        : undefined
                    }
                  >
                    {label}
                    {sortable && sortBy === key ? (sortDir === "asc" ? " ↑" : " ↓") : ""}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {mode === "flat"
                ? displayed.map((r) => {
                    const hasExtra = extraBySeq.has(r.seq);
                    return (
                      <Fragment key={r.seq}>
                        <tr>
                          <td className="result-expand-col">
                            {hasExtra && (
                              <button
                                type="button"
                                className="result-expand-btn"
                                aria-expanded={expanded.has(r.seq)}
                                aria-label={`${expanded.has(r.seq) ? "Hide" : "Show"} details for ${r.target}${
                                  r.port ? `:${r.port}` : ""
                                }`}
                                onClick={() => toggleRow(r.seq)}
                              >
                                {expanded.has(r.seq) ? (
                                  <ChevronDownIcon size={11} />
                                ) : (
                                  <ChevronRightIcon size={11} />
                                )}
                              </button>
                            )}
                          </td>
                          <td>{r.target}</td>
                          <td>{r.port || "—"}</td>
                          <td>
                            <span className={`state state--${r.state}`}>{resultStateLabel(r.state)}</span>
                          </td>
                          <td className="result-detail">{r.detail}</td>
                          <td>{r.durMs || ""}</td>
                        </tr>
                        <ResultDetailRow
                          row={r}
                          parsed={extraBySeq.get(r.seq) ?? null}
                          colSpan={COLS}
                          expanded={expanded.has(r.seq)}
                        />
                      </Fragment>
                    );
                  })
                : groups.map((g) => {
                    const open = !collapsedHosts.has(g.target);
                    return (
                      <Fragment key={g.target}>
                        <tr className="result-group-head">
                          <td className="result-expand-col">
                            <button
                              type="button"
                              className="result-expand-btn"
                              aria-expanded={open}
                              aria-label={`${open ? "Collapse" : "Expand"} ${g.target}`}
                              onClick={() => toggleHost(g.target)}
                            >
                              {open ? <ChevronDownIcon size={11} /> : <ChevronRightIcon size={11} />}
                            </button>
                          </td>
                          <td colSpan={COLS - 1}>
                            <span className="result-group-host">{g.target}</span>
                            <span className="result-group-count">
                              {g.rows.length} {g.rows.length === 1 ? "result" : "results"}
                            </span>
                          </td>
                        </tr>
                        {open &&
                          g.rows.map((r) => {
                            const hasExtra = extraBySeq.has(r.seq);
                            return (
                              <Fragment key={r.seq}>
                                <tr className="result-child">
                                  <td className="result-expand-col">
                                    {hasExtra && (
                                      <button
                                        type="button"
                                        className="result-expand-btn"
                                        aria-expanded={expanded.has(r.seq)}
                                        aria-label={`${
                                          expanded.has(r.seq) ? "Hide" : "Show"
                                        } details for ${r.target}${r.port ? `:${r.port}` : ""}`}
                                        onClick={() => toggleRow(r.seq)}
                                      >
                                        {expanded.has(r.seq) ? (
                                          <ChevronDownIcon size={11} />
                                        ) : (
                                          <ChevronRightIcon size={11} />
                                        )}
                                      </button>
                                    )}
                                  </td>
                                  <td className="result-child-target">{r.target}</td>
                                  <td>{r.port || "—"}</td>
                                  <td>
                                    <span className={`state state--${r.state}`}>
                                      {resultStateLabel(r.state)}
                                    </span>
                                  </td>
                                  <td className="result-detail">{r.detail}</td>
                                  <td>{r.durMs || ""}</td>
                                </tr>
                                <ResultDetailRow
                                  row={r}
                                  parsed={extraBySeq.get(r.seq) ?? null}
                                  colSpan={COLS}
                                  expanded={expanded.has(r.seq)}
                                />
                              </Fragment>
                            );
                          })}
                      </Fragment>
                    );
                  })}
              {displayed.length === 0 && (
                <tr>
                  <td colSpan={COLS}>
                    <div className="result-empty">
                      {live ? (
                        filtering ? (
                          <>
                            <strong>No rows match this filter</strong>
                            <span>
                              The run is still going; rows that match will appear here as they
                              arrive.
                            </span>
                          </>
                        ) : (
                          <>
                            <strong>Waiting for the first result…</strong>
                            <span>
                              Rows appear here the moment the tool records them. Logs are on the
                              Logs tab.
                            </span>
                          </>
                        )
                      ) : loaded ? (
                        <>
                          <strong>
                            {filtering ? "No rows match this filter" : "This run did not record any rows"}
                          </strong>
                          <span>
                            {filtering
                              ? "Clear the search and the outcome filter to see everything the tool returned."
                              : "Some tools only write logs and files instead of structured results. Check the Logs and Files tabs."}
                          </span>
                          {filtering && (
                            <button
                              type="button"
                              className="btn btn--ghost"
                              onClick={() => {
                                resetView();
                                setSearch("");
                                setState("");
                              }}
                            >
                              Clear filters
                            </button>
                          )}
                        </>
                      ) : (
                        <span>Loading results…</span>
                      )}
                    </div>
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}

const EMPTY_LOGS: LogRow[] = [];
const EMPTY_RESULTS: ResultRow[] = [];

/** Batas baris yang dipindai untuk koordinat. ip_geo dibatasi 64 target. */
const GEO_ROW_LIMIT = 500;

/**
 * MapTab menaruh host yang punya koordinat di atas peta dunia.
 *
 * Sumbernya kolom `extra`: `ip_geo` menulis latitude/longitude di sana.
 * Baris tanpa koordinat (host privat, lookup gagal) tidak digambar sama
 * sekali — menaruhnya di (0,0) akan menjadi klaim lokasi yang salah.
 */
function MapTab({ taskId, active }: { taskId: string; active: boolean }) {
  const [rows, setRows] = useState<ResultRow[]>([]);
  const [loaded, setLoaded] = useState(false);
  const liveRows = useTaskStore((s) => s.liveResults[taskId] ?? EMPTY_RESULTS);

  useEffect(() => {
    let cancelled = false;
    setLoaded(false);
    taskResults(taskId, 0, GEO_ROW_LIMIT, {})
      .then((r) => {
        if (!cancelled) setRows(r.rows);
      })
      .catch(() => undefined)
      .finally(() => {
        if (!cancelled) setLoaded(true);
      });
    return () => {
      cancelled = true;
    };
  }, [taskId, active]);

  // Selama run berjalan buffer live lebih baru daripada hasil query yang
  // diambil saat tab dibuka, tetapi query itu tetap memuat baris yang
  // dipancarkan sebelum drawer dibuka. Keduanya digabung per seq supaya
  // peta tidak kehilangan titik hanya karena urutan pembukaan tab.
  const source = useMemo(() => {
    if (!active || liveRows.length === 0) return rows;
    const bySeq = new Map<number, ResultRow>();
    for (const r of rows) bySeq.set(r.seq, r);
    for (const r of liveRows) bySeq.set(r.seq, r);
    return [...bySeq.values()].sort((a, b) => a.seq - b.seq);
  }, [active, rows, liveRows]);
  const points = useMemo(() => geoPoints(source), [source]);
  const countries = useMemo(() => countryTallies(points), [points]);
  // Penanda digabung per jarak layar, bukan per kota: San Francisco dan
  // Mountain View berjarak di bawah satu piksel pada skala dunia, jadi
  // menggambarnya terpisah hanya menghasilkan satu bercak yang labelnya
  // milik salah satu host.
  const clusters = useMemo(() => clusterPoints(points), [points]);
  const hostCount = useMemo(
    () => points.reduce((n, p) => n + p.targets.length, 0),
    [points],
  );

  return (
    <div className="drawer-section">
      <div className="drawer-panel">
        <div className="drawer-panel-head">
          <span className="section-label">Where these hosts are</span>
          <span className="drawer-rule" />
          <span className="drawer-block-meta mono">
            {points.length === 0
              ? "no coordinates"
              : `${hostCount} ${hostCount === 1 ? "host" : "hosts"} · ${clusters.length} ${
                  clusters.length === 1 ? "marker" : "markers"
                }`}
          </span>
        </div>

        {points.length > 0 ? (
          <div className="geo-body">
            <GeoMap clusters={clusters} maxWidth={520} />

            {countries.length > 0 && (
              <div className="geo-countries">
                {countries.map((c) => (
                  <span key={c.country} className="geo-country mono">
                    {c.country}
                    <span className="geo-country-count">{c.count}</span>
                  </span>
                ))}
              </div>
            )}

            <ul className="geo-list">
              {clusters.map((c) => (
                <li key={c.key} className="geo-list-row">
                  <span className="geo-list-place">
                    {clusterLabel(c) || "Unknown location"}
                  </span>
                  <span className="geo-list-coord mono">{formatCoord(c.lat, c.lon)}</span>
                  <span className="geo-list-target mono" title={c.targets.join(", ")}>
                    {c.targets.length === 1 ? c.targets[0] : `${c.targets.length} hosts`}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        ) : (
          <div className="geo-empty">
            <span className="geo-empty-icon" aria-hidden="true">
              <GlobeIcon size={20} />
            </span>
            <strong>
              {loaded ? "No coordinates in this run" : "Looking for coordinates…"}
            </strong>
            {loaded && (
              <span>
                Run <code className="mono">ip_geo</code> on the hosts from this engagement
                to place them on the map. Private and reserved addresses are classified
                offline and have no location.
              </span>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

function LogsTab({ taskId, active }: { taskId: string; active: boolean }) {
  const liveLogs = useTaskStore((s) => s.liveLogs[taskId] ?? EMPTY_LOGS);
  const [follow, setFollow] = useState(true);
  const [levelFilter, setLevelFilter] = useState<string>("");
  const [search, setSearch] = useState<string>("");
  const [windowLimit, setWindowLimit] = useState<number>(300);
  const [wrapLines, setWrapLines] = useState<boolean>(false);
  const [copied, setCopied] = useState(false);
  const [unreadCount, setUnreadCount] = useState(0);
  const visible = useDocumentVisible();

  const parentRef = useRef<HTMLDivElement>(null);
  const startedRef = useRef(false);
  const prevLenRef = useRef(liveLogs.length);

  // Muat tail sekali saat drawer dibuka pertama kali.
  useEffect(() => {
    if (startedRef.current) return;
    startedRef.current = true;
    taskLogTail(taskId, LOG_TAIL)
      .then((lines) => resetLiveLogs(taskId, lines))
      .catch(() => undefined);
  }, [taskId]);

  // Task aktif: poll DB sebagai jaring pengaman di luar event batching.
  // Saat jendela tersembunyi, poll berhenti — tidak ada yang membaca log,
  // dan event batching tetap mengisi buffer sehingga catch-up saat kembali
  // cukup satu panggilan.
  useEffect(() => {
    if (!active || !visible) return;
    const t = setInterval(() => {
      const buf = useTaskStore.getState().liveLogs[taskId] ?? [];
      const lastSeq = buf.length > 0 ? buf[buf.length - 1].seq : 0;
      taskLogAfter(taskId, lastSeq, 200)
        .then((lines) => appendLiveLogs(taskId, lines))
        .catch(() => undefined);
    }, 1000);
    return () => clearInterval(t);
  }, [taskId, active, visible]);

  // Handle user manual scroll: pause auto-follow when scrolling up, resume near bottom
  const handleScroll = useCallback(() => {
    const el = parentRef.current;
    if (!el) return;
    const isNearBottom = el.scrollHeight - el.scrollTop - el.clientHeight <= 40;
    if (isNearBottom) {
      if (!follow) {
        setFollow(true);
        setUnreadCount(0);
      }
    } else {
      if (follow) {
        setFollow(false);
      }
    }
  }, [follow]);

  // Track unread lines when auto-follow is paused (PLAN/05 §4.2)
  useEffect(() => {
    if (!follow && liveLogs.length > prevLenRef.current) {
      setUnreadCount((c) => c + (liveLogs.length - prevLenRef.current));
    }
    prevLenRef.current = liveLogs.length;
  }, [liveLogs.length, follow]);

  // Fast-path memoization: zero allocation when no filter applied
  const filteredLogs = useMemo(() => {
    if (!levelFilter && !search.trim()) return liveLogs;
    const q = search.trim().toLowerCase();
    return liveLogs.filter((l) => {
      if (levelFilter && l.level !== levelFilter) return false;
      if (q && !l.msg.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [liveLogs, levelFilter, search]);

  // P3: Window slicing to prevent DOM node explosion during high-frequency scans
  const displayedLogs = useMemo(() => {
    if (windowLimit > 0 && filteredLogs.length > windowLimit) {
      return filteredLogs.slice(-windowLimit);
    }
    return filteredLogs;
  }, [filteredLogs, windowLimit]);

  // Auto-follow: throttled to rAF to avoid layout thrashing under rapid streaming
  useEffect(() => {
    if (!follow || displayedLogs.length === 0) return;
    const rafId = requestAnimationFrame(() => {
      const el = parentRef.current;
      if (el) {
        el.scrollTop = el.scrollHeight;
      }
      setUnreadCount(0);
    });
    return () => cancelAnimationFrame(rafId);
  }, [displayedLogs.length, follow]);

  const virtualizer = useVirtualizer({
    count: displayedLogs.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => 24,
    overscan: 20,
  });

  const copyLogs = () => {
    const text = displayedLogs
      .map((l) => `[${new Date(l.ts * 1000).toLocaleTimeString()}] [${l.level}] ${l.msg}`)
      .join("\n");
    navigator.clipboard?.writeText(text).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    });
  };

  const downloadLogs = () => {
    if (liveLogs.length === 0) return;
    const text = liveLogs
      .map((l) => `[${new Date(l.ts * 1000).toISOString()}] [${l.level.toUpperCase()}] ${l.msg}`)
      .join("\n");
    const blob = new Blob([text], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `task-${taskId.slice(0, 8)}-logs.log`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const clearLogsView = () => {
    resetLiveLogs(taskId, []);
    setUnreadCount(0);
  };

  const jumpToBottom = () => {
    setFollow(true);
    setUnreadCount(0);
    requestAnimationFrame(() => {
      if (parentRef.current) {
        parentRef.current.scrollTop = parentRef.current.scrollHeight;
      }
    });
  };

  return (
    <div className="drawer-section drawer-section--log">
      <div className="drawer-console">
        <div className="drawer-console-head">
          <span className="drawer-code-dots" aria-hidden="true">
            <i />
            <i />
            <i />
          </span>
          <span className="console-title mono">task-{taskId.slice(0, 8)}.log</span>
          <span className={`console-stream mono ${active ? "is-live" : ""}`}>
            <i />
            {active ? "live" : "saved"}
          </span>
          <span className="spacer" />
          <span className="console-count mono">
            {displayedLogs.length}
            {displayedLogs.length !== filteredLogs.length ? ` / ${filteredLogs.length}` : ""}
            {filteredLogs.length !== liveLogs.length ? ` / ${liveLogs.length}` : ""} lines
          </span>
        </div>
        <div className="results-toolbar drawer-log-toolbar" style={{ flexWrap: "wrap", gap: 8 }}>
          <label className="check" title="Automatically scroll down as new log events stream in">
            <input
              type="checkbox"
              checked={follow}
              onChange={(e) => {
                setFollow(e.target.checked);
                if (e.target.checked) setUnreadCount(0);
              }}
            />
            Auto-follow
          </label>
          <label className="check" title="Wrap long log messages onto multiple lines">
            <input
              type="checkbox"
              checked={wrapLines}
              onChange={(e) => setWrapLines(e.target.checked)}
            />
            Wrap
          </label>
          <select
            className="select"
            value={levelFilter}
            onChange={(e) => setLevelFilter(e.target.value)}
            aria-label="Filter log level"
            title="Only show messages at this severity"
          >
            <option value="">All levels</option>
            <option value="info">info</option>
            <option value="warn">warn</option>
            <option value="error">error</option>
            <option value="debug">debug</option>
          </select>
          <select
            className="select"
            value={windowLimit}
            onChange={(e) => setWindowLimit(Number(e.target.value))}
            title="Limit rendered log lines in DOM"
            aria-label="Buffer window limit"
          >
            <option value={300}>Latest 300</option>
            <option value={1000}>Latest 1,000</option>
            <option value={0}>All buffered</option>
          </select>
          <div style={{ position: "relative", display: "inline-flex", alignItems: "center" }}>
            <input
              className="input mono"
              placeholder="filter logs…"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Escape") setSearch("");
              }}
              style={{ maxWidth: 140, paddingRight: search ? 22 : undefined }}
              aria-label="Filter log text"
            />
            {search && (
              <button
                type="button"
                onClick={() => setSearch("")}
                style={{
                  position: "absolute",
                  right: 4,
                  background: "transparent",
                  border: "none",
                  color: "var(--text-muted)",
                  cursor: "pointer",
                  padding: "2px 4px",
                  fontSize: 12,
                  lineHeight: 1,
                }}
                title="Clear search"
                aria-label="Clear log search"
              >
                ×
              </button>
            )}
          </div>
          <div className="spacer" />
          <div className="console-actions">
            <button
              className="btn btn--ghost"
              onClick={copyLogs}
              title="Copy visible log lines to clipboard"
              aria-label="Copy logs"
              style={{ fontSize: 12 }}
            >
              <CopyIcon size={12} />
              {copied ? "Copied!" : "Copy"}
            </button>
            <button
              className="btn btn--ghost"
              onClick={downloadLogs}
              disabled={liveLogs.length === 0}
              title={`Download full logs (${liveLogs.length} lines)`}
              aria-label="Download logs"
              style={{ fontSize: 12 }}
            >
              <DownloadIcon size={12} />
              Download
            </button>
            <button
              className="btn btn--ghost"
              onClick={clearLogsView}
              title="Clear view buffer"
              aria-label="Clear view"
              style={{ fontSize: 12 }}
            >
              Clear
            </button>
          </div>
        </div>

        <div className="drawer-console-stage">
          {unreadCount > 0 && !follow && (
            <button
              className="log-unread-badge"
              onClick={jumpToBottom}
              aria-label={`${unreadCount} new log lines, click to jump to bottom`}
            >
              ↓ {unreadCount} new line{unreadCount === 1 ? "" : "s"}
            </button>
          )}
          <div className="log-view" ref={parentRef} onScroll={handleScroll} tabIndex={0} aria-label="Task live execution log stream">
            <div style={{ height: virtualizer.getTotalSize(), position: "relative" }}>
              {virtualizer.getVirtualItems().map((vRow) => {
                const l = displayedLogs[vRow.index];
                if (!l) return null;
                return (
                  <div
                    key={l.seq}
                    ref={wrapLines ? virtualizer.measureElement : undefined}
                    data-index={vRow.index}
                    className={`log-line mono task-log--${l.level} log-line--virtual ${wrapLines ? "is-wrapped" : ""}`}
                    style={{
                      position: "absolute",
                      top: 0,
                      left: 0,
                      width: "100%",
                      transform: `translateY(${vRow.start}px)`,
                    }}
                  >
                    <span className="log-ts">{new Date(l.ts * 1000).toLocaleTimeString()}</span>
                    <span className={`log-level log-level--${l.level}`}>{l.level}</span>
                    <span className="log-msg">{l.msg}</span>
                  </div>
                );
              })}
              {displayedLogs.length === 0 && (
                <div className="log-empty">
                  {liveLogs.length === 0
                    ? "This task has not written any log lines yet. Logs appear here while the tool runs."
                    : "No log lines match the current filter."}
                </div>
              )}
            </div>
          </div>
          <div className="drawer-console-foot mono">
            <span>follow: {follow ? "on" : "paused"}</span>
            <span>wrap: {wrapLines ? "on" : "off"}</span>
            <span>level: {levelFilter || "all"}</span>
            <span className="spacer" />
            <span>tail {windowLimit === 0 ? "all" : windowLimit}</span>
          </div>
        </div>
      </div>
    </div>
  );
}

function DetectionTab({ task, onSaved }: { task: TaskDTO; onSaved: () => void }) {
  const [status, setStatus] = useState(task.detection ?? "");
  const [note, setNote] = useState(task.detectionNote ?? "");
  const [rule, setRule] = useState(task.detectionRule ?? "");
  const [saved, setSaved] = useState<string | null>(null);

  useEffect(() => {
    setStatus(task.detection ?? "");
    setNote(task.detectionNote ?? "");
    setRule(task.detectionRule ?? "");
  }, [task.id, task.detection, task.detectionNote, task.detectionRule]);

  const save = async () => {
    setSaved(null);
    try {
      await taskSetDetection(task.id, status, note, rule);
      setSaved("Saved.");
      onSaved();
    } catch (err) {
      setSaved(String(err));
    }
  };

  return (
    <div className="drawer-section">
      <div className="detection-hero">
        <span className={`detection-orb detection-orb--${status || "unrated"}`} aria-hidden="true">
          <ShieldIcon size={18} />
        </span>
        <div className="detection-hero-copy">
          <span className="drawer-kicker mono">Purple team · ATT&amp;CK coverage</span>
          <div className="detection-title">Did defenders notice this?</div>
          <p className="text-muted settings-note">
            Record whether the blue team detected this activity. Your answer feeds the
            ATT&amp;CK coverage matrix in the exported report.
          </p>
        </div>
        <span className={`pill detection-state detection-state--${status || "unrated"}`}>
          <span className="pill-dot" />
          {status === "detected"
            ? "detected"
            : status === "not_detected"
              ? "missed"
              : status === "unknown"
                ? "not sure"
                : "not rated"}
        </span>
      </div>

      <div className="drawer-panel detection-form">
        <div className="drawer-panel-head">
          <span className="section-label">Your assessment</span>
          <span className="drawer-rule" />
        </div>
        <label className="field">
          <span>Was it detected?</span>
          <select className="input" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="">Not rated yet</option>
            <option value="detected">Yes — detected</option>
            <option value="not_detected">No — missed</option>
            <option value="unknown">Not sure</option>
          </select>
        </label>
        <label className="field">
          <span>Alert or rule name (optional)</span>
          <input
            className="input mono"
            placeholder="e.g. SIEM-RULE-4711, EDR alert xyz"
            value={rule}
            onChange={(e) => setRule(e.target.value)}
          />
        </label>
        <label className="field">
          <span>Notes (optional)</span>
          <textarea
            className="input"
            rows={3}
            placeholder="e.g. caught by a Sigma rule; alert closed as a false positive"
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
        </label>
        <div className="settings-actions">
          <button className="btn btn--primary" onClick={save}>
            Save assessment
          </button>
          {saved && <span className={saved === "Saved." ? "text-ok" : "text-error"}>{saved}</span>}
        </div>
      </div>
    </div>
  );
}

function FilesTab({ taskId }: { taskId: string }) {
  const [files, setFiles] = useState<ArtifactInfo[]>([]);
  const [exportMsg, setExportMsg] = useState<string | null>(null);
  const [preview, setPreview] = useState<{ name: string; dataUrl: string } | null>(null);
  const [hex, setHex] = useState<HexDump | null>(null);

  const openPng = async (f: ArtifactInfo) => {
    if (preview?.name === f.name) {
      setPreview(null);
      return;
    }
    try {
      const dataUrl = await artifactPreview(f.path);
      setPreview({ name: f.name, dataUrl });
    } catch {
      setPreview(null);
    }
  };

  // Hex viewer (M-A): buka/tutup dump untuk artifact biner.
  const openHex = async (f: ArtifactInfo) => {
    if (hex?.path === f.path) {
      setHex(null);
      return;
    }
    try {
      const dump = await artifactHex(f.path, 0, 512);
      setHex(dump);
    } catch {
      setHex(null);
    }
  };

  useEffect(() => {
    let cancelled = false;
    taskArtifacts(taskId)
      .then((f) => {
        if (!cancelled) setFiles(f);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [taskId]);

  const fmtSize = (n: number) => {
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  };

  const exportReport = async () => {
    try {
      const path = await taskExportReport(taskId);
      if (path) setExportMsg(`Report exported: ${path}`);
    } catch (err) {
      setExportMsg(String(err));
    }
  };

  return (
    <div className="drawer-section drawer-section--files">
      <div className="drawer-panel">
        <div className="drawer-panel-head">
          <span className="section-label">Saved files</span>
          <span className="drawer-rule" />
          <span className="drawer-block-meta mono">
            {files.length} file{files.length === 1 ? "" : "s"}
          </span>
        </div>
        <div className="results-toolbar">
          <span className="drawer-kicker mono">
            <FolderIcon size={12} />
            from this run
          </span>
          <div className="spacer" />
          <button
            className="btn btn--ghost"
            onClick={exportReport}
            title="Create a standalone HTML report you can share"
          >
            Export HTML report
          </button>
          {exportMsg && <span className="text-muted settings-note">{exportMsg}</span>}
        </div>
        <div className="artifact-list">
          {files.map((f) => (
            <div key={f.id} className="file-row-wrap">
              <div className="file-row">
                <span className={`artifact-glyph artifact-glyph--${f.kind}`} aria-hidden="true">
                  <FolderIcon size={14} />
                </span>
                <div
                  className={'file-meta' + (f.name.endsWith(".png") ? " file-clickable" : "")}
                  onClick={() => f.name.endsWith(".png") && void openPng(f)}
                  title={f.name.endsWith(".png") ? "Click to preview this image" : undefined}
                >
                  <span className="file-name mono">{f.name}</span>
                  <span className="file-sub text-muted">
                    <span className="artifact-kind mono">{f.kind}</span>
                    {fmtSize(f.sizeBytes)}
                    {f.entries && f.kind !== "image"
                      ? ` · ${f.entries.toLocaleString()} entries`
                      : f.kind === "image" && f.entries
                        ? ` · ${f.entries.toLocaleString()} files`
                        : ""}
                  </span>
                </div>
                <div className="artifact-actions">
                  {f.name.endsWith(".png") && (
                    <button
                      className="btn btn--ghost"
                      onClick={() => void openPng(f)}
                      title={preview?.name === f.name ? "Close preview" : "Preview image"}
                    >
                      {preview?.name === f.name ? "Hide" : "Preview"}
                    </button>
                  )}
                  <button
                    className="btn btn--ghost"
                    onClick={() => workspaceOpen(f.path).catch(() => undefined)}
                    title="Open the folder containing this file"
                  >
                    Show in folder
                  </button>
                </div>
              </div>
              {preview?.name === f.name && (
                <div className="artifact-preview-frame">
                  <div className="artifact-preview-head mono">
                    <span>{f.name}</span>
                    <span>{fmtSize(f.sizeBytes)}</span>
                  </div>
                  <img className="png-preview" src={preview.dataUrl} alt={`Preview ${f.name}`} />
                </div>
              )}
              {f.kind === "binary" && (
                <HexPreview dump={hex && hex.path === f.path ? hex : null} onOpen={() => void openHex(f)} />
              )}
            </div>
          ))}
        </div>
        {files.length === 0 && (
          <div className="drawer-empty-state">
            <span className="drawer-empty-icon" aria-hidden="true">
              <FolderIcon size={18} />
            </span>
            <p className="text-muted">
              <strong>No saved files yet.</strong>
              <br />
              Reports, screenshots, and exports appear here when the task finishes writing them.
            </p>
          </div>
        )}
      </div>
    </div>
  );
}


// HexPreview — viewer ringan artifact biner (M-A): metadata (size, sha256)
// + dump hex/ascii 512 byte pertama. Read-only.
function HexPreview({ dump, onOpen }: { dump: HexDump | null; onOpen: () => void }) {
  if (!dump) {
    return (
      <button className="btn btn--ghost hex-open" onClick={onOpen}>
        Hex view
      </button>
    );
  }
  return (
    <div className="hex-viewer mono">
      <div className="hex-meta">
        <span className="hex-filename">{dump.filename}</span>
        <span>{dump.size.toLocaleString()} bytes</span>
        <span title={dump.sha256}>sha256 {dump.sha256.slice(0, 16)}…</span>
      </div>
      <div className="hex-rows">
        {dump.rows.map((r) => (
          <div key={r.offset} className="hex-row">
            <span className="hex-off">{r.offset.toString(16).padStart(8, "0")}</span>
            <span className="hex-bytes">{r.hex}</span>
            <span className="hex-ascii">{r.ascii}</span>
          </div>
        ))}
        {dump.rows.length === 0 && <p className="text-muted">Empty file.</p>}
      </div>
      <div className="hex-foot">
        <span className="hex-foot-meta mono">offset · bytes · ascii</span>
        <button className="btn btn--ghost" onClick={onOpen}>
          Close
        </button>
      </div>
    </div>
  );
}

function elapsedSecs(createdAt: number, finishedAt?: number, now?: number): string {
  const end = finishedAt ?? now ?? Math.floor(Date.now() / 1000);
  const secs = Math.max(0, Math.floor(end - createdAt));
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m${secs % 60 ? ` ${secs % 60}s` : ""}`;
  return `${Math.floor(mins / 60)}h${mins % 60}m`;
}

// WorkersTab — multi-agent orchestrator & workers fan-out view (PLAN/06 §6).
// Concurrency made visible (X of Y finished), orchestrator as parent,
// isolated worker failures, and per-worker actions.
function WorkersTab({ conversationId }: { conversationId?: string }) {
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
        return workers.filter((w) => w.status === "running" || w.status === "waiting" || w.status === "idle");
      case "finished":
        return workers.filter((w) => w.status === "done" || w.status === "failed" || w.status === "canceled");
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
      case "running": return "working";
      case "waiting": return "waiting";
      case "idle": return "ready";
      case "done": return "finished";
      case "failed": return "failed";
      case "canceled": return "stopped";
      default: return status;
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
          const isTerminal = w.status === "done" || w.status === "failed" || w.status === "canceled";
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

