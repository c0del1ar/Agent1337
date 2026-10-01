import type { ReactNode } from "react";
import { PlusIcon, ShieldIcon } from "./icons";
import { toolDisplayName } from "./TaskCard";
import { useTaskStore } from "../stores/taskStore";

export interface SidebarProps {
  collapsed: boolean;
  onNewChat: () => void;
  onOpenTask: (id: string) => void;
  devPanel?: ReactNode;
}

export function Sidebar({ collapsed, onNewChat, onOpenTask, devPanel }: SidebarProps) {
  const order = useTaskStore((s) => s.order);
  const tasks = useTaskStore((s) => s.tasks);
  const recent = order.slice(0, 8).map((id) => tasks[id]).filter(Boolean);

  return (
    <aside className={`sidebar ${collapsed ? "sidebar--collapsed" : ""}`}>
      <div className="sidebar-head">
        <span className="section-label">{collapsed ? "" : "Workspace"}</span>
      </div>

      <div className="sidebar-body">
        <button
          className="btn-new-chat"
          onClick={onNewChat}
          title="New chat (Ctrl+N)"
          aria-label="New chat"
        >
          <PlusIcon />
          {!collapsed && <span>New chat</span>}
        </button>

        {!collapsed && (
          <nav className="sidebar-nav" aria-label="History">
            <div className="section-label sidebar-section-title">Recent</div>
            <p className="sidebar-empty">No conversations yet</p>
            <div className="section-label sidebar-section-title">Tasks</div>
            {recent.length === 0 ? (
              <p className="sidebar-empty">No tasks yet</p>
            ) : (
              <ul className="task-list">
                {recent.map((t) => (
                  <li key={t.id}>
                    <button
                      className="task-list-item"
                      onClick={() => onOpenTask(t.id)}
                      title={t.tool}
                    >
                      <span className={`dot-status dot-status--${t.status}`} />
                      <span className="task-list-name">
                        {toolDisplayName(t.tool)}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </nav>
        )}

        {!collapsed && devPanel}
      </div>

      <div className="sidebar-foot">
        <button
          className="scope-chip"
          disabled
          title="Scope manager — coming in Phase 3"
        >
          <ShieldIcon size={14} />
          {!collapsed && <span>Scope: not set</span>}
        </button>
      </div>
    </aside>
  );
}
