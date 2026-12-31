import { useCallback, useEffect, useId, useMemo, useState } from "react";
import { CheckIcon, ChevronDownIcon, ChevronRightIcon, CopyIcon } from "../icons";
import {
  taskGet,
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
import { workStepLabel, workStepStatus } from "./workStepStatus";
import { getTaskRevision, useTaskStore } from "../../stores/taskStore";
import { toolDisplayName } from "../TaskCard";
import { ElapsedTimer } from "../ElapsedTimer";
import { ChatErrorCard } from "../ChatErrorCard";
import { InvocationLine, ToolInvocationBlock } from "../ToolInvocation";
import { buildInvocation } from "../../lib/toolInvocation";
import { ToolOutput } from "./ToolOutput";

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
  const statusId = useId();

  const taskId = result?.taskId;
  const task = useTaskStore((s) => (taskId ? s.tasks[taskId] : undefined));

  // A delayed history read must never replace a newer task or gate decision.
  useEffect(() => {
    if (taskId && !task) {
      const revision = getTaskRevision(taskId);
      let stale = false;
      taskGet(taskId)
        .then((t) => {
          if (!stale && t?.id === taskId && getTaskRevision(taskId) === revision) {
            useTaskStore.getState().applyCreated(t);
          }
        })
        .catch(() => undefined);
      return () => { stale = true; };
    }
  }, [taskId, task]);

  const status = workStepStatus(result, task);
  const statusText = workStepLabel(status, task);
  const isError = status === "failed" || status === "rejected";
  const isDone = status === "completed" || status === "completed_with_errors";
  const isRunning = status === "running" || status === "queued" || status === "canceling";
  // A saved summary alone cannot authorize an interactive approval prompt.
  const isGate = status === "pending_confirmation" &&
    (task?.status === "pending_confirmation" || result?.status === "pending_confirmation") &&
    !task?.gateDecision;
  const hasIssues = isError || status === "completed_with_errors";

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
        status,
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
    [call, result, status, task, taskId],
  );

  const failureReason = hasIssues ? task?.failReason || result?.error : undefined;
  const [logDetails, setLogDetails] = useState(false);
  const pendingDecision = taskId ? getPendingGateDecision(taskId) : null;
  const busyDecision = gateBusy ?? pendingDecision;

  return (
    <div
      className={`pp-trace zcode-tool ${
        hasIssues
          ? "zcode-tool--error"
          : isGate
            ? "zcode-tool--gate"
            : isDone
              ? "zcode-tool--done"
              : isRunning ? "zcode-tool--running" : "zcode-tool--inactive"
      } ${expanded ? "is-expanded" : ""} ${isPipeline ? "zcode-tool--pipeline" : ""}`}
      data-testid="zcode-tool-row"
    >
      {isPipeline && typeof stepIndex === "number" && (
        <span
          className={`zcode-pipeline-step-badge mono ${
            hasIssues ? "badge--error" : isDone ? "badge--done" : isRunning ? "badge--running" : ""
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
          aria-describedby={statusId}
        >
          <span className={`zcode-tool-chevron ${expanded ? "is-expanded" : ""}`} aria-hidden="true">
            {expanded ? <ChevronDownIcon size={13} /> : <ChevronRightIcon size={13} />}
          </span>
          <span className="zcode-tool-icon" aria-hidden="true">
            {isGate ? (
              <span className="text-warn">⚠</span>
            ) : isRunning ? (
              <span className="chat-progress-indicator" aria-hidden="true" />
            ) : isError ? (
              <span className="text-error">✗</span>
            ) : status === "completed" ? (
              <span className="text-ok">✓</span>
            ) : <span>–</span>}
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
          {" "}<span className="zcode-tool-name">{toolDisplayName(call.name)}</span>{" "}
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
            id={statusId}
            className={`zcode-status-tag ${
              hasIssues ? "tag--error" : isDone ? "tag--ok" : isGate ? "tag--warn" : "tag--info"
            }`}
          >
            {statusText}
          </span>
          {taskId && onOpenTask && (
            <button
              type="button"
              className="zcode-tool-open-btn"
              onClick={() => onOpenTask(taskId)}
              title="Inspect background task details"
              aria-label={`Task details for ${toolDisplayName(call.name)}`}
            >
              Task details <span aria-hidden="true">↗</span>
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
        <div className="chat-gate-approval">
          <div className="zcode-gate-reason">
            <span className="zcode-gate-reason-text">
              {task?.gateReason || "This tool needs your approval before it can run."}
            </span>
            {task?.gateSubject && (
              <div className="zcode-gate-subject mono" tabIndex={0} role="region" aria-label="Approval target">
                {task.gateSubject}
              </div>
            )}
            <span className="zcode-gate-consequence">
              Allow runs {toolDisplayName(call.name)}. Deny cancels it. The agent resumes
              after your decision.
            </span>
          </div>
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
          {(isError || failureReason) && (
            <ChatErrorCard
              title={
                status === "failed" ? `${toolDisplayName(call.name)} Execution Failed` : statusText
              }
              message={failureReason || (status === "rejected" ? "The request was rejected." : "Tool execution failed")}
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
                <span className="mono zcode-metric-val">{statusText}</span>
              </div>
              {(isRunning || (task.startedAt && task.finishedAt && task.finishedAt > task.startedAt)) ? (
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
              ) : null}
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

          <ToolOutput key={taskId} taskId={taskId} showDetails={logDetails}
            onToggleDetails={() => setLogDetails((shown) => !shown)}
            emptyText={isRunning ? "Waiting for output logs…"
              : isDone ? "Completed without additional stdout." : "No output logs recorded."}
          />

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
