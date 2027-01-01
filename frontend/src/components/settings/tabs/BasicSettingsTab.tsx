import type { Theme, WorkspaceInfo } from "../../../lib/wails";
import { PreferenceRow } from "../PreferenceRow";

interface BasicSettingsTabProps {
  theme: Theme;
  showThinking: boolean;
  wsInfo: WorkspaceInfo | null;
  copiedPath: boolean;
  workspaceError: string;
  onCopyPath: () => void;
  onManageSkills?: () => void;
  onToggleTheme: () => void;
  onToggleShowThinking: () => void;
}

function size(bytes: number) {
  if (bytes < 1024) return bytes + " B";
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + " KB";
  return (bytes / (1024 * 1024)).toFixed(2) + " MB";
}

export function BasicSettingsTab({
  theme,
  showThinking,
  wsInfo,
  copiedPath,
  workspaceError,
  onCopyPath,
  onManageSkills,
  onToggleTheme,
  onToggleShowThinking,
}: BasicSettingsTabProps) {
  return (
    <>
      <section className="settings-section" id="settings-appearance">
        <h2>Appearance &amp; interface</h2>
        <div className="settings-row">
          <div className="settings-row-title">Theme</div>
          <div className="settings-segmented" role="radiogroup" aria-label="Theme">
            {(["dark", "light"] as const).map((value) => (
              <button
                key={value}
                type="button"
                role="radio"
                aria-checked={theme === value}
                className={`btn ${theme === value ? "is-selected" : ""}`}
                onClick={() => {
                  if (theme !== value) onToggleTheme();
                }}
              >
                {value === "dark" ? "Dark" : "Light"}
              </button>
            ))}
          </div>
        </div>
        <div className="settings-row">
          <div className="settings-row-title">Zoom</div>
          <div className="settings-row-desc">50%–200% · Ctrl + / − · Ctrl 0 to reset</div>
        </div>
        <PreferenceRow
          title="Show thought process"
          label="Show model thinking output"
          checked={showThinking}
          onToggle={onToggleShowThinking}
        >
          Show reasoning when the model provides it. Hiding it keeps saved reasoning in local history.
        </PreferenceRow>
      </section>
      <section className="settings-section" id="settings-basic-info">
        <h2>Workspace &amp; storage</h2>
        {workspaceError && <p role="status">{workspaceError}</p>}
        {wsInfo ? (
          <>
            <div className="settings-row">
              <div className="settings-row-text">
                <div className="settings-row-title">Workspace folder</div>
                <div className="settings-row-desc mono">{wsInfo.path}</div>
              </div>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                onClick={onCopyPath}
                disabled={!wsInfo.path}
              >
                {copiedPath ? "Copied" : "Copy path"}
              </button>
            </div>
            <div className="settings-row">
              <div className="settings-row-title">Local database · app.db</div>
              <span className="mono">
                {wsInfo.dbSizeBytes !== undefined ? size(wsInfo.dbSizeBytes) : "Unavailable"}
              </span>
            </div>
          </>
        ) : (
          !workspaceError && <p role="status">Loading workspace…</p>
        )}
        {onManageSkills && (
          <div className="settings-row">
            <div className="settings-row-text">
              <div className="settings-row-title">Skills</div>
              <div className="settings-row-desc">View installed skills and manage which ones are enabled.</div>
            </div>
            <button type="button" className="btn btn--ghost btn--sm" onClick={onManageSkills}>
              Manage skills
            </button>
          </div>
        )}
      </section>
    </>
  );
}
