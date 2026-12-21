import type { AgentMode, BugHuntingStatus, ProviderStatusEvent } from "../lib/wails";
import {
  AlertTriangleIcon,
  CheckIcon,
  FolderIcon,
  LayersIcon,
  PlayIcon,
  RotateCcwIcon,
  ShieldIcon,
} from "./icons";

export interface StatusBarProps {
  activeWorkspace: 1 | 2 | 3;
  onCycleWorkspace: () => void;
  workspacePath: string | null;
  workspaceDbSize?: number;
  focusedTile: "chat" | "tasks";
  soloTile: "chat" | "tasks" | null;
  providerStatus?: ProviderStatusEvent | null;
  pendingApprovalsCount: number;
  onOpenApprovals: () => void;
  runningTasksCount: number;
  onToggleTasks: () => void;
  onOpenPalette: () => void;
  autonomyMode?: AgentMode;
  bugHuntingStatus?: BugHuntingStatus;
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

export function StatusBar({
  activeWorkspace,
  onCycleWorkspace,
  workspacePath,
  workspaceDbSize = 0,
  focusedTile,
  soloTile,
  providerStatus,
  pendingApprovalsCount,
  onOpenApprovals,
  runningTasksCount,
  onToggleTasks,
  onOpenPalette,
  autonomyMode,
  bugHuntingStatus,
}: StatusBarProps) {
  const bh = bugHuntingStatus ?? { enabled: false, scopeLoaded: false, guardActive: false };
  const guardLabel = bh.guardActive ? "GUARD: ACTIVE" : bh.enabled ? "GUARD: NO SCOPE" : "GUARD: OFF";
  const guardClass = bh.guardActive
    ? "statusbar-scope-chip"
    : bh.enabled
    ? "statusbar-scope-chip statusbar-scope-chip--pending"
    : "statusbar-scope-chip statusbar-scope-chip--off";
  const guardTitle = bh.guardActive
    ? "Scope guard enforced: only targets inside the loaded program scope are allowed"
    : bh.enabled
    ? "Bug Hunting mode is ON but no program scope is loaded yet — load a scope in the project Scope panel"
    : "Neutral toolkit: scope guard is inactive (enable Bug Hunting Platform mode in Settings to enforce scope)";
  const wsLabel =
    activeWorkspace === 1
      ? "WS 1: CHAT"
      : activeWorkspace === 2
      ? "WS 2: SPLIT"
      : "WS 3: TASKS";

  const dotClass = providerStatus
    ? providerStatus.ok
      ? "provider-dot--ok"
      : "provider-dot--error"
    : "";

  const providerTooltip = providerStatus
    ? providerStatus.ok
      ? `Provider OK · ${providerStatus.latencyMs}ms`
      : `Provider error: ${providerStatus.error ?? "unknown"}`
    : "Provider status unknown";

  return (
    <footer
      className={`compositor-statusbar ${autonomyMode === "full" ? "compositor-statusbar--full-access" : ""}`}
      role="status"
      aria-label="System status bar"
    >
      <div className="statusbar-left">
        <button
          type="button"
          className="statusbar-mode-pill mono"
          onClick={onCycleWorkspace}
          title="Switch workspace (Ctrl+1..3)"
          aria-label={`Current mode: ${wsLabel}. Click to cycle.`}
        >
          <LayersIcon size={12} className="statusbar-icon" />
          <span>{wsLabel}</span>
        </button>

        {autonomyMode === "full" && (
          <span
            className="statusbar-mode-full-tag mono"
            title="Full autonomy active: all execution gates bypassed (audit trail still active)"
          >
            <PlayIcon size={11} /> FULL ACCESS
          </span>
        )}

        <span className={guardClass + " mono"} title={guardTitle}>
          <ShieldIcon size={12} className="statusbar-icon" />
          <span>{guardLabel}</span>
        </span>

        {workspacePath && (
          <span className="statusbar-project-chip mono" title={workspacePath}>
            <FolderIcon size={12} className="statusbar-icon" />
            <span className="statusbar-project-name">{workspacePath}</span>
            {workspaceDbSize > 0 && (
              <span className="statusbar-project-size" style={{ opacity: 0.6 }}>· {formatBytes(workspaceDbSize)}</span>
            )}
          </span>
        )}
      </div>

      <div className="statusbar-center">
        <span className="statusbar-tile-indicator mono">
          <span>TILE:</span>
          <span style={{ color: "var(--text-primary)", fontWeight: 600 }}>
            {focusedTile.toUpperCase()}
          </span>
          {soloTile && (
            <span className="statusbar-solo-tag">SOLO [Ctrl+\]</span>
          )}
        </span>
      </div>

      <div className="statusbar-right">
        {pendingApprovalsCount > 0 && (
          <button
            type="button"
            className="statusbar-widget statusbar-widget--warn mono"
            onClick={onOpenApprovals}
            title={`${pendingApprovalsCount} pending gate approval(s) (Ctrl+G)`}
            aria-label={`${pendingApprovalsCount} pending approvals`}
          >
            <AlertTriangleIcon size={12} className="statusbar-icon" />
            <span>{pendingApprovalsCount} APPROVAL{pendingApprovalsCount > 1 ? "S" : ""}</span>
          </button>
        )}

        <button
          type="button"
          className="statusbar-widget statusbar-widget--tasks mono"
          onClick={onToggleTasks}
          title={`${runningTasksCount} active task(s)`}
          aria-label={`${runningTasksCount} active tasks`}
        >
          <span style={{ color: runningTasksCount > 0 ? "var(--accent)" : "var(--text-muted)" }}>
            {runningTasksCount > 0 ? (
              <RotateCcwIcon size={12} className="statusbar-icon is-spinning" />
            ) : (
              <CheckIcon size={12} className="statusbar-icon" />
            )}
          </span>
          <span>{runningTasksCount} RUNNING</span>
        </button>

        <div
          className={`statusbar-widget statusbar-widget--provider mono ${providerStatus && !providerStatus.ok ? "is-error" : ""}`}
          title={providerTooltip}
          aria-label={providerTooltip}
        >
          <span className={`provider-dot ${dotClass}`} style={{ display: "inline-block" }} />
          <span>
            {providerStatus?.ok ? `${providerStatus.latencyMs ?? 0}ms` : "OFFLINE"}
          </span>
        </div>

        <button
          type="button"
          className="statusbar-widget statusbar-widget--palette mono"
          onClick={onOpenPalette}
          title="Command Palette (Ctrl+P / Ctrl+K)"
          aria-label="Command Palette"
        >
          <kbd style={{ opacity: 0.7 }}>Ctrl+P</kbd>
        </button>
      </div>
    </footer>
  );
}
