import { useEffect, useMemo, useState } from "react";
import { useTaskStore } from "../stores/taskStore";
import { RunsPanel, type RunProjectDestination } from "./RunsPanel";
import { OperationsTasks } from "./OperationsTasks";
import { OperationsAgents } from "./OperationsAgents";
import { OperationsApprovals } from "./OperationsApprovals";

export type OperationsTab = "runs" | "tasks" | "agents" | "approvals";

export interface OperationsWorkspaceProps {
  focusRunId?: string | null;
  onFocusRun?: (runId: string | null) => void;
  onOpenTask: (taskId: string) => void;
  onOpenConversation: (convId: string) => void;
  onOpenProject?: (projectId: string) => void;
  onOpenProjectTab?: (projectId: string, tab: RunProjectDestination) => void;
  onOpenWorkbench?: (projectId: string, runId: string) => void;
  initialTab?: OperationsTab;
}

export function OperationsWorkspace({
  focusRunId = null,
  onFocusRun,
  onOpenTask,
  onOpenConversation,
  onOpenProject,
  onOpenProjectTab,
  onOpenWorkbench,
  initialTab = "runs",
}: OperationsWorkspaceProps) {
  const [tab, setTab] = useState<OperationsTab>(initialTab);
  const tasks = useTaskStore((s) => s.tasks);
  const pendingApprovals = useMemo(
    () => Object.values(tasks).filter((t) => t.status === "pending_confirmation" && !t.gateDecision).length,
    [tasks],
  );

  useEffect(() => {
    if (focusRunId) setTab("runs");
  }, [focusRunId]);

  const openRun = (runId: string) => {
    setTab("runs");
    onFocusRun?.(runId);
  };

  const tabs: { id: OperationsTab; label: string; badge?: number }[] = [
    { id: "runs", label: "Runs" },
    { id: "tasks", label: "Tasks" },
    { id: "agents", label: "Agents" },
    { id: "approvals", label: "Approvals", badge: pendingApprovals },
  ];

  return (
    <div className="operations-workspace pp-ops">
      <header className="ops-head">
        <div className="ops-head-copy">
          <span className="ops-eyebrow mono">Operations</span>
          <h2 className="ops-title">Runs &amp; runtime activity</h2>
          <p className="ops-sub">
            One workspace over the existing runtime: bounded Runs, deterministic Tasks, persisted
            Agents, and independent confirmation Gates.
          </p>
        </div>
      </header>

      <nav className="project-ws-tabs ops-tabs" role="tablist" aria-label="Operations sections">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            aria-selected={tab === t.id}
            className={`project-ws-tab ${tab === t.id ? "is-active" : ""}`}
            onClick={() => setTab(t.id)}
          >
            <span>{t.label}</span>
            {typeof t.badge === "number" && t.badge > 0 && (
              <span className="project-ws-tab-count mono">{t.badge}</span>
            )}
          </button>
        ))}
      </nav>

      <div className="ops-body" role="tabpanel">
        {tab === "runs" && (
          <RunsPanel
            focusRunId={focusRunId}
            onFocusRun={onFocusRun}
            onOpenTask={onOpenTask}
            onOpenConversation={onOpenConversation}
            onOpenProject={onOpenProject}
            onOpenProjectTab={onOpenProjectTab}
            onOpenWorkbench={onOpenWorkbench}
          />
        )}
        {tab === "tasks" && <OperationsTasks onOpenTask={onOpenTask} onOpenRun={openRun} />}
        {tab === "agents" && <OperationsAgents onOpenRun={openRun} onOpenConversation={onOpenConversation} />}
        {tab === "approvals" && <OperationsApprovals onOpenTask={onOpenTask} onOpenRun={openRun} />}
      </div>
    </div>
  );
}
