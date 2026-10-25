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

/**
 * Skala UI = angka 0.5–2.0 (50%–200%), digeser seperti zoom browser:
 * Ctrl/Cmd + / - naik-turun tangga, Ctrl/Cmd + 0 kembali ke 100%.
 * Tangga meniru langkah zoom Chrome supaya terasa familier.
 */
export type FontScale = number;

export const FONT_SCALE_MIN = 0.5;
export const FONT_SCALE_MAX = 2;
export const FONT_SCALE_DEFAULT = 1;

const FONT_SCALE_LADDER = [
  0.5, 0.6, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2,
];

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

/**
 * SCALE_OFFSET_KEY — kalibrasi tampilan (issue "desktop ≠ browser"):
 * WebKitGTK menerapkan skala fraksional/text-scaling OS secara berbeda
 * dari Chromium, sehingga px CSS yang sama mendarat pada ukuran visual
 * berbeda antara app desktop dan browser. Offset ini men-seluruh
 * antarmuka via CSS `zoom` pada root (teks + spacing + layout), dipisah
 * dari zoom Ctrl+/- (yang mengubah --font-scale, teks saja).
 */
const SCALE_OFFSET_KEY = "ui.scale_offset";
export const SCALE_OFFSET_MIN = 0.5;
export const SCALE_OFFSET_MAX = 2;
export const SCALE_OFFSET_DEFAULT = 1;

export function clampScaleOffset(v: number): number {
  if (!Number.isFinite(v)) return SCALE_OFFSET_DEFAULT;
  return Math.min(SCALE_OFFSET_MAX, Math.max(SCALE_OFFSET_MIN, v));
}

/** Terapkan zoom kalibrasi ke root; 1 = tanpa perubahan. */
export function applyScaleOffset(offset: number): void {
  const v = clampScaleOffset(offset);
  if (v === 1) {
    document.documentElement.style.removeProperty("zoom");
  } else {
    document.documentElement.style.setProperty("zoom", String(v));
  }
}

/** Zoom efektif saat ini (dipakai perhitungan koordinat fixed-position). */
export function currentZoom(): number {
  const raw = document.documentElement.style.getPropertyValue("zoom");
  const v = Number(raw);
  return Number.isFinite(v) && v > 0 ? v : 1;
}

export interface Settings {
  theme: Theme;
  fontScale: FontScale;
  /** true = shell_run boleh menjalankan perintah yang punya padanan native. */
  nativeBypass: boolean;
  /** true = thinking/reasoning model ditampilkan (live dan di riwayat). */
  showThinking: boolean;
  /** true = batas konkurensi/worker diturunkan untuk menghemat resource. */
  smartAgent: boolean;
  /** Kalibrasi tampilan: pengali CSS zoom root (1 = default OS). */
  scaleOffset: number;
  setScaleOffset: (v: number) => void;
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

/**
 * stepFontScale menggeser skala satu tingkat tangga dan berhenti di ujung
 * (0.5–2.0) — tidak memutar balik, supaya Ctrl+ berturut-turut tidak
 * melompat dari terbesar ke terkecil tanpa disadari. Nilai bebas (hasil
 * migrasi/settings lama) dipotong ke tangga terdekat dulu.
 */
export function stepFontScale(scale: FontScale, direction: 1 | -1): FontScale {
  const clamped = Math.min(FONT_SCALE_MAX, Math.max(FONT_SCALE_MIN, scale));
  let nearest = 0;
  let best = Infinity;
  FONT_SCALE_LADDER.forEach((v, i) => {
    const d = Math.abs(v - clamped);
    if (d < best) {
      best = d;
      nearest = i;
    }
  });
  const next = Math.min(FONT_SCALE_LADDER.length - 1, Math.max(0, nearest + direction));
  return FONT_SCALE_LADDER[next];
}

function applyFontScale(scale: FontScale): void {
  const v = Number.isFinite(scale) ? Math.min(FONT_SCALE_MAX, Math.max(FONT_SCALE_MIN, scale)) : FONT_SCALE_DEFAULT;
  document.documentElement.style.setProperty("--font-scale", String(v));
  document.documentElement.setAttribute("data-font-scale", String(v));
  try {
    localStorage.setItem("agent1337.font_scale", String(v));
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

const LEGACY_SCALE_MAP: Record<string, number> = {
  compact: 0.9, normal: 1, comfortable: 1.1, large: 1.2,
};

function initialFontScale(): FontScale {
  try {
    const saved = localStorage.getItem("agent1337.font_scale");
    const n = Number(saved);
    if (Number.isFinite(n) && n >= FONT_SCALE_MIN && n <= FONT_SCALE_MAX) return n;
    // Migrasi nama level lama (compact/normal/comfortable/large).
    if (saved && LEGACY_SCALE_MAP[saved] !== undefined) return LEGACY_SCALE_MAP[saved];
  } catch {
    // ignore
  }
  return FONT_SCALE_DEFAULT;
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
  // Kalibrasi tampilan (default 1 = tidak ada kompensasi).
  const [scaleOffset, setScaleOffsetState] = useState(SCALE_OFFSET_DEFAULT);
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

        const rawScale = parseSetting(map[FONT_SCALE_KEY]);
        const legacyScale = (rawScale ?? "") as keyof typeof LEGACY_SCALE_MAP;
        const nScale = Number(rawScale);
        let nextScale: FontScale | null = null;
        if (Number.isFinite(nScale) && nScale >= FONT_SCALE_MIN && nScale <= FONT_SCALE_MAX) {
          nextScale = nScale;
        } else if (legacyScale in LEGACY_SCALE_MAP) {
          nextScale = LEGACY_SCALE_MAP[legacyScale]; // migrasi nama level lama
        }
        if (nextScale !== null) {
          applyFontScale(nextScale);
          setFontScaleState(nextScale);
        }

        setNativeBypassState(readBypass(map));
        setShowThinkingState(readShowThinking(map));
        const storedSmart = readSmartAgent(map);
        applySmartAgent(storedSmart);
        setSmartAgentState(storedSmart);

        const rawOffset = Number(parseSetting(map[SCALE_OFFSET_KEY]));
        const offset = Number.isFinite(rawOffset) ? clampScaleOffset(rawOffset) : SCALE_OFFSET_DEFAULT;
        applyScaleOffset(offset);
        setScaleOffsetState(offset);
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
    saveSettings({ [FONT_SCALE_KEY]: String(scale) }).catch((err) =>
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

  const setScaleOffset = useCallback((next: number) => {
    const v = clampScaleOffset(next);
    applyScaleOffset(v);
    setScaleOffsetState(v);
    saveSettings({ [SCALE_OFFSET_KEY]: String(v) }).catch((err) =>
      console.error("settings: save scale offset failed", err),
    );
  }, []);

  return {
    theme,
    fontScale,
    scaleOffset,
    setScaleOffset,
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
