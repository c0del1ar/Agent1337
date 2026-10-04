import {
  FileTextIcon,
  HexagonIcon,
  KeyboardIcon,
  MoonIcon,
  PanelLeftIcon,
  PanelRightIcon,
  SlidersIcon,
  SunIcon,
} from "./icons";
import type { ProviderStatusEvent, Theme, WorkspaceInfo } from "../lib/wails";

export interface HeaderBarProps {
  theme: Theme;
  workspace: WorkspaceInfo | null;
  sidebarCollapsed: boolean;
  onToggleSidebar: () => void;
  onToggleTheme: () => void;
  onOpenSettings: () => void;
  onOpenShortcuts?: () => void;
  onExportReport: () => void;
  canExport: boolean;
  tasksOpen?: boolean;
  onToggleTasks?: () => void;
  runningTasksCount?: number;
  /** Detak kesehatan LLM terakhir (provider:status, PLAN/01 §5). */
  providerStatus?: ProviderStatusEvent | null;
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

export function HeaderBar({
  theme,
  workspace,
  sidebarCollapsed,
  onToggleSidebar,
  onToggleTheme,
  onOpenSettings,
  onOpenShortcuts,
  onExportReport,
  canExport,
  tasksOpen,
  onToggleTasks,
  runningTasksCount = 0,
  providerStatus,
}: HeaderBarProps) {
  const dotTitle = providerStatus
    ? providerStatus.ok
      ? `Provider OK · ${providerStatus.latencyMs} ms`
      : `Provider error: ${providerStatus.error ?? "unknown"}`
    : "Provider status unknown";
  return (
    <header className="topbar">
      <div className="topbar-left">
        <button
          className={`icon-btn ${sidebarCollapsed ? "" : "hide-sm"}`}
          onClick={onToggleSidebar}
          title="Toggle sidebar (Ctrl+Shift+S)"
          aria-label="Toggle sidebar"
        >
          <PanelLeftIcon />
        </button>
        <HexagonIcon size={18} className="logo-mark" />
        <span className="app-name">Agent1337</span>
        {workspace && (
          <span className="workspace-chip mono" title={workspace.path}>
            {workspace.path}
            {workspace.dbSizeBytes > 0 && (
              <span className="workspace-db"> · {formatBytes(workspace.dbSizeBytes)}</span>
            )}
          </span>
        )}
      </div>
      <div className="topbar-right">
        <span
          className={`provider-dot ${
            providerStatus
              ? providerStatus.ok
                ? "provider-dot--ok"
                : "provider-dot--error"
              : ""
          }`}
          title={dotTitle}
          role="img"
          aria-label={dotTitle}
        />
        <button
          className="icon-btn"
          onClick={onToggleTheme}
          title={theme === "dark" ? "Switch to light theme" : "Switch to dark theme"}
          aria-label="Toggle theme"
        >
          {theme === "dark" ? <SunIcon /> : <MoonIcon />}
        </button>
        <button
          className="icon-btn"
          onClick={onExportReport}
          disabled={!canExport}
          title="Export conversation report (HTML)"
          aria-label="Export conversation report"
        >
          <FileTextIcon />
        </button>
        {onOpenShortcuts && (
          <button
            className="icon-btn"
            onClick={onOpenShortcuts}
            title="Keyboard Shortcuts (Ctrl+/)"
            aria-label="Keyboard Shortcuts"
          >
            <KeyboardIcon />
          </button>
        )}
        <button className="icon-btn" onClick={onOpenSettings} title="Settings">
          <SlidersIcon />
        </button>
        {onToggleTasks && (
          <button
            className={`icon-btn header-tasks-btn ${tasksOpen ? "is-active" : ""}`}
            onClick={onToggleTasks}
            title={tasksOpen ? "Hide tasks sidebar (Ctrl+Shift+T)" : "Show tasks sidebar (Ctrl+Shift+T)"}
            aria-label="Toggle tasks sidebar"
          >
            <PanelRightIcon />
            {runningTasksCount > 0 && (
              <span className="header-badge-dot" title={`${runningTasksCount} running task(s)`} />
            )}
          </button>
        )}
      </div>
    </header>
  );
}
