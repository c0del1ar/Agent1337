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
        <div className="rail-logo" title="Agent1337 Compositor" aria-label="Agent1337 Compositor">
          <Agent1337Logo size={24} />
        </div>

        <span className="rail-section-caption" aria-hidden="true">Nav</span>
        <div className="rail-group rail-destinations" role="group" aria-label="Destinations">
          <button
            type="button"
            className={`rail-btn ${activeView === "home" ? "is-active" : ""}`}
            onClick={onOpenHome}
            title="Home / Command Center"
            aria-label="Home"
            aria-current={activeView === "home" ? "page" : undefined}
          >
            <HomeIcon size={18} />
          </button>

          <button
            type="button"
            className={`rail-btn ${activeView === "project" ? "is-active" : ""}`}
            onClick={onOpenProjects ?? onToggleDrawer}
            title="Projects workspace"
            aria-label="Projects workspace"
            aria-current={activeView === "project" ? "page" : undefined}
          >
            <FolderIcon size={17} />
          </button>

          <button
            type="button"
            className={`rail-btn ${activeView === "operations" ? "is-active" : ""}`}
            onClick={onOpenOperations}
            title="Operations: Runs, Tasks, Agents, Approvals"
            aria-label="Operations"
            aria-current={activeView === "operations" ? "page" : undefined}
          >
            <LayersIcon size={17} />
          </button>

          <button
            type="button"
            className={`rail-btn ${activeView === "library" ? "is-active" : ""}`}
            onClick={onOpenLibrary}
            title="Library: Tools, Playbooks, Integrations"
            aria-label="Library"
            aria-current={activeView === "library" ? "page" : undefined}
          >
            <BoxIcon size={17} />
          </button>
        </div>

        <div className="rail-divider" aria-hidden="true" />

        <div className="rail-group rail-tools" role="group" aria-label="Workspace tools">
          <button
            type="button"
            className={`rail-btn ${drawerOpen ? "is-open" : ""}`}
            onClick={onToggleDrawer}
            title={drawerOpen ? "Collapse sidebar (Ctrl+B)" : "Expand sidebar (Ctrl+B)"}
            aria-label="Toggle projects drawer"
            aria-expanded={drawerOpen}
          >
            <PanelLeftIcon size={18} />
          </button>

          <button
            type="button"
            className="rail-btn rail-btn--new"
            onClick={onNewChat}
            title="New chat (Ctrl+N)"
            aria-label="New chat"
          >
            <PlusIcon size={18} />
          </button>

          <button
            type="button"
            className={`rail-btn ${tasksOpen ? "is-open" : ""}`}
            onClick={onToggleTasks}
            title={
              runningTasksCount > 0
                ? `Tasks & Agents (Ctrl+Shift+T) — ${runningTasksCount} running`
                : "Tasks & Agents (Ctrl+Shift+T)"
            }
            aria-label={
              runningTasksCount > 0
                ? `Toggle tasks tile, ${runningTasksCount} running`
                : "Toggle tasks tile"
            }
            aria-expanded={tasksOpen}
          >
            <PanelRightIcon size={17} />
            {runningTasksCount > 0 && (
              <span className="rail-badge-count" aria-hidden="true">
                {runningTasksCount > 9 ? "9+" : runningTasksCount}
              </span>
            )}
          </button>

          {pendingApprovalsCount > 0 && (
            <button
              type="button"
              className="rail-btn rail-btn--alert"
              onClick={onOpenApprovals}
              title={`${pendingApprovalsCount} pending approval(s) (Ctrl+G)`}
              aria-label={`${pendingApprovalsCount} pending approvals`}
            >
              <span className="rail-alert-glyph" aria-hidden="true">⚠</span>
              <span className="rail-badge-warn" aria-hidden="true">{pendingApprovalsCount}</span>
            </button>
          )}
        </div>

        <div className="rail-divider" aria-hidden="true" />

        <span className="rail-section-caption" aria-hidden="true">WS</span>
        <div className="rail-workspaces" role="group" aria-label="Workspaces">
          {([1, 2, 3] as const).map((ws) => (
            <button
              key={ws}
              type="button"
              className={`rail-btn rail-ws-btn ${activeWorkspace === ws ? "is-active" : ""}`}
              onClick={() => onSelectWorkspace(ws)}
              title={
                ws === 1
                  ? "Workspace 1: Chat Solo (Ctrl+1)"
                  : ws === 2
                    ? "Workspace 2: Split View (Ctrl+2)"
                    : "Workspace 3: Tasks Solo (Ctrl+3)"
              }
              aria-label={
                ws === 1
                  ? "Workspace 1: Chat Solo"
                  : ws === 2
                    ? "Workspace 2: Split View"
                    : "Workspace 3: Tasks Solo"
              }
              aria-pressed={activeWorkspace === ws}
            >
              {ws}
            </button>
          ))}
        </div>
      </div>

      <div className="rail-bottom rail-group" role="group" aria-label="Application controls">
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
