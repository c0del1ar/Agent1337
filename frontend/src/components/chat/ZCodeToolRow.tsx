import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { CheckIcon, ChevronDownIcon, ChevronRightIcon, CopyIcon } from "../icons";
import {
  taskGet,
  taskLogTail,
  type ToolCallRecord,
  type ToolResultRecord,
} from "../../lib/wails";
import {
  decideTaskGate,
  getPendingGateDecision,
  isGateDecisionFailure,
  isGateDecisionPending,
  type GateDecision,
} from "../../app/security/gateDecisionCoordinator";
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
  const [gateBusy, setGateBusy] = useState<GateDecision | null>(null);
  const [gateError, setGateError] = useState<string | null>(null);
  const [gateFailed, setGateFailed] = useState<"approved" | "denied" | null>(null);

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

  const handleGateDecision = useCallback(
    async (decision: GateDecision) => {
      if (!taskId || gateBusy || isGateDecisionPending(taskId)) return;
      setGateBusy(decision);
      setGateError(null);
      setGateFailed(null);
      try {
        const outcome = await decideTaskGate(taskId, decision);
        if (isGateDecisionFailure(outcome)) {
          // Coordinator sudah rollback/reconcile; jangan pernah mengklaim
          // Approved/Denied saat backend menolak permintaan.
          setGateFailed(decision);
          setGateError(
            `Could not ${decision === "approved" ? "approve" : "deny"} ${toolDisplayName(call.name)} — ${outcome.error || "the backend did not respond"}.`,
          );
        }
      } finally {
        setGateBusy(null);
      }
    },
    [taskId, gateBusy, call.name],
  );

  const handleAllow = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      void handleGateDecision("approved");
    },
    [handleGateDecision],
  );

  const handleDeny = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      void handleGateDecision("denied");
    },
    [handleGateDecision],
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

  const statusText = isGate
    ? "Needs approval"
    : task?.gateDecision === "denied" || task?.status === "canceled"
      ? "Denied by user"
      : isError
        ? "Failed"
        : isDone
          ? task?.status === "completed_with_errors"
            ? "Completed with errors"
            : "Completed"
          : task?.gateDecision === "approved" &&
              (task?.status === "queued" || !task?.status)
            ? "Approved · Queued"
            : task?.status === "running" || (!result && isRunning)
              ? "running…"
              : task?.status ||
                (result?.status && result.status !== "pending_confirmation"
                  ? result.status
                  : "running…");

  const failureReason = isError ? task?.failReason || result?.error : undefined;
  const [logDetails, setLogDetails] = useState(false);
  const [copiedOutput, setCopiedOutput] = useState(false);
  const terminalRef = useRef<HTMLDivElement>(null);
  const followOutput = useRef(true);
  useEffect(() => {
    const terminal = terminalRef.current;
    if (terminal && followOutput.current) terminal.scrollTop = terminal.scrollHeight;
  }, [visibleLogs, expanded]);

  const pendingDecision = taskId ? getPendingGateDecision(taskId) : null;
  const busyDecision = gateBusy ?? pendingDecision;

  return (
    <div
      className={`pp-trace zcode-tool ${
        isError
          ? "zcode-tool--error"
          : isGate
            ? "zcode-tool--gate"
            : isDone
              ? "zcode-tool--done"
              : "zcode-tool--running"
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
      <div className="zcode-tool-header">
        <button
          type="button"
          className="zcode-tool-main zcode-tool-toggle"
          onClick={() => setExpanded((prev) => !prev)}
          aria-expanded={expanded}
          aria-label={`${toolDisplayName(call.name)} — ${statusText}. ${expanded ? "Collapse" : "Expand"} details`}
        >
          <span className={`zcode-tool-chevron ${expanded ? "is-expanded" : ""}`} aria-hidden="true">
            {expanded ? <ChevronDownIcon size={13} /> : <ChevronRightIcon size={13} />}
          </span>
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
        </button>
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
            {statusText}
          </span>
          {isGate && taskId && (
            <div className="zcode-gate-btns">
              <button
                type="button"
                className="btn btn--primary zcode-btn-sm"
                onClick={handleAllow}
                disabled={busyDecision !== null}
              >
                {busyDecision === "approved" ? "Approving…" : "Allow"}
              </button>
              <button
                type="button"
                className="btn btn--danger zcode-btn-sm"
                onClick={handleDeny}
                disabled={busyDecision !== null}
              >
                {busyDecision === "denied" ? "Denying…" : "Deny"}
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

      {failureReason && !expanded && (
        <p className="chat-tool-failure">
          {failureReason.length > 220 ? failureReason.slice(0, 220) + "…" : failureReason}
        </p>
      )}
      {isGate && taskId && (
        <div className="zcode-gate-reason" role="status">
          <span className="zcode-gate-reason-text">
            {task?.gateReason || "This tool needs your approval before it can run."}
          </span>
          {task?.gateSubject && (
            <span className="zcode-gate-subject mono">{task.gateSubject}</span>
          )}
          <span className="zcode-gate-consequence">
            Allow runs {toolDisplayName(call.name)}; Deny cancels it. The agent resumes
            automatically after your decision.
          </span>
        </div>
      )}
      {gateError && (
        <div className="zcode-gate-error" role="alert">
          <span>{gateError}</span>
          {gateFailed && (
            <button
              type="button"
              className="btn btn--ghost zcode-btn-sm"
              onClick={(e) => {
                e.stopPropagation();
                void handleGateDecision(gateFailed);
              }}
            >
              Retry
            </button>
          )}
        </div>
      )}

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
              <>
                <div className="chat-output-actions">
                  <button type="button" onClick={() => setLogDetails((shown) => !shown)} aria-pressed={logDetails}>Log details</button>
                  <button type="button" onClick={() => {
                    followOutput.current = true;
                    const terminal = terminalRef.current;
                    if (terminal) terminal.scrollTop = terminal.scrollHeight;
                  }}>Jump to latest</button>
                  <button type="button" onClick={() => void navigator.clipboard?.writeText(
                    visibleLogs.map((line) => line.msg).join("\n"),
                  ).then(() => setCopiedOutput(true)).catch(() => setCopiedOutput(false))}>Copy output</button>
                  <span className="sr-only" role="status">{copiedOutput ? "Output copied" : ""}</span>
                </div>
                <div className="zcode-foldout-terminal mono" ref={terminalRef} onScroll={(event) => {
                  const terminal = event.currentTarget;
                  followOutput.current = terminal.scrollHeight - terminal.scrollTop - terminal.clientHeight < 24;
                }}>
                  {visibleLogs.map((line) => (
                    <div key={line.seq} className={logDetails ? `zcode-terminal-line zcode-log--${line.level}` : "chat-terminal-line"}>
                      {logDetails && (
                        <>
                          <span className="zcode-term-ts">
                            {new Date(line.ts > 1e11 ? line.ts : line.ts * 1000).toLocaleTimeString()}
                          </span>
                          <span className="zcode-term-level">{line.level.toUpperCase()}</span>
                        </>
                      )}
                      <span className="zcode-term-msg">{line.msg}</span>
                    </div>
                  ))}
                </div>
              </>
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
                aria-label="Open task details"
              >
                Task details ↗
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
