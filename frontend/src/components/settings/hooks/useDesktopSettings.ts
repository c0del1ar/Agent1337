import { useState } from "react";
import {
  desktopGet,
  desktopSave,
  type DesktopPreferences,
  type DesktopStatus,
} from "../../../lib/wails";

export function useDesktopSettings() {
  const [desktopPrefs, setDesktopPrefs] = useState<DesktopPreferences>({
    notifications: false,
    closeToTray: false,
    startAtLogin: false,
  });
  const [desktopStatus, setDesktopStatus] = useState<DesktopStatus | null>(null);
  const [desktopError, setDesktopError] = useState("");

  const load = (alive: () => boolean) => {
    desktopGet().then((view) => {
      if (!alive() || !view) return;
      setDesktopPrefs(view.preferences);
      setDesktopStatus(view.status);
    });
  };

  const toggleDesktopPref = (key: keyof DesktopPreferences) => {
    const next = { ...desktopPrefs, [key]: !desktopPrefs[key] };
    setDesktopError("");
    void desktopSave(next)
      .then(setDesktopPrefs)
      .catch((err) => setDesktopError(String(err).replace(/^Error:\\s*/, "")));
  };

  return { desktopPrefs, desktopStatus, desktopError, toggleDesktopPref, load };
}
