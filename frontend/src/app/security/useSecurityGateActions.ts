import { useCallback, useMemo } from "react";
import type { TaskDTO } from "../../lib/wails";
import { useTaskStore } from "../../stores/taskStore";
import { toast } from "../../stores/toastStore";
import {
  decideGateBatch,
  decideTaskGate,
  isGateDecisionFailure,
  type GateDecision,
  type GateDecisionBatchOutcome,
  type GateDecisionOutcome,
} from "./gateDecisionCoordinator";

export interface UseSecurityGateActionsResult {
  pendingGates: TaskDTO[];
  handleApprove: (id: string) => Promise<GateDecisionOutcome>;
  handleDeny: (id: string) => Promise<GateDecisionOutcome>;
  handleApproveAll: () => Promise<GateDecisionBatchOutcome>;
  handleDenyAll: () => Promise<GateDecisionBatchOutcome>;
  handleApproveMany: (ids: string[]) => Promise<GateDecisionBatchOutcome>;
  handleDenyMany: (ids: string[]) => Promise<GateDecisionBatchOutcome>;
}

function taskLabel(taskId: string): string {
  return useTaskStore.getState().tasks[taskId]?.tool || taskId;
}

function reportIndividualFailure(
  taskId: string,
  decision: GateDecision,
  outcome: GateDecisionOutcome,
): void {
  if (!isGateDecisionFailure(outcome)) return;
  const verb = decision === "approved" ? "approve" : "deny";
  toast.error(`Could not ${verb} ${taskLabel(taskId)}`, outcome.error);
}

function reportBatchFailure(outcome: GateDecisionBatchOutcome): void {
  if (outcome.failures.length === 0) return;
  const verb = outcome.decision === "approved" ? "approve" : "deny";
  const labels = outcome.failures.map((failure) => taskLabel(failure.taskId));
  const total = outcome.outcomes.length;
  toast.error(
    `Could not ${verb} ${outcome.failures.length} of ${total} gates`,
    `${outcome.acceptedTaskIds.length} succeeded; failed: ${labels.join(", ")}`,
  );
}

export function useSecurityGateActions(
  tasks: Record<string, TaskDTO>,
): UseSecurityGateActionsResult {
  // Security gate pending confirmation tasks
  const pendingGates = useMemo(
    () => Object.values(tasks).filter((t) => t.status === "pending_confirmation" && !t.gateDecision),
    [tasks],
  );

  const handleApproveMany = useCallback(async (ids: string[]) => {
    const outcome = await decideGateBatch(ids, "approved");
    reportBatchFailure(outcome);
    return outcome;
  }, []);

  const handleDenyMany = useCallback(async (ids: string[]) => {
    const outcome = await decideGateBatch(ids, "denied");
    reportBatchFailure(outcome);
    return outcome;
  }, []);

  const handleApprove = useCallback(async (id: string) => {
    const outcome = await decideTaskGate(id, "approved");
    reportIndividualFailure(id, "approved", outcome);
    return outcome;
  }, []);

  const handleDeny = useCallback(async (id: string) => {
    const outcome = await decideTaskGate(id, "denied");
    reportIndividualFailure(id, "denied", outcome);
    return outcome;
  }, []);

  const handleApproveAll = useCallback(
    () => handleApproveMany(pendingGates.map((t) => t.id)),
    [handleApproveMany, pendingGates],
  );

  const handleDenyAll = useCallback(
    () => handleDenyMany(pendingGates.map((t) => t.id)),
    [handleDenyMany, pendingGates],
  );

  return {
    pendingGates,
    handleApprove,
    handleDeny,
    handleApproveAll,
    handleDenyAll,
    handleApproveMany,
    handleDenyMany,
  };
}
