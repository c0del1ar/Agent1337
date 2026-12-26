import { useMemo, useState } from "react";
import {
  AlertTriangleIcon,
  CheckIcon,
  ClockIcon,
  CopyIcon,
  FolderIcon,
} from "../icons";
import { statusLabel, toolDisplayName } from "../TaskCard";
import { workspaceOpen, type TaskDTO } from "../../lib/wails";
import {
  counterMeta,
  fmtDuration,
  fmtStamp,
  fmtTime,
  runStatusCopy,
  SummaryTabIcon,
} from "./format";
import type { Tab } from "./types";

export function OverviewTab({
  task,
  onApprove,
  onDeny,
  gateBusy,
  gateError,
  onOpenTab,
  onOpenRun,
}: {
  task: TaskDTO;
  onApprove?: () => void;
  onDeny?: () => void;
  gateBusy?: "approved" | "denied" | null;
  gateError?: string | null;
  onOpenTab: (tab: Tab) => void;
  onOpenRun?: (runId: string) => void;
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
    navigator.clipboard
      ?.writeText(text)
      .then(() => {
        setCopiedSummary(true);
        setTimeout(() => setCopiedSummary(false), 1600);
      })
      .catch(() => undefined);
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
    nextSteps.push({
      tab: "results",
      label: "View results",
      hint: "Every row the tool recorded",
      primary: task.status === "completed",
    });
  }
  nextSteps.push({
    tab: "logs",
    label: "Open logs",
    hint: "Raw output and errors",
    primary: task.status === "failed" || task.status === "completed_with_errors",
  });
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
                    disabled={Boolean(gateBusy)}
                    aria-label="Run anyway unconfined"
                  >
                    {gateBusy === "approved" ? "Approving…" : "Approve & run"}
                  </button>
                  <button
                    className="btn btn--danger"
                    onClick={onDeny}
                    disabled={Boolean(gateBusy)}
                    aria-label="Deny and cancel task"
                  >
                    {gateBusy === "denied" ? "Denying…" : "Deny & cancel"}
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
            {gateError && (
              <div
                className="task-gate-error text-error text-xs"
                role="alert"
                style={{ marginTop: 8 }}
              >
                {gateError}
              </div>
            )}
          </div>
        </div>
      )}

      <section className={`run-summary run-summary--${statusCopy.tone}`} aria-label="Task summary">
        <div className="run-summary-head">
          <span className="run-summary-icon" aria-hidden="true">
            <SummaryTabIcon tone={statusCopy.tone} />
          </span>
          <div className="run-summary-copy">
            <span className="run-summary-kicker mono">
              <span className={`signal-led ${active ? "is-live" : "is-idle"}`} />
              Task summary
            </span>
            <h2 className="run-summary-title">{statusCopy.title}</h2>
            <p className="run-summary-body">{statusCopy.body}</p>
          </div>
          <button
            type="button"
            className="btn btn--ghost run-summary-copy-btn"
            onClick={copySummary}
            title="Copy a plain-text summary of this task"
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
              const tone =
                value === 0 && (meta.tone === "error" || meta.tone === "warn")
                  ? "muted"
                  : meta.tone ?? "info";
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
        {task.runId && (
          <div className="kv">
            <span className="kv-key">Execution Run</span>
            <span className="kv-val mono kv-path">{task.runId}</span>
            {onOpenRun && (
              <button
                type="button"
                className="kv-action"
                onClick={() => onOpenRun(task.runId!)}
                title="Open this task's Run in Operations"
                aria-label="Open execution Run in Operations"
              >
                Open run
              </button>
            )}
          </div>
        )}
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
          These are the exact settings this run used. Keep them handy if you want to repeat the run
          with one value changed.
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
