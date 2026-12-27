import type { Theme, WorkspaceInfo } from "../../../lib/wails";
import { SlidersIcon, SunIcon } from "../../icons";

export interface BasicSettingsTabProps {
  theme: Theme;
  showThinking: boolean;
  wsInfo: WorkspaceInfo | null;
  copiedPath: boolean;
  onCopyPath: () => void;
  onToggleTheme: () => void;
  onToggleShowThinking: () => void;
}

export function BasicSettingsTab({
  theme,
  showThinking,
  wsInfo,
  copiedPath,
  onCopyPath,
  onToggleTheme,
  onToggleShowThinking,
}: BasicSettingsTabProps) {
  return (
    <>
                <section className="settings-card" id="settings-basic-info">
                  <div className="settings-card-head">
                    <div className="settings-card-title" role="heading" aria-level={2}>
                      <span className="settings-card-icon">
                        <SlidersIcon size={16} />
                      </span>
                      <span>Workspace &amp; App Info</span>
                    </div>
                  </div>

                  <div className="storage-metrics-grid">
                    <div className="storage-metric-card">
                      <span className="storage-metric-label">SQLite Database (app.db)</span>
                      <span className="storage-metric-val mono">
                        {wsInfo?.dbSizeBytes !== undefined ? (
                          wsInfo.dbSizeBytes < 1024
                            ? `${wsInfo.dbSizeBytes} B`
                            : wsInfo.dbSizeBytes < 1024 * 1024
                            ? `${(wsInfo.dbSizeBytes / 1024).toFixed(1)} KB`
                            : `${(wsInfo.dbSizeBytes / (1024 * 1024)).toFixed(2)} MB`
                        ) : (
                          "Loading…"
                        )}
                      </span>
                      <span className="storage-metric-sub">
                        WAL Mode · Auto-Compaction Active
                      </span>
                    </div>

                    <div className="storage-metric-card">
                      <span className="storage-metric-label">Audit Trail Log</span>
                      <span className="storage-metric-val mono">workspace/audit/</span>
                      <span className="storage-metric-sub">
                        SHA-256 Hash Chained · Append-Only
                      </span>
                    </div>

                    <div className="storage-metric-card">
                      <span className="storage-metric-label">Active Workspace Root</span>
                      <div className="storage-metric-path mono" title={wsInfo?.path || ""}>
                        {wsInfo?.path || "Loading…"}
                      </div>
                      {wsInfo?.path && (
                        <button
                          type="button"
                          className="btn btn--ghost zcode-btn-sm settings-metric-copy"
                          onClick={onCopyPath}
                        >
                          {copiedPath ? "Copied Path!" : "Copy Path"}
                        </button>
                      )}
                    </div>
                  </div>
                </section>

                <section className="settings-card" id="settings-appearance">
                  <div className="settings-card-head">
                    <div className="settings-card-title" role="heading" aria-level={2}>
                      <span className="settings-card-icon">
                        <SunIcon size={16} />
                      </span>
                      <span>Appearance &amp; UI</span>
                    </div>
                  </div>

                  <div className="settings-sublabel">Theme</div>
                  <div className="settings-segmented" role="radiogroup" aria-label="Theme">
                    <button
                      type="button"
                      role="radio"
                      aria-checked={theme === "dark"}
                      className={`btn ${theme === "dark" ? "is-selected" : ""}`}
                      onClick={() => theme !== "dark" && onToggleTheme()}
                    >
                      Dark
                    </button>
                    <button
                      type="button"
                      role="radio"
                      aria-checked={theme === "light"}
                      className={`btn ${theme === "light" ? "is-selected" : ""}`}
                      onClick={() => theme !== "light" && onToggleTheme()}
                    >
                      Light
                    </button>
                  </div>

                  <div className="settings-sublabel">Zoom</div>
                  <p className="settings-note text-muted">
                    Zoom the interface with <kbd className="shortcut-kbd mono">Ctrl</kbd>{" "}
                    <kbd className="shortcut-kbd mono">+</kbd> /{" "}
                    <kbd className="shortcut-kbd mono">-</kbd> and reset with{" "}
                    <kbd className="shortcut-kbd mono">Ctrl</kbd>{" "}
                    <kbd className="shortcut-kbd mono">0</kbd> — 50% to 200%, just like a browser.
                  </p>

                  <div className="settings-sublabel">Model Thinking Output</div>
                  <div className="settings-row">
                    <div className="settings-row-text">
                      <div className="settings-row-title">Show thought process</div>
                      <div className="settings-row-desc">
                        Streams the model&apos;s reasoning into a live “Thought process” block and
                        keeps it in message history. Thinking models emit this continuously; on
                        long turns it can make the window feel sluggish, so turning it off keeps
                        the same answers without the extra rendering. Reasoning is still stored
                        locally and reappears when you turn this back on.
                      </div>
                    </div>
                    <div className="settings-switch-group">
                      <span
                        className={`settings-switch-state ${showThinking ? "is-on" : "is-off"}`}
                      >
                        {showThinking ? "On" : "Off"}
                      </span>
                      <button
                        type="button"
                        role="switch"
                        aria-checked={showThinking}
                        className="settings-switch"
                        onClick={onToggleShowThinking}
                        aria-label="Show model thinking output"
                      >
                        <span className="settings-switch-track">
                          <span className="settings-switch-thumb" />
                        </span>
                      </button>
                    </div>
                  </div>
                </section>
    </>
  );
}
