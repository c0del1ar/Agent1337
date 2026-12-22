import {
  Agent1337Logo,
  BoxIcon,
  FileTextIcon,
  FolderIcon,
  HexagonIcon,
  HomeIcon,
  LayersIcon,
  KeyboardIcon,
  MoonIcon,
  PanelLeftIcon,
  PanelRightIcon,
  PlusIcon,
  SlidersIcon,
  SunIcon,
} from "./icons";

export interface NavigationRailProps {
  onNewChat: () => void;
  drawerOpen: boolean;
  onToggleDrawer: () => void;
  tasksOpen: boolean;
  onToggleTasks: () => void;
  pendingApprovalsCount: number;
  onOpenApprovals: () => void;
  runningTasksCount: number;
  activeWorkspace: 1 | 2 | 3;
  onSelectWorkspace: (ws: 1 | 2 | 3) => void;
  theme: "dark" | "light";
  onToggleTheme: () => void;
  onOpenShortcuts: () => void;
  onOpenSettings: () => void;
  /** Active primary destination (Home, chats, Project, Operations, Library). */
  activeView?: "home" | "workbench" | "project" | "operations" | "library";
  onOpenHome?: () => void;
  onOpenProjects?: () => void;
  onOpenOperations?: () => void;
  onOpenLibrary?: () => void;
}

export function NavigationRail({
  onNewChat,
  drawerOpen,
  onToggleDrawer,
  tasksOpen,
  onToggleTasks,
  pendingApprovalsCount,
  onOpenApprovals,
  runningTasksCount,
  activeWorkspace,
  onSelectWorkspace,
  theme,
  onToggleTheme,
  onOpenShortcuts,
  onOpenSettings,
  activeView = "workbench",
  onOpenHome,
  onOpenProjects,
  onOpenOperations,
  onOpenLibrary,
}: NavigationRailProps) {
  return (
    <nav className="compositor-rail" aria-label="Compositor navigation rail">
      <div className="rail-top">
        <div className="rail-logo" title="Agent1337 Compositor">
          <Agent1337Logo size={26} />
        </div>

        <button
          type="button"
          className={`rail-btn ${activeView === "home" ? "is-active" : ""}`}
          onClick={onOpenHome}
          title="Home / Command Center"
          aria-label="Home"
        >
          <HomeIcon size={18} />
        </button>

        <button
          type="button"
          className={`rail-btn ${drawerOpen ? "is-active" : ""}`}
          onClick={onToggleDrawer}
          title={drawerOpen ? "Collapse sidebar (Ctrl+B)" : "Expand sidebar (Ctrl+B)"}
          aria-label="Toggle projects drawer"
          aria-expanded={drawerOpen}
        >
          <PanelLeftIcon size={18} />
        </button>

        <button
          type="button"
          className="rail-btn"
          onClick={onNewChat}
          title="New chat (Ctrl+N)"
          aria-label="New chat"
        >
          <PlusIcon size={18} />
        </button>

        <button
          type="button"
          className={`rail-btn ${activeView === "project" ? "is-active" : ""}`}
          onClick={onOpenProjects ?? onToggleDrawer}
          title="Projects workspace"
          aria-label="Projects workspace"
        >
          <FolderIcon size={17} />
        </button>

        <button
          type="button"
          className={`rail-btn ${activeView === "operations" ? "is-active" : ""}`}
          onClick={onOpenOperations}
          title="Operations: Runs, Tasks, Agents, Approvals"
          aria-label="Operations"
        >
          <LayersIcon size={17} />
        </button>

        <button
          type="button"
          className={`rail-btn ${activeView === "library" ? "is-active" : ""}`}
          onClick={onOpenLibrary}
          title="Library: Tools, Playbooks, Integrations"
          aria-label="Library"
        >
          <BoxIcon size={17} />
        </button>

        <button
          type="button"
          className={`rail-btn ${tasksOpen ? "is-active" : ""}`}
          onClick={onToggleTasks}
          title="Tasks & Agents (Ctrl+Shift+T)"
          aria-label="Toggle tasks tile"
          aria-expanded={tasksOpen}
        >
          <PanelRightIcon size={17} />
          {runningTasksCount > 0 && <span className="rail-badge-dot" />}
        </button>

        {pendingApprovalsCount > 0 && (
          <button
            type="button"
            className="rail-btn"
            onClick={onOpenApprovals}
            title={`${pendingApprovalsCount} pending approval(s) (Ctrl+G)`}
            aria-label={`${pendingApprovalsCount} pending approvals`}
          >
            <span style={{ color: "var(--warn)", fontSize: 16 }}>⚠</span>
            <span className="rail-badge-warn">{pendingApprovalsCount}</span>
          </button>
        )}

        <div className="rail-divider" />

        {/* Workspaces 1..3 */}
        <div style={{ display: "flex", flexDirection: "column", gap: 3 }}>
          <button
            type="button"
            className={`rail-btn ${activeWorkspace === 1 ? "is-active" : ""}`}
            onClick={() => onSelectWorkspace(1)}
            title="Workspace 1: Chat Solo (Ctrl+1)"
            aria-label="Workspace 1: Chat Solo"
            style={{ fontSize: 11, fontWeight: 700 }}
          >
            1
          </button>
          <button
            type="button"
            className={`rail-btn ${activeWorkspace === 2 ? "is-active" : ""}`}
            onClick={() => onSelectWorkspace(2)}
            title="Workspace 2: Split View (Ctrl+2)"
            aria-label="Workspace 2: Split View"
            style={{ fontSize: 11, fontWeight: 700 }}
          >
            2
          </button>
          <button
            type="button"
            className={`rail-btn ${activeWorkspace === 3 ? "is-active" : ""}`}
            onClick={() => onSelectWorkspace(3)}
            title="Workspace 3: Tasks Solo (Ctrl+3)"
            aria-label="Workspace 3: Tasks Solo"
            style={{ fontSize: 11, fontWeight: 700 }}
          >
            3
          </button>
        </div>
      </div>

      <div className="rail-bottom">
        <button
          type="button"
          className="rail-btn"
          onClick={onToggleTheme}
          title={theme === "dark" ? "Switch to light theme" : "Switch to dark theme"}
          aria-label="Toggle theme"
        >
          {theme === "dark" ? <SunIcon size={17} /> : <MoonIcon size={17} />}
        </button>

        <button
          type="button"
          className="rail-btn"
          onClick={onOpenShortcuts}
          title="Keyboard shortcuts & cheatsheet (Ctrl+/ or ?)"
          aria-label="Keyboard shortcuts"
        >
          <KeyboardIcon size={17} />
        </button>

        <button
          type="button"
          className="rail-btn"
          onClick={onOpenSettings}
          title="Settings"
          aria-label="Settings"
        >
          <SlidersIcon size={17} />
        </button>
      </div>
    </nav>
  );
}
