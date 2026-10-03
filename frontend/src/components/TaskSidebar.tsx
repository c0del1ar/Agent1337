import { useMemo } from "react";
import { XIcon } from "./icons";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { AgentTree } from "./AgentTree";
import { statusLabel, statusPillClass, toolDisplayName } from "./TaskCard";
import { taskCancel, type TaskDTO } from "../lib/wails";

export interface TaskSidebarProps {
  onClose: () => void;
  onOpenTask: (id: string) => void;
}

function taskProgressText(t: TaskDTO): string {
  const running = t.status === "running" || t.status === "queued";
  if (running && t.total && t.total > 0) {
    return `${t.done ?? 0}/${t.total}`;
  }
  if (t.counters) {
    for (const key of ["open", "live", "found", "pages", "errors"]) {
      if (t.counters[key] !== undefined && t.counters[key] > 0) {
        return `${t.counters[key]} ${key}`;
      }
    }
  }
  if (t.status === "completed_with_errors") {
    const errCount = t.counters?.["errors"] ?? t.counters?.["error"];
    if (errCount && errCount > 0) return `${errCount} errs`;
  }
  return "";
}

export function TaskSidebar({ onClose, onOpenTask }: TaskSidebarProps) {
  const activeConvId = useChatStore((s) => s.activeConvId);
  const taskOrder = useTaskStore((s) => s.order);
  const tasks = useTaskStore((s) => s.tasks);

  // Strictly display only tasks belonging to the current conversation
  const chatTasks = useMemo(() => {
    if (!activeConvId) return [];
    return taskOrder
      .map((id) => tasks[id])
      .filter((t) => t && t.conversationId === activeConvId);
  }, [tasks, taskOrder, activeConvId]);

  const runningCount = useMemo(() => {
    return chatTasks.filter((t) => t.status === "running" || t.status === "queued").length;
  }, [chatTasks]);

  return (
    <aside className="task-sidebar" aria-label="Conversation tasks activity">
      <div className="task-sidebar-head">
        <div className="task-sidebar-title-row">
          <div className="task-sidebar-title">
            <span>Tasks</span>
            {runningCount > 0 && (
              <span className="pill pill--info task-running-pill mono">
                {runningCount} running
              </span>
            )}
          </div>
          <button
            type="button"
            className="icon-btn task-sidebar-close"
            onClick={onClose}
            title="Close tasks panel"
            aria-label="Close tasks panel"
          >
            <XIcon size={16} />
          </button>
        </div>
      </div>

      <div className="task-sidebar-body">
        <AgentTree />

        {chatTasks.length === 0 ? (
          <div className="task-sidebar-empty">
            <p className="task-sidebar-empty-title">
              {activeConvId ? "No tasks in this chat" : "No active conversation"}
            </p>
            <p className="task-sidebar-empty-sub">
              {activeConvId
                ? "Background tasks and tool runs executed in this conversation will be listed here."
                : "Select or start a conversation to view its tasks."}
            </p>
          </div>
        ) : (
          <ul className="task-sidebar-list">
            {chatTasks.map((t) => {
              const progress = taskProgressText(t);
              const isRunning = t.status === "running" || t.status === "queued";

              return (
                <li key={t.id} className="task-sidebar-item">
                  <div
                    className="task-sidebar-card"
                    onClick={() => onOpenTask(t.id)}
                    role="button"
                    tabIndex={0}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        onOpenTask(t.id);
                      }
                    }}
                  >
                    <div className="task-sidebar-card-top">
                      <span className={`dot-status dot-status--${t.status}`} />
                      <span className="task-sidebar-tool-name">{toolDisplayName(t.tool)}</span>
                      <span className={statusPillClass(t.status)}>
                        {statusLabel(t.status)}
                      </span>
                    </div>

                    <div className="task-sidebar-card-meta">
                      {progress && (
                        <span className="task-sidebar-metric mono">{progress}</span>
                      )}
                      <span className="task-sidebar-id mono">{t.id.slice(0, 8)}…</span>
                    </div>

                    {isRunning && (
                      <div className="task-sidebar-card-actions">
                        <button
                          type="button"
                          className="btn btn--danger zcode-btn-sm"
                          onClick={(e) => {
                            e.stopPropagation();
                            taskCancel(t.id).catch(() => undefined);
                          }}
                          title="Cancel this task"
                        >
                          Cancel
                        </button>
                      </div>
                    )}
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </aside>
  );
}
