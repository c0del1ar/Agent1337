/**
 * PlaybookStepper — Visual execution stepper for automated playbooks.
 * Renders step progression, status badges, chained task links,
 * and failure explanations in real time.
 */

import { useMemo } from "react";
import { ListIcon, XIcon } from "./icons";
import { usePlaybookStore } from "../stores/playbookStore";
import { useChatStore } from "../stores/chatStore";

export interface PlaybookStepperProps {
  onOpenTask?: (taskId: string) => void;
}

export function PlaybookStepper({ onOpenTask }: PlaybookStepperProps) {
  const activeConvId = useChatStore((s) => s.activeConvId);
  const activeRun = usePlaybookStore((s) => (activeConvId ? s.activeRuns[activeConvId] : undefined));
  const clearRun = usePlaybookStore((s) => s.clearRun);

  if (!activeRun || !activeConvId) return null;

  const { name, step, total, status, taskId, error } = activeRun;
  const isTerminal = status === "done" || status === "failed";
  const pct = total > 0 ? Math.round((Math.min(step, total) / total) * 100) : 0;

  return (
    <div
      className={`playbook-stepper playbook-stepper--${status}`}
      role="region"
      aria-label={`Playbook execution: ${name}`}
    >
      <div className="playbook-stepper-head">
        <div className="playbook-stepper-title-box">
          <span className="playbook-stepper-icon">
            <ListIcon size={14} />
          </span>
          <span className="playbook-stepper-name mono">{name}</span>
          <span className="playbook-stepper-step mono">
            Step {step}/{total}
          </span>
        </div>

        <div className="playbook-stepper-actions">
          <span className={`playbook-status-pill playbook-status-pill--${status}`}>
            {status === "running" && <span className="playbook-pulse-dot" />}
            {status}
          </span>

          {taskId && onOpenTask && (
            <button
              type="button"
              className="playbook-task-btn mono"
              onClick={() => onOpenTask(taskId)}
              title={`View linked task #${taskId}`}
            >
              Task #{taskId.slice(0, 6)}
            </button>
          )}

          {isTerminal && (
            <button
              type="button"
              className="playbook-dismiss-btn"
              onClick={() => clearRun(activeConvId)}
              title="Dismiss stepper"
              aria-label="Dismiss playbook stepper"
            >
              <XIcon size={12} />
            </button>
          )}
        </div>
      </div>

      {/* Progress track */}
      <div className="playbook-progress-track">
        <div
          className="playbook-progress-bar"
          style={{ width: `${pct}%` }}
          aria-valuenow={pct}
          aria-valuemin={0}
          aria-valuemax={100}
        />
      </div>

      {error && (
        <div className="playbook-error-banner">
          <span>{error}</span>
        </div>
      )}
    </div>
  );
}
