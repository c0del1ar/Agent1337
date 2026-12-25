import { SlidersIcon } from "../../icons";
import type { DesktopPreferences, DesktopStatus } from "../../../lib/wails";

export interface DesktopSettingsTabProps {
  desktopPrefs: DesktopPreferences;
  desktopStatus: DesktopStatus | null;
  desktopError: string;
  onToggleDesktopPref: (key: keyof DesktopPreferences) => void;
}

export function DesktopSettingsTab({
  desktopPrefs,
  desktopStatus,
  desktopError,
  onToggleDesktopPref,
}: DesktopSettingsTabProps) {
  return (
              <section className="settings-card" id="settings-desktop">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}><SlidersIcon size={16} /><span>Desktop behavior</span></div>
                </div>
                {desktopStatus?.devMode && <p className="settings-note text-muted">Native desktop features are unavailable in browser development mode.</p>}
                {!desktopStatus?.devMode && <p className="settings-note text-muted">Platform: {desktopStatus?.platform ?? "checking"} · Notifications: {desktopStatus?.permission ?? "checking"}</p>}
                {([[
                  "notifications", "Desktop notifications", "Notify when work finishes, fails, needs approval, or is interrupted.",
                ], ["closeToTray", "Close to tray", "Keep Agent1337 running in the tray while work is active.",
                ], ["startAtLogin", "Start at login", "Start hidden in the tray when you sign in.",
                ]] as const).map(([key, title, description]) => (
                  <div className="settings-row" key={key}>
                    <div className="settings-row-text"><div className="settings-row-title">{title}</div><div className="settings-row-desc">{description}</div></div>
                    <button type="button" role="switch" className="settings-switch" aria-checked={desktopPrefs[key]} aria-label={title} disabled={desktopStatus?.devMode} onClick={() => onToggleDesktopPref(key)}><span className="settings-switch-track"><span className="settings-switch-thumb" /></span></button>
                  </div>
                ))}
                {desktopError && <p className="settings-feedback text-error">{desktopError}</p>}
              </section>
  );
}
