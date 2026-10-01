/**
 * useSettings — memuat dan menyimpan settings aplikasi (Phase 0: theme).
 * Persist ke backend (SQLite via bridge); audit settings.change
 * direkam backend, bukan frontend.
 */

import { useCallback, useEffect, useState } from "react";
import {
  getSettings,
  parseSetting,
  saveSettings,
  type SettingsMap,
  type Theme,
} from "../../lib/wails";

const THEME_KEY = "theme";

export interface Settings {
  theme: Theme;
  loaded: boolean;
  setTheme: (theme: Theme) => void;
}

function applyTheme(theme: Theme): void {
  document.documentElement.setAttribute("data-theme", theme);
}

export function useSettings(): Settings {
  const [theme, setThemeState] = useState<Theme>("dark");
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    let cancelled = false;
    getSettings()
      .then((map: SettingsMap) => {
        if (cancelled) return;
        const stored = parseSetting(map[THEME_KEY]);
        const next: Theme = stored === "light" ? "light" : "dark";
        applyTheme(next);
        setThemeState(next);
      })
      .catch(() => {
        if (!cancelled) applyTheme("dark");
      })
      .finally(() => {
        if (!cancelled) setLoaded(true);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const setTheme = useCallback((next: Theme) => {
    applyTheme(next);
    setThemeState(next);
    saveSettings({ [THEME_KEY]: next }).catch((err) =>
      console.error("settings: save theme failed", err),
    );
  }, []);

  return { theme, loaded, setTheme };
}
