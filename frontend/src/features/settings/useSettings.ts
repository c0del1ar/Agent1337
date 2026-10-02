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

/**
 * NATIVE_BYPASS_KEY melepas redirection native-first (PLAN/11 §2b): perintah
 * shell yang punya padanan tool native tetap boleh lewat `shell_run`.
 *
 * Sengaja hanya bisa diubah lewat SettingsSave (jalur user/frontend) —
 * tidak ada tool yang bisa menyetelnya, jadi model tidak dapat mematikan
 * gate ini atas namanya sendiri. Setiap pemakaian override tercatat di
 * audit sebagai shell.native_override.
 */
const NATIVE_BYPASS_KEY = "shell.force_native_bypass";

export interface Settings {
  theme: Theme;
  /** true = shell_run boleh menjalankan perintah yang punya padanan native. */
  nativeBypass: boolean;
  loaded: boolean;
  setTheme: (theme: Theme) => void;
  setNativeBypass: (on: boolean) => void;
}

function applyTheme(theme: Theme): void {
  document.documentElement.setAttribute("data-theme", theme);
}

/** parseSetting mengembalikan string; nilai override disimpan sebagai "true"/"false". */
function readBypass(map: SettingsMap): boolean {
  const raw = parseSetting(map[NATIVE_BYPASS_KEY]);
  return raw === "true" || raw === "1" || raw === "on" || raw === "yes";
}

export function useSettings(): Settings {
  const [theme, setThemeState] = useState<Theme>("dark");
  // Default MATI: agent yang tidak disiplin tetap diarahkan ke tool native.
  const [nativeBypass, setNativeBypassState] = useState(false);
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
        setNativeBypassState(readBypass(map));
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

  const setNativeBypass = useCallback((on: boolean) => {
    setNativeBypassState(on);
    // Sengaja optimistic: toggle harus terasa instan, dan backend sudah
    // menolak nilai yang bukan JSON valid.
    saveSettings({ [NATIVE_BYPASS_KEY]: on ? "true" : "false" }).catch((err) => {
      console.error("settings: save native bypass failed", err);
      setNativeBypassState(!on); // rollback kalau gagal disimpan
    });
  }, []);

  return { theme, nativeBypass, loaded, setTheme, setNativeBypass };
}
