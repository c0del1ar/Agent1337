import { useCallback, useMemo } from "react";
import { taskApprove, taskDeny, type TaskDTO } from "../../lib/wails";
import { useTaskStore } from "../../stores/taskStore";

export interface UseSecurityGateActionsResult {
  pendingGates: TaskDTO[];
  handleApprove: (id: string) => void;
  handleDeny: (id: string) => void;
  handleApproveAll: () => void;
  handleDenyAll: () => void;
}

export function useSecurityGateActions(
  tasks: Record<string, TaskDTO>,
): UseSecurityGateActionsResult {
  // Security gate pending confirmation tasks
  const pendingGates = useMemo(
    () => Object.values(tasks).filter((t) => t.status === "pending_confirmation" && !t.gateDecision),
    [tasks],
  );

  const handleApprove = useCallback((id: string) => {
    useTaskStore.getState().applyGateDecision({ taskId: id, decision: "approved" });
    taskApprove(id).catch(() => undefined);
  }, []);

  const handleDeny = useCallback((id: string) => {
    useTaskStore.getState().applyGateDecision({ taskId: id, decision: "denied", reason: "denied_by_user" });
    taskDeny(id, "denied_by_user").catch(() => undefined);
  }, []);

  const handleApproveAll = useCallback(() => {
    pendingGates.forEach((t) => {
      useTaskStore.getState().applyGateDecision({ taskId: t.id, decision: "approved" });
      taskApprove(t.id).catch(() => undefined);
    });
  }, [pendingGates]);

  const handleDenyAll = useCallback(() => {
    pendingGates.forEach((t) => {
      useTaskStore.getState().applyGateDecision({ taskId: t.id, decision: "denied", reason: "denied_by_user" });
      taskDeny(t.id, "denied_by_user").catch(() => undefined);
    });
  }, [pendingGates]);

  return {
    pendingGates,
    handleApprove,
    handleDeny,
    handleApproveAll,
    handleDenyAll,
  };
}
