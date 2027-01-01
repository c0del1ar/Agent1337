import type { TaskDTO, ToolResultRecord } from "../../lib/wails";

const labels = {
  completed: "Completed",
  completed_with_errors: "Completed with errors",
  failed: "Failed",
  rejected: "Rejected",
  denied: "Denied by user",
  canceled: "Canceled",
  canceling: "Canceling",
  paused: "Paused",
  pending_confirmation: "Needs approval",
  queued: "Queued",
  running: "Running",
  unconfirmed: "No confirmed result",
};

type StepStatus = keyof typeof labels;

/** A background call can return ok as soon as the task is accepted. */
export function workStepStatus(result?: ToolResultRecord, task?: TaskDTO): StepStatus {
  if (task?.gateDecision === "denied") return "denied";
  if (task) return task.status;
  if (result?.status === "error" || result?.status === "failed") return "failed";
  if (result?.status === "rejected" || result?.status === "denied") return result.status;
  const status = result?.summary?.status || result?.status;
  if (status === "ok") return result?.taskId ? "unconfirmed" : "completed";
  if (status === "error") return "failed";
  if (status && Object.hasOwn(labels, status)) return status as StepStatus;
  return "unconfirmed";
}

export function workStepLabel(status: StepStatus, task?: TaskDTO): string {
  if (status === "queued" && task?.gateDecision === "approved") return "Approved · Queued";
  return labels[status];
}
