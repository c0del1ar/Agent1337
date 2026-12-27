import { useCallback, useMemo, useState } from "react";
import type { TaskDTO } from "../lib/wails";
import { useTaskStore } from "../stores/taskStore";
import {
  decideTaskGate,
  isGateDecisionFailure,
  isGateDecisionPending,
  type GateDecision,
} from "../app/security/gateDecisionCoordinator";
import { toolDisplayName } from "./TaskCard";
import { ShieldIcon } from "./icons";

export interface OperationsApprovalsProps {
  onOpenTask: (taskId: string) => void;
  onOpenRun?: (runId: string) => void;
}

export function OperationsApprovals({ onOpenTask, onOpenRun }: OperationsApprovalsProps) {
  const tasks = useTaskStore((s) => s.tasks);
  const [busy, setBusy] = useState<Record<string, boolean>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});

  const pending = useMemo(
    () =>
      Object.values(tasks)
        .filter((t) => t.status === "pending_confirmation" && !t.gateDecision)
        .sort((a, b) => (b.createdAt ?? 0) - (a.createdAt ?? 0)),
    [tasks],
  );

  const decide = useCallback(
    async (task: TaskDTO, decision: GateDecision) => {
      if (busy[task.id] || isGateDecisionPending(task.id)) return;
      setBusy((m) => ({ ...m, [task.id]: true }));
      setErrors((m) => {
        const next = { ...m };
        delete next[task.id];
        return next;
      });
      try {
        const outcome = await decideTaskGate(task.id, decision);
        if (isGateDecisionFailure(outcome)) {
          setErrors((m) => ({ ...m, [task.id]: outcome.error }));
        }
      } finally {
        setBusy((m) => {
          const next = { ...m };
          delete next[task.id];
          return next;
        });
      }
    },
    [busy],
  );

  return (
    <div className="ops-panel">
      <div className="ops-panel-head">
        <div>
          <div className="section-label">Approvals</div>
          <p className="project-panel-sub">
            Each card is one independent confirmation gate from the task manager. Decide per gate;
            other gates, Runs, and tasks are never approved or denied in bulk here.
          </p>
        </div>
        <span className="mono ops-count">{pending.length} pending</span>
      </div>

      {pending.length === 0 ? (
        <div className="runs-empty">
          <span className="runs-empty-icon" aria-hidden="true">
            <ShieldIcon size={18} />
          </span>
          <strong>No pending approvals</strong>
          <p>
            High-risk tool calls and cautious-mode actions appear here when the gateway parks a task
            for user confirmation. Each decision is recorded in the audit log.
          </p>
        </div>
      ) : (
        <ul className="ops-list">
          {pending.map((t) => {
            const level = (t.gateLevel || "high").toLowerCase();
            const isBusy = Boolean(busy[t.id]);
            return (
              <li key={t.id} className="ops-approval-card">
                <div className="ops-row-top">
                  <span className="run-entity-title">{toolDisplayName(t.tool)}</span>
                  <span className={`pill ${level === "high" ? "pill--danger" : "pill--warn"} mono`}>
                    {level} risk
                  </span>
                  <span className="mono ops-id">{t.id}</span>
                </div>
                <p className="ops-approval-reason">
                  {t.gateReason || "This action requires explicit user authorization before execution."}
                </p>
                {t.gateSubject && <code className="ops-approval-subject mono">{t.gateSubject}</code>}
                <div className="ops-row-meta mono">
                  {t.runId && <span>Run {t.runId}</span>}
                  {t.conversationId && <span>· Chat {t.conversationId}</span>}
                  <span>· {new Date((t.createdAt ?? 0) * 1000).toLocaleString()}</span>
                </div>
                {errors[t.id] && <div className="ops-row-error" role="alert">{errors[t.id]}</div>}
                <div className="ops-approval-actions">
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => onOpenTask(t.id)}
                    disabled={isBusy}
                  >
                    Open task
                  </button>
                  {t.runId && onOpenRun && (
                    <button
                      type="button"
                      className="btn btn--ghost btn--sm"
                      onClick={() => onOpenRun(t.runId!)}
                      disabled={isBusy}
                    >
                      Open run
                    </button>
                  )}
                  <span className="ops-approval-spacer" />
                  <button
                    type="button"
                    className="btn btn--danger btn--sm"
                    onClick={() => void decide(t, "denied")}
                    disabled={isBusy}
                  >
                    {isBusy ? "…" : "Deny"}
                  </button>
                  <button
                    type="button"
                    className="btn btn--primary btn--sm"
                    onClick={() => void decide(t, "approved")}
                    disabled={isBusy}
                  >
                    {isBusy ? "…" : "Approve"}
                  </button>
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
