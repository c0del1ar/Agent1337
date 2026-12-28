import { useState } from "react";
import { desktopGet, desktopSave, type DesktopPreferences, type DesktopStatus } from "../../../lib/wails";

export function useDesktopSettings() {
  const [desktopPrefs, setDesktopPrefs] = useState<DesktopPreferences>({
    notifications: false,
    closeToTray: false,
    startAtLogin: false,
  });
  const [desktopStatus, setDesktopStatus] = useState<DesktopStatus | null>(null);
  const [desktopError, setDesktopError] = useState("");

  const [busy, setBusy] = useState(false);
  const load = (alive: () => boolean) => {
    setDesktopError("");
    desktopGet()
      .then((view) => {
        if (!alive()) return;
        if (!view) {
          setDesktopError("Desktop preferences are unavailable.");
          return;
        }
        setDesktopPrefs(view.preferences);
        setDesktopStatus(view.status);
      })
      .catch(() => {
        if (alive()) setDesktopError("Could not load desktop preferences.");
      });
  };

  const toggleDesktopPref = (key: keyof DesktopPreferences) => {
    if (!desktopStatus || busy) return;
    setBusy(true);
    const next = { ...desktopPrefs, [key]: !desktopPrefs[key] };
    setDesktopError("");
    void desktopSave(next)
      .then(setDesktopPrefs)
      .catch(() => setDesktopError("Could not save desktop preferences. Check workspace storage and retry."))
      .finally(() => setBusy(false));
  };

  return { busy, desktopPrefs, desktopStatus, desktopError, toggleDesktopPref, load };
}
