import { PreferenceRow } from "../PreferenceRow";
import type { DesktopPreferences, DesktopStatus } from "../../../lib/wails";

export interface DesktopSettingsTabProps {
  busy: boolean;
  desktopPrefs: DesktopPreferences;
  desktopStatus: DesktopStatus | null;
  desktopError: string;
  onToggleDesktopPref: (key: keyof DesktopPreferences) => void;
}

export function DesktopSettingsTab({
  busy,
  desktopPrefs,
  desktopStatus,
  desktopError,
  onToggleDesktopPref,
}: DesktopSettingsTabProps) {
  return (
    <section className="settings-section" id="settings-desktop" tabIndex={-1}>
      <h2>Desktop &amp; notifications</h2>
      <p className="settings-note">
        {desktopStatus?.devMode
          ? "Native controls are unavailable in browser development mode."
          : desktopStatus
            ? `${desktopStatus.platform} · Notification permission · ${desktopStatus.permission}`
            : desktopError
              ? ""
              : "Checking desktop preferences…"}
      </p>
      {busy && <p role="status">Saving preferences…</p>}
      {(
        [
          [
            "notifications",
            "Desktop notifications",
            "Notify when work finishes, fails, needs approval, or is interrupted.",
          ],
          ["closeToTray", "Close to tray", "Keep Agent1337 running in the tray while work is active."],
          ["startAtLogin", "Start at login", "Start hidden in the tray when you sign in."],
        ] as const
      ).map(([key, title, description]) => (
        <PreferenceRow
          key={key}
          title={title}
          checked={desktopPrefs[key]}
          disabled={!desktopStatus || desktopStatus.devMode || busy}
          onToggle={() => onToggleDesktopPref(key)}
        >
          {description}
        </PreferenceRow>
      ))}
      {desktopError && (
        <p role="status" className="settings-feedback text-error">
          {desktopError}
        </p>
      )}
    </section>
  );
}
