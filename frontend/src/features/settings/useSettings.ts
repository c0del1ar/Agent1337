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

export type FontScale = "compact" | "normal" | "comfortable" | "large";

const THEME_KEY = "theme";
const FONT_SCALE_KEY = "ui.font_scale";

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
  fontScale: FontScale;
  /** true = shell_run boleh menjalankan perintah yang punya padanan native. */
  nativeBypass: boolean;
  loaded: boolean;
  setTheme: (theme: Theme) => void;
  setFontScale: (scale: FontScale) => void;
  setNativeBypass: (on: boolean) => void;
}

function applyTheme(theme: Theme): void {
  document.documentElement.setAttribute("data-theme", theme);
}

const SCALE_FACTORS: Record<FontScale, string> = {
  compact: "0.92",
  normal: "1",
  comfortable: "1.08",
  large: "1.18",
};

function applyFontScale(scale: FontScale): void {
  const factor = SCALE_FACTORS[scale] || "1";
  document.documentElement.style.setProperty("--font-scale", factor);
  document.documentElement.setAttribute("data-font-scale", scale);
  try {
    localStorage.setItem("agent1337.font_scale", scale);
  } catch {
    // ignore
  }
}

/** parseSetting mengembalikan string; nilai override disimpan sebagai "true"/"false". */
function readBypass(map: SettingsMap): boolean {
  const raw = parseSetting(map[NATIVE_BYPASS_KEY]);
  return raw === "true" || raw === "1" || raw === "on" || raw === "yes";
}

function initialFontScale(): FontScale {
  try {
    const saved = localStorage.getItem("agent1337.font_scale");
    if (saved === "compact" || saved === "normal" || saved === "comfortable" || saved === "large") {
      return saved;
    }
  } catch {
    // ignore
  }
  return "normal";
}

export function useSettings(): Settings {
  const [theme, setThemeState] = useState<Theme>("dark");
  const [fontScale, setFontScaleState] = useState<FontScale>(initialFontScale);
  // Default MATI: agent yang tidak disiplin tetap diarahkan ke tool native.
  const [nativeBypass, setNativeBypassState] = useState(false);
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    applyFontScale(fontScale);
  }, []);

  useEffect(() => {
    let cancelled = false;
    getSettings()
      .then((map: SettingsMap) => {
        if (cancelled) return;
        const stored = parseSetting(map[THEME_KEY]);
        const next: Theme = stored === "light" ? "light" : "dark";
        applyTheme(next);
        setThemeState(next);

        const storedScale = parseSetting(map[FONT_SCALE_KEY]);
        if (storedScale === "compact" || storedScale === "normal" || storedScale === "comfortable" || storedScale === "large") {
          applyFontScale(storedScale);
          setFontScaleState(storedScale);
        }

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

  const setFontScale = useCallback((scale: FontScale) => {
    applyFontScale(scale);
    setFontScaleState(scale);
    saveSettings({ [FONT_SCALE_KEY]: scale }).catch((err) =>
      console.error("settings: save font scale failed", err),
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

  return { theme, fontScale, nativeBypass, loaded, setTheme, setFontScale, setNativeBypass };
}
