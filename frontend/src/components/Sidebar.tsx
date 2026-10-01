import { PlusIcon, ShieldIcon } from "./icons";

export interface SidebarProps {
  collapsed: boolean;
  onNewChat: () => void;
}

export function Sidebar({ collapsed, onNewChat }: SidebarProps) {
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
            <p className="sidebar-empty">No tasks yet</p>
          </nav>
        )}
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
