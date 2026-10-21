import { useCallback, useEffect, useMemo, useState } from "react";
import { CheckIcon, ChevronDownIcon, ChevronRightIcon, CopyIcon } from "../icons";
import {
  taskApprove,
  taskDeny,
  taskGet,
  taskLogTail,
  type ToolCallRecord,
  type ToolResultRecord,
} from "../../lib/wails";
import { resetLiveLogs, useTaskStore } from "../../stores/taskStore";
import { toolDisplayName } from "../TaskCard";
import { ElapsedTimer } from "../ElapsedTimer";
import { ChatErrorCard } from "../ChatErrorCard";
import { InvocationLine, ToolInvocationBlock } from "../ToolInvocation";
import { buildInvocation } from "../../lib/toolInvocation";
import { LOG_RENDER_MAX, LOG_TAIL_LINES } from "./constants";

export function ZCodeToolRow({
  call,
  result,
  onOpenTask,
  isPipeline,
  stepIndex,
  isLastStep,
}: {
  call: ToolCallRecord;
  result?: ToolResultRecord;
  onOpenTask?: ((id: string) => void) | null;
  isPipeline?: boolean;
  stepIndex?: number;
  isLastStep?: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const [copiedInfo, setCopiedInfo] = useState(false);

  const taskId = result?.taskId;
  const task = useTaskStore((s) => (taskId ? s.tasks[taskId] : undefined));
  const liveLogs = useTaskStore((s) => (taskId ? s.liveLogs[taskId] : undefined));
  const activity = useTaskStore((s) => (taskId ? s.activity[taskId] : undefined));

  // If taskId exists but task is not in store, fetch it
  useEffect(() => {
    if (taskId && !task) {
      taskGet(taskId)
        .then((t) => {
          if (t) useTaskStore.getState().applyCreated(t);
        })
        .catch(() => undefined);
    }
  }, [taskId, task]);

  const logs = useMemo(() => {
    // liveLogs diisi event task:log, jadi hanya ada selama task berjalan di
    // sesi ini. Untuk task yang dibaca ulang dari riwayat, buffer kosong —
    // tail-nya diambil dari DB saat foldout dibuka (lihat efek di bawah).
    if (liveLogs && liveLogs.length > 0) {
      return liveLogs;
    }
    return activity ?? [];
  }, [liveLogs, activity]);

  // Muat tail log dari DB saat foldout pertama kali dibuka.
  //
  // Tanpa ini, tool row dari riwayat selalu tampil "completed without
  // additional stdout" padahal task-nya menulis ratusan baris: event
  // task:log hanya mengisi buffer selama proses berjalan, dan baris DB
  // tidak pernah dibaca oleh komponen ini. Drawer task sudah memuat tail
  // dengan cara yang sama; di sini fetch-nya ditunda sampai user benar-benar
  // membuka foldout supaya percakapan panjang tidak memicu N query.
  const [logsLoading, setLogsLoading] = useState(false);

  useEffect(() => {
    if (!expanded || !taskId) return;
    // Buffer live sudah otoritatif kalau ada isinya: menimpanya dengan tail
    // DB bisa menghapus baris yang lebih baru dari waktu fetch.
    const current = useTaskStore.getState().liveLogs[taskId];
    if (current && current.length > 0) return;
    // Tanpa penanda ini, foldout sempat menampilkan "completed without
    // additional stdout" sebelum baris DB tiba — pesan yang salah, bukan
    // sekadar kosong.
    setLogsLoading(true);
    taskLogTail(taskId, LOG_TAIL_LINES)
      .then((lines) => {
        if (lines.length === 0) return;
        // Sumber lain (event live) bisa mengisi buffer selama fetch
        // berlangsung; jangan menimpanya.
        const now = useTaskStore.getState().liveLogs[taskId];
        if (now && now.length > 0) return;
        resetLiveLogs(taskId, lines);
      })
      .catch(() => undefined)
      .finally(() => setLogsLoading(false));
  }, [expanded, taskId]);

  // Terminal di foldout punya tinggi tetap dan scroll sendiri; tampilkan
  // ekor yang muat di layar, bukan seluruh buffer 2000 baris.
  const visibleLogs = logs.length > LOG_RENDER_MAX ? logs.slice(-LOG_RENDER_MAX) : logs;

  const isError =
    result?.status === "error" ||
    result?.status === "failed" ||
    result?.status === "rejected" ||
    task?.status === "failed" ||
    task?.status === "canceled" ||
    task?.gateDecision === "denied";

  const isDone =
    !isError &&
    (result?.status === "completed" ||
      result?.status === "ok" ||
      task?.status === "completed" ||
      task?.status === "completed_with_errors");

  // An active gate is ONLY pending when neither approved nor denied and not already terminated/running
  const isGate =
    !isDone &&
    !isError &&
    (result?.status === "pending_confirmation" || task?.status === "pending_confirmation") &&
    task?.gateDecision !== "approved" &&
    task?.gateDecision !== "denied" &&
    task?.status !== "running" &&
    task?.status !== "queued";

  const isRunning =
    !isDone &&
    !isError &&
    !isGate &&
    (result?.status === "running" ||
      result?.status === "queued" ||
      task?.status === "running" ||
      task?.status === "queued" ||
      task?.gateDecision === "approved" ||
      !result);

  const invocation = useMemo(() => buildInvocation(call.name, call.args), [call.name, call.args]);
  const isBackgroundTask = Boolean(taskId);

  const handleAllow = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      if (!taskId) return;
      useTaskStore.getState().applyGateDecision({ taskId, decision: "approved" });
      taskApprove(taskId).catch(() => undefined);
    },
    [taskId],
  );

  const handleDeny = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      if (!taskId) return;
      useTaskStore
        .getState()
        .applyGateDecision({ taskId, decision: "denied", reason: "denied_by_user" });
      taskDeny(taskId, "denied_by_user").catch(() => undefined);
    },
    [taskId],
  );

  const handleCopyInfo = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      const payload: Record<string, unknown> = {
        tool: call.name,
        status: result?.status ?? task?.status ?? "unknown",
      };
      if (taskId) payload.taskId = taskId;
      if (call.args) payload.args = call.args;
      if (result?.error || task?.failReason) payload.error = result?.error || task?.failReason;
      if (task?.done !== undefined) payload.done = task.done;
      if (task?.total !== undefined) payload.total = task.total;
      if (task?.counters && Object.keys(task.counters).length > 0) payload.counters = task.counters;

      navigator.clipboard?.writeText(JSON.stringify(payload, null, 2)).then(() => {
        setCopiedInfo(true);
        setTimeout(() => setCopiedInfo(false), 2000);
      });
    },
    [call, result, task, taskId],
  );

  return (
    <div
      className={`zcode-tool ${
        isError ? "zcode-tool--error" : isDone ? "zcode-tool--done" : "zcode-tool--running"
      } ${expanded ? "is-expanded" : ""} ${isPipeline ? "zcode-tool--pipeline" : ""}`}
      data-testid="zcode-tool-row"
    >
      {isPipeline && typeof stepIndex === "number" && (
        <span
          className={`zcode-pipeline-step-badge mono ${
            isError ? "badge--error" : isDone ? "badge--done" : "badge--running"
          }`}
          title={`Step ${stepIndex}: ${toolDisplayName(call.name)}`}
        >
          {stepIndex}
        </span>
      )}
      <div
        className="zcode-tool-header"
        onClick={() => setExpanded((prev) => !prev)}
        role="button"
        tabIndex={0}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            setExpanded((prev) => !prev);
          }
        }}
        aria-expanded={expanded}
        aria-label={`${toolDisplayName(call.name)} details`}
      >
        <div className="zcode-tool-main">
          <button
            type="button"
            className={`zcode-tool-chevron ${expanded ? "is-expanded" : ""}`}
            onClick={(e) => {
              e.stopPropagation();
              setExpanded((prev) => !prev);
            }}
            aria-label={expanded ? "Collapse details" : "Expand details"}
            title={expanded ? "Collapse details" : "Expand output & arguments"}
          >
            {expanded ? <ChevronDownIcon size={13} /> : <ChevronRightIcon size={13} />}
          </button>
          <span className="zcode-tool-icon">
            {isRunning ? (
              <span className="zcode-spin">⟳</span>
            ) : isError ? (
              <span className="text-error">✗</span>
            ) : isGate ? (
              <span className="text-warn">⚠</span>
            ) : (
              <span className="text-ok">✓</span>
            )}
          </span>
          <span
            className={`zcode-badge ${isBackgroundTask ? "zcode-badge--task" : "zcode-badge--tool"}`}
            title={
              isBackgroundTask
                ? "Background Task (runs independently, tracks output/logs)"
                : "Inline Tool Execution"
            }
          >
            {isBackgroundTask ? "Task" : "Tool"}
          </span>
          <span className="zcode-tool-name">{toolDisplayName(call.name)}</span>
          <InvocationLine invocation={invocation} />
        </div>
        <div className="zcode-tool-actions" onClick={(e) => e.stopPropagation()}>
          {isBackgroundTask && (
            <ElapsedTimer
              startedAt={task?.startedAt}
              finishedAt={task?.finishedAt}
              createdAt={task?.createdAt}
              active={isRunning}
              compact
            />
          )}
          <span
            className={`zcode-status-tag ${
              isError ? "tag--error" : isDone ? "tag--ok" : isGate ? "tag--warn" : "tag--info"
            }`}
          >
            {isGate
              ? "Needs approval"
              : task?.gateDecision === "denied" || task?.status === "canceled"
                ? "Denied by user"
                : isError
                  ? task?.failReason || result?.error || "failed"
                  : isDone
                    ? task?.status === "completed_with_errors"
                      ? "done (errors)"
                      : "completed"
                    : task?.gateDecision === "approved" &&
                        (task?.status === "queued" || !task?.status)
                      ? "Approved · Queued"
                      : task?.status === "running" || (!result && isRunning)
                        ? "running…"
                        : task?.status ||
                          (result?.status && result.status !== "pending_confirmation"
                            ? result.status
                            : "running…")}
          </span>
          {isGate && taskId && (
            <div className="zcode-gate-btns">
              <button type="button" className="btn btn--primary zcode-btn-sm" onClick={handleAllow}>
                Allow
              </button>
              <button type="button" className="btn btn--danger zcode-btn-sm" onClick={handleDeny}>
                Deny
              </button>
            </div>
          )}
          {taskId && onOpenTask && (
            <button
              type="button"
              className="zcode-tool-open-btn"
              onClick={() => onOpenTask(taskId)}
              title="Inspect background task details"
              aria-label={`Open ${call.name} task details`}
            >
              Task details ↗
            </button>
          )}
        </div>
      </div>

      {typeof task?.done === "number" &&
        typeof task?.total === "number" &&
        task.total > 0 &&
        (isRunning || isDone) && (
          <div className="zcode-tool-progress" aria-hidden="true">
            <span
              className="zcode-tool-progress-fill"
              style={{ transform: `scaleX(${Math.min(1, task.done / task.total)})` }}
            />
          </div>
        )}

      {expanded && (
        <div
          className="zcode-tool-foldout"
          onClick={(e) => e.stopPropagation()}
          role="region"
          aria-label={`${call.name} details`}
        >
          {(isError || result?.error || task?.failReason) && (
            <ChatErrorCard
              title={
                call.name ? `${toolDisplayName(call.name)} Execution Failed` : "Tool Execution Failed"
              }
              message={result?.error || task?.failReason || "Tool execution failed"}
              className="zcode-tool-error-card zcode-foldout-error"
            />
          )}

          {call.args && Object.keys(call.args).length > 0 && (
            <ToolInvocationBlock invocation={invocation} args={call.args} />
          )}

          {task && (
            <div className="zcode-foldout-metrics">
              <div className="zcode-metric-item">
                <span className="zcode-metric-label">status</span>
                <span className="mono zcode-metric-val">{task.status}</span>
              </div>
              <div className="zcode-metric-item">
                <span className="zcode-metric-label">{isRunning ? "elapsed" : "duration"}</span>
                <span className="mono zcode-metric-val">
                  <ElapsedTimer
                    startedAt={task.startedAt}
                    finishedAt={task.finishedAt}
                    createdAt={task.createdAt}
                    active={isRunning}
                  />
                </span>
              </div>
              {typeof task.done === "number" &&
                typeof task.total === "number" &&
                task.total > 0 && (
                  <div className="zcode-metric-item">
                    <span className="zcode-metric-label">progress</span>
                    <span className="mono zcode-metric-val">
                      {task.done} / {task.total} ({Math.round((task.done / task.total) * 100)}%)
                    </span>
                  </div>
                )}
              {task.startedAt ? (
                <div className="zcode-metric-item">
                  <span className="zcode-metric-label">started</span>
                  <span className="mono zcode-metric-val">
                    {new Date(
                      task.startedAt > 1e11 ? task.startedAt : task.startedAt * 1000,
                    ).toLocaleTimeString()}
                  </span>
                </div>
              ) : null}
              {task.counters && Object.keys(task.counters).length > 0 && (
                <div className="zcode-metric-counters">
                  {Object.entries(task.counters).map(([key, val]) => (
                    <span key={key} className="zcode-counter-badge mono">
                      <span className="zcode-counter-key">{key}</span>{" "}
                      <span className="zcode-counter-val">{val}</span>
                    </span>
                  ))}
                </div>
              )}
            </div>
          )}

          <div className="zcode-foldout-section">
            <div className="zcode-foldout-section-title">
              <span>Live Output</span>
              {logs.length > 0 && (
                <span className="zcode-foldout-count">
                  {logs.length > visibleLogs.length
                    ? `last ${visibleLogs.length} of ${logs.length}`
                    : `${logs.length} lines`}
                </span>
              )}
            </div>
            {visibleLogs.length > 0 ? (
              <div className="zcode-foldout-terminal mono">
                {visibleLogs.map((l) => (
                  <div key={l.seq} className={`zcode-terminal-line zcode-log--${l.level}`}>
                    <span className="zcode-term-ts">
                      {new Date(l.ts > 1e11 ? l.ts : l.ts * 1000).toLocaleTimeString()}
                    </span>
                    <span className="zcode-term-level">{l.level.toUpperCase()}</span>
                    <span className="zcode-term-msg">{l.msg}</span>
                  </div>
                ))}
              </div>
            ) : (
              <div className="zcode-foldout-empty mono">
                {logsLoading
                  ? "Loading output…"
                  : isRunning
                    ? "Waiting for output logs…"
                    : isDone
                      ? "Completed without additional stdout."
                      : "No output logs recorded."}
              </div>
            )}
          </div>

          <div className="zcode-foldout-footer">
            {taskId && onOpenTask && (
              <button
                type="button"
                className="btn btn--secondary zcode-foldout-action-btn"
                onClick={() => onOpenTask(taskId)}
                title="Inspect full details, artifacts, and complete log stream in drawer"
                aria-label="Open task in drawer"
              >
                Open in drawer ↗
              </button>
            )}
            <button
              type="button"
              className={`btn btn--ghost zcode-foldout-action-btn ${copiedInfo ? "is-copied" : ""}`}
              onClick={handleCopyInfo}
              title="Copy tool execution info to clipboard"
              aria-label="Copy tool execution info"
            >
              {copiedInfo ? (
                <>
                  <CheckIcon size={12} className="text-ok" />
                  <span>Copied!</span>
                </>
              ) : (
                <>
                  <CopyIcon size={12} />
                  <span>Copy info</span>
                </>
              )}
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
