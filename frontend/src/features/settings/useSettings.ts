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

/**
 * SHOW_THINKING_KEY mengatur apakah blok "Thought process" dirender.
 *
 * Model thinking mengalirkan reasoning sebagai fragmen terus-menerus, dan
 * tiap fragmen memperbarui chat pane. Pada percakapan panjang itu cukup
 * untuk membuat UI tersendat, jadi user boleh mematikannya. Reasoning
 * tetap dipersist backend — mematikan hanya menyembunyikan tampilan.
 */
const SHOW_THINKING_KEY = "ui.show_thinking";

/**
 * SMART_AGENT_KEY mengaktifkan mode hemat resource: tool berjalan dengan
 * konkurensi lebih rendah, lebih sedikit worker multi-agent, dan event
 * stream/task di-flush lebih jarang. Backend membaca kunci ini per
 * keputusan (internal/perf), jadi toggle berlaku pada giliran berikutnya
 * tanpa restart.
 *
 * Seperti kunci kebijakan lain, hanya jalur user yang boleh menulisnya —
 * tidak ada tool yang dapat menyalakannya.
 */
const SMART_AGENT_KEY = "perf.smart_agent";

export interface Settings {
  theme: Theme;
  fontScale: FontScale;
  /** true = shell_run boleh menjalankan perintah yang punya padanan native. */
  nativeBypass: boolean;
  /** true = thinking/reasoning model ditampilkan (live dan di riwayat). */
  showThinking: boolean;
  /** true = batas konkurensi/worker diturunkan untuk menghemat resource. */
  smartAgent: boolean;
  loaded: boolean;
  setTheme: (theme: Theme) => void;
  setFontScale: (scale: FontScale) => void;
  setNativeBypass: (on: boolean) => void;
  setShowThinking: (on: boolean) => void;
  setSmartAgent: (on: boolean) => void;
}

function applyTheme(theme: Theme): void {
  document.documentElement.setAttribute("data-theme", theme);
}

/**
 * applySmartAgent menandai root document supaya CSS bisa mematikan efek
 * yang mahal saat mode hemat aktif.
 *
 * Backend sudah membatasi konkurensi; atribut ini menangani sisi render:
 * backdrop-filter memaksa compositing blur setiap frame, dan animasi
 * infinite (pulse/spin) terus membangunkan compositor meski tidak ada
 * data baru. Keduanya murni kosmetik, jadi mematikannya tidak mengubah
 * hasil pekerjaan.
 */
function applySmartAgent(on: boolean): void {
  document.documentElement.setAttribute("data-smart-agent", on ? "on" : "off");
}

const SCALE_FACTORS: Record<FontScale, string> = {
  compact: "0.92",
  normal: "1",
  comfortable: "1.08",
  large: "1.18",
};

/** Urutan tingkat skala; dipakai Ctrl +/- untuk naik/turun satu tingkat. */
const SCALE_ORDER: FontScale[] = ["compact", "normal", "comfortable", "large"];

/**
 * stepFontScale menggeser skala satu tingkat dan berhenti di ujung — tidak
 * memutar balik, supaya Ctrl+ berturut-turut tidak melompat dari terbesar
 * ke terkecil tanpa disadari.
 */
export function stepFontScale(scale: FontScale, direction: 1 | -1): FontScale {
  const i = SCALE_ORDER.indexOf(scale);
  const next = Math.min(SCALE_ORDER.length - 1, Math.max(0, i + direction));
  return SCALE_ORDER[next];
}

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

/** Default ON: perilaku lama (thinking terlihat) dipertahankan. */
function readShowThinking(map: SettingsMap): boolean {
  const raw = parseSetting(map[SHOW_THINKING_KEY]);
  if (raw === undefined) return true;
  return !(raw === "false" || raw === "0" || raw === "off" || raw === "no");
}

/** Default MATI: kecepatan penuh adalah perilaku lama. */
function readSmartAgent(map: SettingsMap): boolean {
  const raw = parseSetting(map[SMART_AGENT_KEY]);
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
  // Default NYALA: thinking tetap tampil sampai user mematikannya.
  const [showThinking, setShowThinkingState] = useState(true);
  // Default MATI: mode hemat resource harus dipilih sadar oleh user.
  const [smartAgent, setSmartAgentState] = useState(false);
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
        setShowThinkingState(readShowThinking(map));
        const storedSmart = readSmartAgent(map);
        applySmartAgent(storedSmart);
        setSmartAgentState(storedSmart);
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

  const setShowThinking = useCallback((on: boolean) => {
    setShowThinkingState(on);
    saveSettings({ [SHOW_THINKING_KEY]: on ? "true" : "false" }).catch((err) => {
      console.error("settings: save show thinking failed", err);
      setShowThinkingState(!on); // rollback kalau gagal disimpan
    });
  }, []);

  const setSmartAgent = useCallback((on: boolean) => {
    applySmartAgent(on);
    setSmartAgentState(on);
    saveSettings({ [SMART_AGENT_KEY]: on ? "true" : "false" }).catch((err) => {
      console.error("settings: save smart agent failed", err);
      applySmartAgent(!on);
      setSmartAgentState(!on); // rollback kalau gagal disimpan
    });
  }, []);

  return {
    theme,
    fontScale,
    nativeBypass,
    showThinking,
    smartAgent,
    loaded,
    setTheme,
    setFontScale,
    setNativeBypass,
    setShowThinking,
    setSmartAgent,
  };
}
