/**
 * Butuh-scope kelas offensive (ADR 0001, ticket #63): composer dan
 * launcher menampilkan hint SEBELUM submit bila (a) ada tool
 * offensive-class terdaftar dan (b) percakapan aktif — atau percakapan
 * yang akan dibuat — belum punya program scope dimuat. Gateway pasti
 * menolak panggilan kelas dalam kondisi itu, jadi user perlu tahu dari
 * awal, bukan dari error setelah kirim.
 */

import { useEffect, useRef, useState } from "react";
import { getSettings, onEvent, parseSetting, scopeGet, SETTING_BUG_HUNTING, toolList } from "./wails";
import { BUG_HUNTING_CHANGED_EVENT } from "./bugHuntingStatus";
import { useChatStore } from "../stores/chatStore";

// ToolList hanya berubah antar build — satu fetch dipakai seluruh
// instance hook; ProgramsDeltaWatcher mengubah scope, bukan manifest.
let offensiveKnown: boolean | null = null;

async function anyOffensiveTool(): Promise<boolean> {
  if (offensiveKnown !== null) return offensiveKnown;
  try {
    const tools = await toolList();
    offensiveKnown = tools.some((t) => t.offensive);
  } catch {
    offensiveKnown = false;
  }
  return offensiveKnown;
}

/** Reset cache manifest untuk test — production tidak memanggil ini. */
export function resetOffensiveScopeCacheForTests(): void {
  offensiveKnown = null;
}

/**
 * Hint aktif = ada tool kelas terdaftar DAN proyek target belum memuat
 * program scope. Percakapan tanpa proyek dianggap belum dimuat — tidak
 * ada tempat memuat scope sama sekali.
 */
export function useOffensiveScopeHint(): boolean {
  const [hint, setHint] = useState(false);
  const [refreshTick, setRefreshTick] = useState(0);
  const activeConvId = useChatStore((s) => s.activeConvId);
  const pendingWorkspaceId = useChatStore((s) => s.pendingWorkspaceId);
  const conversations = useChatStore((s) => s.conversations);

  // Proyek target = milik percakapan aktif; belum ada percakapan berarti
  // proyek dari pilihan workspace berikutnya (pending).
  const workspaceId =
    (activeConvId
      ? conversations.find((c) => c.id === activeConvId)?.workspaceId
      : "") ||
    pendingWorkspaceId ||
    "";

  // Scope berubah lewat panel/watcher — programs:delta memicu hitung
  // ulang; subscription murah bila tidak ada tool kelas.
  useEffect(() => {
    if (offensiveKnown === false) return undefined;
    const refresh = () => setRefreshTick((n) => n + 1);
    const offDelta = onEvent("programs:delta", refresh);
    window.addEventListener(BUG_HUNTING_CHANGED_EVENT, refresh);
    return () => {
      offDelta();
      window.removeEventListener(BUG_HUNTING_CHANGED_EVENT, refresh);
    };
  }, []);

  useEffect(() => {
    let alive = true;
    void (async () => {
      if (!(await anyOffensiveTool())) {
        if (alive) setHint(false);
        return;
      }
      let globalOn = false;
      try {
        globalOn = parseSetting((await getSettings())[SETTING_BUG_HUNTING]) === "true";
      } catch {
        globalOn = false;
      }
      if (!workspaceId) {
        // Tanpa proyek mode efektif mengikuti default global.
        if (alive) setHint(globalOn);
        return;
      }
      try {
        const cfg = await scopeGet(workspaceId);
        const override = cfg.bugHunting ?? "inherit";
        const effective =
          override === "on" ||
          (override === "inherit" && (cfg.guard || globalOn));
        if (!effective) {
          if (alive) setHint(false);
          return;
        }
        if (alive) setHint(!cfg.entries || cfg.entries.length === 0);
      } catch {
        // Gagal baca scope diperlakukan belum-dimuat — hint aman, bukan
        // janji kosong.
        if (alive) setHint(globalOn);
      }
    })();
    return () => {
      alive = false;
    };
  }, [workspaceId, refreshTick]);

  return hint;
}

let bannerDismissed = false;
let bannerTimerStarted = false;
let bannerTimerId: ReturnType<typeof setTimeout> | null = null;
const bannerListeners = new Set<() => void>();

function notifyBannerListeners(): void {
  bannerListeners.forEach((fn) => fn());
}

/** Menutup banner peringatan scope secara manual atau programmatic */
export function dismissOffensiveScopeBanner(): void {
  bannerDismissed = true;
  if (bannerTimerId) {
    clearTimeout(bannerTimerId);
    bannerTimerId = null;
  }
  notifyBannerListeners();
}

/** Reset status banner untuk keperluan testing */
export function resetOffensiveScopeBannerForTests(): void {
  bannerDismissed = false;
  bannerTimerStarted = false;
  if (bannerTimerId) {
    clearTimeout(bannerTimerId);
    bannerTimerId = null;
  }
  notifyBannerListeners();
}

/**
 * Visibilitas banner scope. Timer auto-dismiss HANYA mulai saat `active`
 * true (hint benar-benar tampil) — tanpa ini timer habis saat mode mati
 * dan hint tidak pernah muncul ketika mode dinyalakan belakangan.
 * Saat `active` kembali false, dismissal/timer direset agar perubahan
 * mode/scope berikutnya memunculkan hint lagi.
 */
export function useOffensiveScopeBannerVisible(
  durationMs: number = 5000,
  active: boolean = true,
): boolean {
  const [visible, setVisible] = useState<boolean>(() => active && !bannerDismissed);
  const wasActive = useRef(active);

  useEffect(() => {
    const becameActive = active && !wasActive.current;
    wasActive.current = active;
    if (!active) {
      if (bannerTimerId) {
        clearTimeout(bannerTimerId);
        bannerTimerId = null;
      }
      bannerTimerStarted = false;
      bannerDismissed = false;
      setVisible(false);
      return;
    }
    if (becameActive) {
      bannerDismissed = false;
      if (bannerTimerId) {
        clearTimeout(bannerTimerId);
        bannerTimerId = null;
      }
      bannerTimerStarted = false;
    }
    if (bannerDismissed) {
      setVisible(false);
      return;
    }
    setVisible(true);
    const handler = () => {
      setVisible(!bannerDismissed);
    };
    bannerListeners.add(handler);
    if (!bannerTimerStarted) {
      bannerTimerStarted = true;
      bannerTimerId = setTimeout(() => {
        bannerDismissed = true;
        bannerTimerId = null;
        notifyBannerListeners();
      }, durationMs);
    }
    return () => {
      bannerListeners.delete(handler);
    };
  }, [active, durationMs]);

  return active && visible && !bannerDismissed;
}
