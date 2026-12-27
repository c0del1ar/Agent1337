import { useEffect, useRef, useState } from "react";
import type { AgentMode, BugHuntingStatus, ProviderStatusEvent } from "../lib/wails";
import { providerStatusView } from "../lib/providerStatus";
import { useProviderStore } from "../stores/providerStore";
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
  providerConfigured?: boolean | null;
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
  providerConfigured,
  pendingApprovalsCount,
  onOpenApprovals,
  runningTasksCount,
  onToggleTasks,
  onOpenPalette,
  autonomyMode,
  bugHuntingStatus,
}: StatusBarProps) {
  const [detailsOpen, setDetailsOpen] = useState(false);
  const barRef = useRef<HTMLElement>(null);
  const bh = bugHuntingStatus ?? { enabled: false, scopeLoaded: false, guardActive: false };
  const guardLabel = bh.guardActive ? "GUARD: ACTIVE" : bh.enabled ? "GUARD: NO SCOPE" : "GUARD: OFF";
  const guardClass = bh.guardActive
    ? "statusbar-scope-chip"
    : bh.enabled
    ? "statusbar-scope-chip statusbar-scope-chip--pending"
    : "statusbar-scope-chip statusbar-scope-chip--off";
  const guardTitle = bh.guardActive
    ? "Scope guard enforced: only targets inside the loaded Authorized Scope are allowed"
    : bh.enabled
    ? "Bug Hunting mode is ON but no Authorized Scope is loaded yet — load it in the project Overview"
    : "Neutral toolkit: scope guard is inactive (enable Bug Hunting mode in Settings → Platforms to enforce scope)";
  const wsLabel =
    activeWorkspace === 1
      ? "WS 1: CHAT"
      : activeWorkspace === 2
      ? "WS 2: SPLIT"
      : "WS 3: TASKS";

  const providerVerification = useProviderStore((s) => s.info?.verification ?? null);
  const providerView = providerStatusView(providerStatus, providerConfigured, providerVerification);
  const dotClass =
    providerView.tone === "ok"
      ? "provider-dot--ok"
      : providerView.tone === "error"
        ? "provider-dot--error"
        : "";
  const providerTooltip = providerView.label + " · " + providerView.detail;

  useEffect(() => {
    if (!detailsOpen) return;
    const closeOnOutside = (e: MouseEvent) => {
      if (barRef.current && !barRef.current.contains(e.target as Node)) {
        setDetailsOpen(false);
      }
    };
    document.addEventListener("mousedown", closeOnOutside);
    return () => document.removeEventListener("mousedown", closeOnOutside);
  }, [detailsOpen]);

  const handleKeyDown = (e: React.KeyboardEvent<HTMLElement>) => {
    if (e.key === "Escape" && detailsOpen) {
      e.stopPropagation();
      setDetailsOpen(false);
    }
  };

  return (
    <footer
      ref={barRef}
      className={`compositor-statusbar ${autonomyMode === "full" ? "compositor-statusbar--full-access" : ""} ${
        detailsOpen ? "is-details-open" : ""
      }`}
      role="status"
      aria-label="System status bar"
      onKeyDown={handleKeyDown}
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

        <span className={guardClass + " mono statusbar-guard"} title={guardTitle}>
          <ShieldIcon size={12} className="statusbar-icon" />
          <span>{guardLabel}</span>
        </span>
      </div>

      <div className={`statusbar-right ${detailsOpen ? "is-details-open" : ""}`}>
        {pendingApprovalsCount > 0 && (
          <button
            type="button"
            className="statusbar-widget statusbar-widget--warn mono statusbar-critical"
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
          className="statusbar-widget statusbar-widget--tasks mono statusbar-critical"
          onClick={onToggleTasks}
          title={`${runningTasksCount} active task(s)`}
          aria-label={`${runningTasksCount} active tasks`}
        >
          <span className={`statusbar-running-glyph ${runningTasksCount > 0 ? "is-live" : ""}`}>
            {runningTasksCount > 0 ? (
              <RotateCcwIcon size={12} className="statusbar-icon is-spinning" />
            ) : (
              <CheckIcon size={12} className="statusbar-icon" />
            )}
          </span>
          <span>{runningTasksCount} RUNNING</span>
        </button>

        <button
          type="button"
          className="statusbar-overflow-toggle"
          onClick={() => setDetailsOpen((v) => !v)}
          aria-expanded={detailsOpen}
          aria-controls="statusbar-secondary"
          aria-label={detailsOpen ? "Hide workspace details" : "Show workspace details"}
          title="Workspace, tile, provider, and palette details"
        >
          <span className="statusbar-overflow-dots" aria-hidden="true">⋯</span>
          <span className="statusbar-overflow-label">Details</span>
        </button>

        <div
          id="statusbar-secondary"
          className="statusbar-secondary"
          role="group"
          aria-label="Workspace details"
        >
          <span className="statusbar-tile-indicator mono">
            <span>TILE:</span>
            <span className="statusbar-tile-value">{focusedTile.toUpperCase()}</span>
            {soloTile && <span className="statusbar-solo-tag">SOLO [Ctrl+\]</span>}
          </span>

          {workspacePath && (
            <span className="statusbar-project-chip mono" title={workspacePath}>
              <FolderIcon size={12} className="statusbar-icon" />
              <span className="statusbar-project-name">{workspacePath}</span>
              {workspaceDbSize > 0 && (
                <span className="statusbar-project-size">· {formatBytes(workspaceDbSize)}</span>
              )}
            </span>
          )}

          <span
            className={`statusbar-widget statusbar-widget--provider mono ${providerView.tone === "error" ? "is-error" : ""}`}
            title={providerTooltip}
            aria-label={providerTooltip}
          >
            <span className={`provider-dot ${dotClass}`} />
            <span>{providerView.label}</span>
          </span>

          <button
            type="button"
            className="statusbar-widget statusbar-widget--palette mono"
            onClick={() => {
              setDetailsOpen(false);
              onOpenPalette();
            }}
            title="Command Palette (Ctrl+P / Ctrl+K)"
            aria-label="Command Palette"
          >
            <kbd>Ctrl+P</kbd>
          </button>
        </div>
      </div>
    </footer>
  );
}
