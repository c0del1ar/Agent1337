import { useMemo, type ReactNode } from "react";
import { PlusIcon } from "./icons";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { toolDisplayName } from "./TaskCard";
import { conversationGet, conversationDelete } from "../lib/wails";

export interface SidebarProps {
  collapsed: boolean;
  onNewChat: () => void;
  onOpenTask: (id: string) => void;
  devPanel?: ReactNode;
}

export function Sidebar({ collapsed, onNewChat, onOpenTask, devPanel }: SidebarProps) {
  const conversations = useChatStore((s) => s.conversations);
  const activeConvId = useChatStore((s) => s.activeConvId);
  const setActive = useChatStore((s) => s.setActive);
  const setConversations = useChatStore((s) => s.setConversations);
  const reset = useChatStore((s) => s.reset);
  const taskOrder = useTaskStore((s) => s.order);
  const tasks = useTaskStore((s) => s.tasks);

  // PLAN/06 §5: Pending approvals are an inbox, not a chat bubble.
  // Every pending_confirmation task surfaces regardless of which conversation is active.
  const pendingGates = useMemo(
    () => Object.values(tasks).filter((t) => t.status === "pending_confirmation" && !t.gateDecision),
    [tasks],
  );

  const recentTasks = useMemo(() => {
    const pendingIds = new Set(pendingGates.map((p) => p.id));
    const nonPending = taskOrder
      .filter((id) => !pendingIds.has(id))
      .map((id) => tasks[id])
      .filter(Boolean);
    return [...pendingGates, ...nonPending.slice(0, 6)];
  }, [tasks, taskOrder, pendingGates]);

  const openConv = async (id: string) => {
    const detail = await conversationGet(id);
    if (detail) setActive(detail);
  };

  const deleteConv = async (id: string, ev: React.MouseEvent) => {
    ev.stopPropagation();
    await conversationDelete(id);
    setConversations(conversations.filter((c) => c.id !== id));
    if (activeConvId === id) reset();
  };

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

        {collapsed && pendingGates.length > 0 && (
          <button
            className="sidebar-collapsed-badge"
            title={`${pendingGates.length} pending gate approval(s)`}
            aria-label={`${pendingGates.length} pending approvals`}
            onClick={() => onOpenTask(pendingGates[0].id)}
          >
            ⚠
          </button>
        )}

        {!collapsed && (
          <nav className="sidebar-nav" aria-label="History">
            {pendingGates.length > 0 && (
              <div className="sidebar-gate-inbox" role="region" aria-label="Pending approvals inbox">
                <div className="section-label sidebar-section-title sidebar-gate-title">
                  <span>Approvals</span>
                  <span className="pill pill--warn">{pendingGates.length}</span>
                </div>
                <ul className="task-list">
                  {pendingGates.map((t) => (
                    <li key={t.id}>
                      <button
                        className="task-list-item sidebar-gate-item"
                        onClick={() => onOpenTask(t.id)}
                        title={`Approval required: ${toolDisplayName(t.tool)} - ${t.gateReason || "high risk"}`}
                        aria-label={`Pending approval: ${toolDisplayName(t.tool)}, ${t.gateReason || "high risk"}`}
                      >
                        <span className="dot-status dot-status--canceling" />
                        <span className="task-list-name">{toolDisplayName(t.tool)}</span>
                        <span className="sidebar-gate-pill">Review</span>
                      </button>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            <div className="section-label sidebar-section-title">Recent</div>
            {conversations.length === 0 ? (
              <p className="sidebar-empty">No conversations yet</p>
            ) : (
              <ul className="task-list">
                {conversations.map((c) => (
                  <li key={c.id} className={c.id === activeConvId ? "conv-active" : ""}>
                    <button className="task-list-item" onClick={() => void openConv(c.id)} title={c.title}>
                      <span className="task-list-name">{c.title || "New chat"}</span>
                      <span
                        className="conv-delete"
                        role="button"
                        aria-label="Delete conversation"
                        onClick={(e) => void deleteConv(c.id, e)}
                      >
                        ×
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
            <div className="section-label sidebar-section-title">Tasks</div>
            {recentTasks.length === 0 ? (
              <p className="sidebar-empty">No tasks yet</p>
            ) : (
              <ul className="task-list">
                {recentTasks.map((t) => (
                  <li key={t.id}>
                    <button className="task-list-item" onClick={() => onOpenTask(t.id)} title={t.tool}>
                      <span className={`dot-status dot-status--${t.status}`} />
                      <span className="task-list-name">{toolDisplayName(t.tool)}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </nav>
        )}

        {!collapsed && devPanel}
      </div>
    </aside>
  );
}
